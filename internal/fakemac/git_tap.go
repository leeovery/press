package fakemac

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// Tap is the Homebrew tap's repository, at URL: its default branch's
// commits, oldest first, which the Mac's git clones, fetches, lists and
// pushes to, refusing a push behind its tip, as a remote does. Each clone's
// files are on disk, where press writes them, and what git knows of it,
// its HEAD, index and what it fetched, is kept here.
type Tap struct {
	// URL is the tap's, as git clones it.
	URL string
	// Branch is its default branch, which its HEAD names.
	Branch string
	// Commits are the branch's commits, oldest first: the last is its tip.
	Commits []TapCommit

	clones map[string]*tapClone
	made   int
}

// TapCommit is a commit in the tap, or in a clone of it.
type TapCommit struct {
	ID, Parent string
	Message    string
	// Files are what it holds, by path.
	Files map[string]string
}

// tapClone is what git knows of a clone of the tap: the URL its origin
// names, the commit it last fetched, its branch and HEAD, and its index.
type tapClone struct {
	origin  string
	fetched TapCommit
	branch  string
	head    TapCommit
	index   map[string]string
}

func newTap() *Tap {
	tp := &Tap{URL: "git@github.com:example/homebrew-tap.git", Branch: "main", clones: map[string]*tapClone{}}
	tp.Commit("Start the tap", map[string]string{"README.md": "# Example's tap\n"})
	return tp
}

// Commit makes a commit on the tap's branch, as another release, or a
// person, pushing to it does: the tip's files, with files written over
// them.
func (tp *Tap) Commit(message string, files map[string]string) {
	tip := tp.Tip()
	all := maps.Clone(tip.Files)
	if all == nil {
		all = map[string]string{}
	}
	maps.Copy(all, files)
	tp.Commits = append(tp.Commits, TapCommit{ID: tp.nextID(), Parent: tip.ID, Message: message, Files: all})
}

// Tip is the tap's newest commit, none where it has none.
func (tp *Tap) Tip() TapCommit {
	if len(tp.Commits) == 0 {
		return TapCommit{}
	}
	return tp.Commits[len(tp.Commits)-1]
}

// File is the file at path on the tap's tip, and whether it holds one.
func (tp *Tap) File(path string) (string, bool) {
	text, found := tp.Tip().Files[path]
	return text, found
}

// Reorigin points the clone at dir to url, as a clone made by hand from
// another repository would.
func (tp *Tap) Reorigin(dir, url string) { tp.clones[dir].origin = url }

// nextID names the next commit made: its count, first, so each one's short
// name is its own.
func (tp *Tap) nextID() string {
	tp.made++
	return fmt.Sprintf("%07d", tp.made) + strings.Repeat("0", 33)
}

// takes reports whether the tap's simulation answers c: a clone, a listing
// of a remote's HEAD, or any git acting on one of its clones.
func (tp *Tap) takes(m *Mac, c runner.Command) bool {
	_, inClone := tp.clones[m.gitFolder(c)]
	return inClone || c.Args[0] == "clone" || c.Args[0] == "ls-remote"
}

// git simulates git on the tap and its clones, as the environment leads
// it.
func (tp *Tap) git(m *Mac, c runner.Command) runner.Result {
	args, dir := c.Args, m.gitFolder(c)
	switch {
	case len(args) == 5 && slices.Equal(args[:3], []string{"clone", "--origin", "origin"}):
		if tree := m.getenv(c, "GIT_WORK_TREE"); tree != "" {
			return failed(128, "fatal: working tree '"+tree+"' already exists.")
		}
		return tp.clone(args[3], args[4])
	case len(args) == 4 && slices.Equal(args[:2], []string{"ls-remote", "--symref"}) && args[3] == "HEAD":
		return tp.lsRemote(dir, args[2])
	}
	cl, isClone := tp.clones[dir]
	if !isClone {
		return m.unexpected(c)
	}
	gitDir := cmp.Or(m.getenv(c, "GIT_DIR"), filepath.Join(dir, ".git"))
	if !exists(gitDir) {
		return failed(128, "fatal: not a git repository: '"+gitDir+"'")
	}
	c.Dir = dir
	switch {
	case slices.Equal(args, []string{"rev-parse", "--show-toplevel"}):
		return tp.topLevel(c.Dir)
	case slices.Equal(args, []string{"config", "--get", "remote.origin.url"}):
		return ok(cl.origin + "\n")
	case slices.Equal(args, []string{"fetch", "--prune", "origin"}):
		return tp.fetch(cl)
	case len(args) == 5 && slices.Equal(args[:3], []string{"checkout", "--force", "-B"}):
		return tp.checkout(c.Dir, cl, args[3], args[4])
	case len(args) == 3 && slices.Equal(args[:2], []string{"reset", "--hard"}):
		return tp.reset(c.Dir, cl, args[2])
	case slices.Equal(args, []string{"clean", "-ffdx"}):
		return tp.clean(c.Dir, cl)
	case len(args) == 3 && slices.Equal(args[:2], []string{"add", "--"}):
		return tp.add(c.Dir, cl, args[2])
	case slices.Equal(args, []string{"diff", "--cached", "--quiet"}):
		return tp.staged(cl)
	case slices.Equal(args, []string{"diff", "--cached", "--no-ext-diff", "--no-textconv", "--no-color"}):
		return ok(diff(cl.head.Files, cl.index))
	case len(args) == 3 && slices.Equal(args[:2], []string{"commit", "-m"}):
		return tp.commit(cl, args[2])
	case len(args) == 4 && slices.Equal(args[:3], []string{"push", "--porcelain", "origin"}):
		return tp.push(cl, args[3])
	}
	return m.unexpected(c)
}

