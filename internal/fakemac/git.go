package fakemac

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/runner"
)

// Repo is the Mac's git repository.
type Repo struct {
	t testing.TB
	// Root is the top of its checkout.
	Root string
	// Head is the commit HEAD names.
	Head string
	// Commits are each commit's tracked files, by path, as git show finds
	// them and a worktree of it holds them.
	Commits map[string]map[string]string
	// Parents are each commit's parents, by which merge-base tells which
	// comes before which.
	Parents map[string][]string
	// Tags are each tag's commit.
	Tags map[string]string
	// Dirty is a checkout whose tracked files have changes.
	Dirty bool
	// Ignored are the paths git ignores, each a file or a folder.
	Ignored []string
	// Worktrees are each worktree's commit, by its folder, as go reads the
	// commit it builds from.
	Worktrees map[string]string
}

// commitRule is a commit's name.
var commitRule = regexp.MustCompile(`^[0-9a-f]{40}$`)

func newRepo(tb testing.TB, root string) *Repo {
	tb.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		tb.Fatal(err)
	}
	return &Repo{
		t: tb, Root: root, Head: Commit,
		Commits:   map[string]map[string]string{Commit: {}},
		Parents:   map[string][]string{},
		Tags:      map[string]string{},
		Worktrees: map[string]string{},
	}
}

// Track commits text at path in HEAD's commit, and writes it in the
// checkout.
func (r *Repo) Track(path, text string) {
	r.t.Helper()
	if r.Commits[r.Head] == nil {
		r.Commits[r.Head] = map[string]string{}
	}
	r.Commits[r.Head][path] = text
	r.write(path, text)
}

// Child commits files as a child of parent, under the name commit, and
// gives that name.
func (r *Repo) Child(parent, commit string, files map[string]string) string {
	r.Commits[commit] = maps.Clone(files)
	r.Parents[commit] = []string{parent}
	return commit
}

// Untracked writes text at path in the checkout, which git doesn't track.
func (r *Repo) Untracked(path, text string) {
	r.t.Helper()
	r.write(path, text)
}

// Ignore has git ignore each path, a file or a folder.
func (r *Repo) Ignore(paths ...string) { r.Ignored = append(r.Ignored, paths...) }