// clone clones the tap at url into dir, which may be there, empty.
func (tp *Tap) clone(url, dir string) runner.Result {
	if url != tp.URL {
		return failed(128, "fatal: repository '"+url+"' does not exist")
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return failed(128, "fatal: destination path '"+dir+"' already exists and is not an empty directory.")
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		return failed(128, "fatal: "+err.Error())
	}
	tip := tp.Tip()
	cl := &tapClone{origin: url, fetched: tip, branch: tp.Branch, head: tip, index: maps.Clone(tip.Files)}
	tp.clones[dir] = cl
	if err := checkOut(dir, nil, tip.Files); err != nil {
		return failed(128, "fatal: "+err.Error())
	}
	return runner.Result{Stderr: "Cloning into '" + dir + "'...\n"}
}

// lsRemote lists the HEAD of the remote named, a URL, or origin in the clone
// at dir: the branch it names, then its commit.
func (tp *Tap) lsRemote(dir, remote string) runner.Result {
	if cl, isClone := tp.clones[dir]; isClone && remote == "origin" {
		remote = cl.origin
	}
	if remote != tp.URL {
		return failed(128, "fatal: '"+remote+"' does not appear to be a git repository\nfatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\nand the repository exists.")
	}
	return ok("ref: refs/heads/" + tp.Branch + "\tHEAD\n" + tp.Tip().ID + "\tHEAD\n")
}

// topLevel is the clone at dir's top, its links resolved, as git says it.
func (tp *Tap) topLevel(dir string) runner.Result {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return failed(128, "fatal: "+err.Error())
	}
	return ok(resolved + "\n")
}

// fetch fetches the tap's tip, where the clone's origin is the tap.
func (tp *Tap) fetch(cl *tapClone) runner.Result {
	if cl.origin != tp.URL {
		return failed(128, "fatal: '"+cl.origin+"' does not appear to be a git repository\nfatal: Could not read from remote repository.")
	}
	cl.fetched = tp.Tip()
	return ok("")
}

// fetchedAs is the commit ref names in the clone: the branch it fetched.
func (tp *Tap) fetchedAs(cl *tapClone, ref string) (TapCommit, bool) {
	if ref != "refs/remotes/origin/"+tp.Branch || cl.fetched.ID == "" {
		return TapCommit{}, false
	}
	return cl.fetched, true
}

// checkout has the clone's branch name start at ref, its index and files
// those of ref's commit, whatever they held.
func (tp *Tap) checkout(dir string, cl *tapClone, branch, ref string) runner.Result {
	to, found := tp.fetchedAs(cl, ref)
	if !found {
		return failed(128, "fatal: '"+ref+"' is not a commit and a branch '"+branch+"' cannot be created from it")
	}
	if err := checkOut(dir, cl.index, to.Files); err != nil {
		return failed(128, "fatal: "+err.Error())
	}
	cl.branch, cl.head, cl.index = branch, to, maps.Clone(to.Files)
	return runner.Result{Stderr: "Reset branch '" + branch + "'\n"}
}

// reset has the clone's HEAD, index and files be those of ref's commit.
func (tp *Tap) reset(dir string, cl *tapClone, ref string) runner.Result {
	to, found := tp.fetchedAs(cl, ref)
	if !found {
		return failed(128, "fatal: ambiguous argument '"+ref+"': unknown revision or path not in the working tree.")
	}
	if err := checkOut(dir, cl.index, to.Files); err != nil {
		return failed(128, "fatal: "+err.Error())
	}
	cl.head, cl.index = to, maps.Clone(to.Files)
	return ok("HEAD is now at " + to.ID[:7] + " " + to.Message + "\n")
}

// clean removes each file in the clone its index doesn't hold, ignored or
// not.
func (tp *Tap) clean(dir string, cl *tapClone) runner.Result {
	var out strings.Builder
	for _, path := range filesIn(dir) {
		if _, tracked := cl.index[path]; tracked {
			continue
		}
		if err := os.Remove(filepath.Join(dir, path)); err != nil {
			return failed(1, "warning: failed to remove "+path+": "+err.Error())
		}
		out.WriteString("Removing " + path + "\n")
	}
	return ok(out.String())
}

// add stages the file at path as it is in the clone, or its removal.
func (tp *Tap) add(dir string, cl *tapClone, path string) runner.Result {
	data, err := os.ReadFile(filepath.Join(dir, path))
	switch {
	case err == nil:
		cl.index[path] = string(data)
	case os.IsNotExist(err):
		if _, tracked := cl.index[path]; !tracked {
			return failed(128, "fatal: pathspec '"+path+"' did not match any files")
		}
		delete(cl.index, path)
	default:
		return failed(128, "fatal: "+err.Error())
	}
	return ok("")
}

// staged is git diff --cached --quiet: 1 where the index differs from HEAD.
func (tp *Tap) staged(cl *tapClone) runner.Result {
	if maps.Equal(cl.head.Files, cl.index) {
		return ok("")
	}
	return failed(1, "")
}

// commit commits the index on HEAD.
func (tp *Tap) commit(cl *tapClone, message string) runner.Result {
	if maps.Equal(cl.head.Files, cl.index) {
		return runner.Result{Code: 1, Stdout: "On branch " + cl.branch + "\nnothing to commit, working tree clean\n"}
	}
	cl.head = TapCommit{ID: tp.nextID(), Parent: cl.head.ID, Message: message, Files: maps.Clone(cl.index)}
	return ok("[" + cl.branch + " " + cl.head.ID[:7] + "] " + message + "\n")
}

// push pushes HEAD to the branch refspec names, as git push --porcelain
// says it: onto the tap's tip alone, else rejected, as a fetch first where
// the clone hasn't fetched that tip, else as no fast-forward.
func (tp *Tap) push(cl *tapClone, refspec string) runner.Result {
	if refspec != "HEAD:refs/heads/"+tp.Branch {
		return failed(1, "fakemac: push "+refspec+": the tap takes its branch alone")
	}
	if cl.origin != tp.URL {
		return failed(128, "fatal: '"+cl.origin+"' does not appear to be a git repository")
	}
	tip, to := tp.Tip(), "To "+tp.URL+"\n"
	switch {
	case cl.head.ID == tip.ID:
		return ok(to + "=\t" + refspec + "\t[up to date]\nDone\n")
	case cl.head.Parent != tip.ID:
		why := "non-fast-forward"
		if cl.fetched.ID != tip.ID {
			why = "fetch first"
		}
		return runner.Result{
			Code:   1,
			Stdout: to + "!\t" + refspec + "\t[rejected] (" + why + ")\n",
			Stderr: "error: failed to push some refs to '" + tp.URL + "'\n",
		}
	}
	tp.Commits = append(tp.Commits, cl.head)
	cl.fetched = cl.head
	return ok(to + " \t" + refspec + "\t" + tip.ID[:7] + ".." + cl.head.ID[:7] + "\nDone\n")
}

// checkOut writes files into the clone at dir, removing each file was held
// that files doesn't.
func checkOut(dir string, was, files map[string]string) error {
	for path := range was {
		if _, kept := files[path]; !kept {
			if err := os.Remove(filepath.Join(dir, path)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	for path, text := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// filesIn are the files in the clone at dir, from its top, but its .git.
func filesIn(dir string) []string {
	var found []string
	_ = filepath.WalkDir(dir, func(full string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == ".git":
			return filepath.SkipDir
		case d.IsDir():
			return nil
		}
		path, err := filepath.Rel(dir, full)
		found = append(found, path)
		return err
	})
	slices.Sort(found)
	return found
}

// diff is git diff of from to to, each file that differs whole in one hunk.
func diff(from, to map[string]string) string {
	both := map[string]string{}
	maps.Copy(both, from)
	maps.Copy(both, to)
	var out strings.Builder
	for _, path := range slices.Sorted(maps.Keys(both)) {
		before, inFrom := from[path]
		after, inTo := to[path]
		if inFrom == inTo && before == after {
			continue
		}
		out.WriteString("diff --git a/" + path + " b/" + path + "\n")
		old, now := "a/"+path, "b/"+path
		switch {
		case !inFrom:
			out.WriteString("new file mode 100644\n")
			old = "/dev/null"
		case !inTo:
			out.WriteString("deleted file mode 100644\n")
			now = "/dev/null"
		}
		gone, come := lines(before), lines(after)
		fmt.Fprintf(&out, "--- %s\n+++ %s\n@@ -%s +%s @@\n", old, now, hunkRange(len(gone)), hunkRange(len(come)))
		for _, l := range gone {
			out.WriteString("-" + l + "\n")
		}
		for _, l := range come {
			out.WriteString("+" + l + "\n")
		}
	}
	return out.String()
}

// lines are text's lines, without their ends.
func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// hunkRange is a hunk's range of n lines from the first, as git says it.
func hunkRange(n int) string {
	if n == 0 {
		return "0,0"
	}
	return fmt.Sprintf("1,%d", n)
}