func (r *Repo) write(path, text string) {
	r.t.Helper()
	full := filepath.Join(r.Root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// resolve is the commit ref names: HEAD, a tag or a commit.
func (r *Repo) resolve(ref string) (string, bool) {
	switch {
	case ref == "HEAD":
		return r.Head, true
	case r.Tags[ref] != "":
		return r.Tags[ref], true
	case commitRule.MatchString(ref):
		_, ok := r.Commits[ref]
		return ref, ok
	}
	return "", false
}

// git simulates git in the repository.
func (m *Mac) git(c runner.Command) runner.Result {
	r := m.Repo
	args := c.Args
	switch {
	case slices.Equal(args, []string{"rev-parse", "--show-toplevel"}):
		return r.topLevel(c.Dir)
	case slices.Equal(args, []string{"rev-parse", "HEAD"}):
		return ok(r.Head + "\n")
	case len(args) == 4 && slices.Equal(args[:3], []string{"rev-parse", "-q", "--verify"}):
		return r.verify(args[3])
	case len(args) == 2 && args[0] == "show":
		return r.show(args[1])
	case slices.Equal(args, []string{"status", "--porcelain", "--untracked-files=no"}):
		return r.status()
	case len(args) == 4 && slices.Equal(args[:2], []string{"merge-base", "--is-ancestor"}):
		return r.ancestor(args[2], args[3])
	case len(args) >= 5 && slices.Equal(args[:2], []string{"diff", "--name-only"}) && args[4] == "--":
		return r.diff(args[2], args[3], args[5:])
	case len(args) == 4 && args[0] == "ls-tree" && args[2] == "--":
		return r.lsTree(args[1], args[3])
	case len(args) == 6 && slices.Equal(args[:4], []string{"worktree", "add", "--quiet", "--detach"}):
		return r.worktreeAdd(args[4], args[5])
	case len(args) == 5 && slices.Equal(args[:4], []string{"worktree", "remove", "-f", "-f"}):
		return r.worktreeRemove(args[4])
	case slices.Equal(args, []string{"worktree", "prune"}):
		return ok("")
	case len(args) == 4 && slices.Equal(args[:3], []string{"ls-files", "--error-unmatch", "--"}):
		return r.tracked(args[3])
	case len(args) == 4 && slices.Equal(args[:3], []string{"check-ignore", "-q", "--"}):
		return r.ignored(args[3])
	}
	return m.unexpected(c)
}

func (r *Repo) topLevel(dir string) runner.Result {
	if dir == r.Root || strings.HasPrefix(dir, r.Root+"/") {
		return ok(r.Root + "\n")
	}
	return failed(128, "fatal: not a git repository (or any of the parent directories): .git")
}

func (r *Repo) verify(spec string) runner.Result {
	if tag, isTag := strings.CutPrefix(spec, "refs/tags/"); isTag {
		if c := r.Tags[tag]; c != "" {
			return ok(c + "\n")
		}
		return failed(1, "")
	}
	if c, found := r.resolve(strings.TrimSuffix(spec, "^{commit}")); found {
		return ok(c + "\n")
	}
	return failed(1, "")
}

func (r *Repo) show(spec string) runner.Result {
	ref, path, _ := strings.Cut(spec, ":")
	c, found := r.resolve(ref)
	if !found {
		return failed(128, "fatal: invalid object name '"+ref+"'.")
	}
	text, held := r.Commits[c][path]
	if !held {
		return failed(128, "fatal: path '"+path+"' does not exist in '"+ref+"'")
	}
	return ok(text)
}

func (r *Repo) status() runner.Result {
	if r.Dirty {
		return ok(" M main.go\n")
	}
	return ok("")
}

// ancestor answers whether a is b or one of b's ancestors, by Parents; 128
// for a commit the repository doesn't have.
func (r *Repo) ancestor(a, b string) runner.Result {
	from, foundA := r.resolve(a)
	to, foundB := r.resolve(b)
	switch {
	case !foundA:
		return failed(128, "fatal: Not a valid commit name "+a)
	case !foundB:
		return failed(128, "fatal: Not a valid commit name "+b)
	}
	seen := map[string]bool{}
	for next := []string{to}; len(next) > 0; {
		c := next[0]
		next = next[1:]
		if c == from {
			return ok("")
		}
		if !seen[c] {
			seen[c] = true
			next = append(next, r.Parents[c]...)
		}
	}
	return failed(1, "")
}

// diff names the files that differ between a and b that specs match: "." or
// a path matching a path or a folder holding it, and :(exclude), :(top,
// exclude), :! or :^ taking such a path away.
func (r *Repo) diff(a, b string, specs []string) runner.Result {
	from, foundA := r.resolve(a)
	to, foundB := r.resolve(b)
	if !foundA || !foundB {
		return failed(128, "fatal: bad revision")
	}
	var include, exclude []string
	for _, spec := range specs {
		if path, excluded := excludedPath(spec); excluded {
			exclude = append(exclude, path)
		} else {
			include = append(include, spec)
		}
	}
	var changed []string
	files := maps.Clone(r.Commits[from])
	maps.Copy(files, r.Commits[to])
	for _, path := range slices.Sorted(maps.Keys(files)) {
		before, inA := r.Commits[from][path]
		after, inB := r.Commits[to][path]
		if inA == inB && before == after {
			continue
		}
		if (len(include) == 0 || matchesAny(path, include)) && !matchesAny(path, exclude) {
			changed = append(changed, path)
		}
	}
	if len(changed) == 0 {
		return ok("")
	}
	return ok(strings.Join(changed, "\n") + "\n")
}

// excludedPath is the path an excluding pathspec takes away, and whether
// spec is one.
func excludedPath(spec string) (string, bool) {
	for _, magic := range []string{":(top,exclude)", ":(exclude,top)", ":(exclude)", ":!", ":^"} {
		if path, found := strings.CutPrefix(spec, magic); found {
			return path, true
		}
	}
	return "", false
}

// matchesAny reports whether a pathspec among specs matches path: "." every
// path, else the path itself or a folder holding it.
func matchesAny(path string, specs []string) bool {
	return slices.ContainsFunc(specs, func(spec string) bool {
		return spec == "." || under(path, spec)
	})
}

// under reports whether path is dir or inside it.
func under(path, dir string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }

// lsTree lists what commit holds at path: the file, or the folder holding
// files; with a slash last, what the folder holds, as git does.
func (r *Repo) lsTree(ref, path string) runner.Result {
	c, found := r.resolve(ref)
	if !found {
		return failed(128, "fatal: Not a valid object name "+ref)
	}
	files := r.Commits[c]
	if dir, inside := strings.CutSuffix(path, "/"); inside {
		return ok(entriesIn(files, dir))
	}
	if _, isFile := files[path]; isFile {
		return ok(fileEntry(path))
	}
	for tracked := range files {
		if under(tracked, path) {
			return ok(folderEntry(path))
		}
	}
	return ok("")
}

// entriesIn are ls-tree's lines of what the folder dir holds among files:
// each file and folder in it, but not what those folders hold.
func entriesIn(files map[string]string, dir string) string {
	lines := map[string]string{}
	for tracked := range files {
		rest, inside := strings.CutPrefix(tracked, dir+"/")
		if !inside {
			continue
		}
		name, _, deeper := strings.Cut(rest, "/")
		if deeper {
			lines[name] = folderEntry(dir + "/" + name)
		} else {
			lines[name] = fileEntry(dir + "/" + name)
		}
	}
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(lines)) {
		out.WriteString(lines[name])
	}
	return out.String()
}

// fileEntry is ls-tree's line of the file path.
func fileEntry(path string) string {
	return "100644 blob " + strings.Repeat("1", 40) + "\t" + path + "\n"
}

// folderEntry is ls-tree's line of the folder path.
func folderEntry(path string) string {
	return "040000 tree " + strings.Repeat("2", 40) + "\t" + path + "\n"
}

// worktreeAdd checks commit out into dir: every file it holds.
func (r *Repo) worktreeAdd(dir, commit string) runner.Result {
	files, found := r.Commits[commit]
	if !found {
		return failed(128, "fatal: invalid reference: "+commit)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return failed(128, "fatal: '"+dir+"' already exists")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return failed(128, "fatal: "+err.Error())
	}
	for path, text := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return failed(128, "fatal: "+err.Error())
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			return failed(128, "fatal: "+err.Error())
		}
	}
	r.Worktrees[dir] = commit
	return ok("")
}

func (r *Repo) worktreeRemove(dir string) runner.Result {
	if !exists(dir) {
		return failed(128, "fatal: '"+dir+"' is not a working tree")
	}
	if err := os.RemoveAll(dir); err != nil {
		return failed(128, "fatal: "+err.Error())
	}
	delete(r.Worktrees, dir)
	return ok("")
}

// tracked answers whether HEAD tracks path, a file or a folder holding one,
// as ls-files --error-unmatch does: with a slash last, only a folder.
func (r *Repo) tracked(path string) runner.Result {
	dir, onlyFolder := strings.CutSuffix(path, "/")
	for file := range r.Commits[r.Head] {
		if under(file, dir) && (!onlyFolder || file != dir) {
			return ok(file + "\n")
		}
	}
	return failed(1, "error: pathspec '"+path+"' did not match any file(s) known to git")
}

func (r *Repo) ignored(path string) runner.Result {
	for _, p := range r.Ignored {
		if under(path, p) {
			return ok("")
		}
	}
	return failed(1, "")
}
