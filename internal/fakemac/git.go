package fakemac

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner"
)

// getenv is the variable name as c runs with it: c's own, else the Mac's,
// but where c withholds it.
func (m *Mac) getenv(c runner.Command, name string) string {
	for _, kv := range slices.Backward(c.Env) {
		if value, ok := strings.CutPrefix(kv, name+"="); ok {
			return value
		}
	}
	if c.Withholds(name) {
		return ""
	}
	return m.Env[name]
}

// gitFolder is the folder of the repository git, run as c, acts on: the
// work tree GIT_WORK_TREE names, else GIT_DIR's folder, else the folder it
// runs in.
func (m *Mac) gitFolder(c runner.Command) string {
	if tree := m.getenv(c, "GIT_WORK_TREE"); tree != "" {
		return tree
	}
	if dir := m.getenv(c, "GIT_DIR"); dir != "" {
		return filepath.Dir(dir)
	}
	return c.Dir
}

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
	// Origin is the URL the remote origin names, "" for no origin.
	Origin string
}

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
		Origin:    "git@github.com:example/example.git",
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

// Write writes text at path in the checkout, HEAD's commit left as it is: a
// file git doesn't track, or a change to one it does.
func (r *Repo) Write(path, text string) {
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
	case gitrepo.IsCommit(ref):
		_, ok := r.Commits[ref]
		return ref, ok
	}
	return "", false
}

// git simulates git in the repository, and on the tap and its clones by
// the tap's simulation.
func (m *Mac) git(c runner.Command) runner.Result {
	if len(c.Args) > 0 && m.Tap.takes(m, c) {
		return m.Tap.git(m, c)
	}
	c.Dir = m.gitFolder(c)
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
	case slices.Equal(args, []string{"status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"}):
		return r.status(nil)
	case len(args) > 5 && slices.Equal(args[:5], []string{"status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none", "--"}):
		if leftOut, excluded := leftOutBy(args[5:]); excluded {
			return r.status(leftOut)
		}
	case len(args) == 4 && slices.Equal(args[:2], []string{"merge-base", "--is-ancestor"}):
		return r.ancestor(args[2], args[3])
	case len(args) >= 7 && slices.Equal(args[:4], []string{"diff", "--name-only", "-z", "--ignore-submodules=none"}) && args[6] == "--":
		return r.diff(args[4], args[5], args[7:], "\x00")
	case len(args) >= 5 && slices.Equal(args[:2], []string{"diff", "--name-only"}) && args[4] == "--":
		return r.diff(args[2], args[3], args[5:], "\n")
	case len(args) == 4 && args[0] == "ls-tree" && args[2] == "--":
		return r.lsTree(args[1], args[3])
	case len(args) == 6 && slices.Equal(args[:4], []string{"worktree", "add", "--quiet", "--detach"}):
		return r.worktreeAdd(args[4], args[5])
	case len(args) == 5 && slices.Equal(args[:4], []string{"worktree", "remove", "-f", "-f"}):
		return r.worktreeRemove(args[4])
	case slices.Equal(args, []string{"rev-parse", "--path-format=absolute", "--git-common-dir"}):
		return ok(filepath.Join(r.Root, ".git") + "\n")
	case len(args) == 4 && slices.Equal(args[:3], []string{"ls-files", "--error-unmatch", "--"}):
		return r.tracked(args[3])
	case len(args) == 4 && slices.Equal(args[:3], []string{"check-ignore", "-q", "--"}):
		return r.ignored(args[3])
	case slices.Equal(args, []string{"remote", "get-url", "origin"}):
		return r.origin()
	}
	return m.unexpected(c)
}

// origin is the URL origin names, as git remote get-url says it: exit 2
// where there's no origin.
func (r *Repo) origin() runner.Result {
	if r.Origin == "" {
		return failed(2, "error: No such remote 'origin'")
	}
	return ok(r.Origin + "\n")
}

func (r *Repo) topLevel(dir string) runner.Result {
	if dir == r.Root || strings.HasPrefix(dir, r.Root+"/") {
		return ok(r.Root + "\n")
	}
	return failed(128, "fatal: not a git repository (or any of the parent directories): .git")
}

// verify answers git's quiet verify of spec: a tag, a ref's commit, or a
// path at a ref, the object's name where there's one, else 1, saying
// nothing, as git does in any language.
func (r *Repo) verify(spec string) runner.Result {
	if tag, isTag := strings.CutPrefix(spec, "refs/tags/"); isTag {
		if c := r.Tags[tag]; c != "" {
			return ok(c + "\n")
		}
		return failed(1, "")
	}
	if ref, path, isPath := strings.Cut(spec, ":"); isPath {
		return r.verifyPath(ref, path)
	}
	if c, found := r.resolve(strings.TrimSuffix(spec, "^{commit}")); found {
		return ok(c + "\n")
	}
	return failed(1, "")
}

// verifyPath answers git's quiet verify of path at ref: a file's blob, or
// a folder's tree, as ls-tree names them.
func (r *Repo) verifyPath(ref, path string) runner.Result {
	c, found := r.resolve(ref)
	if !found {
		return failed(1, "")
	}
	files := r.Commits[c]
	if _, isFile := files[path]; isFile {
		return ok(strings.Repeat("1", 40) + "\n")
	}
	for tracked := range files {
		if under(tracked, path) {
			return ok(strings.Repeat("2", 40) + "\n")
		}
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

// excludePathspec is the pathspec magic that leaves one path, named from the
// top and taken literally, out of what git status reads.
const excludePathspec = ":(top,literal,exclude)"

// leftOutBy is the paths specs leave out of git status, and whether each
// of specs is excludePathspec's.
func leftOutBy(specs []string) ([]string, bool) {
	paths := make([]string, len(specs))
	for i, spec := range specs {
		path, found := strings.CutPrefix(spec, excludePathspec)
		if !found {
			return nil, false
		}
		paths[i] = path
	}
	return paths, true
}

// status lists the checkout's changes as git status --porcelain does,
// leaving out each path of leftOut, and all it holds where it's a folder:
// each tracked file changed or gone, then each file in the checkout git
// neither tracks nor ignores, a folder holding nothing tracked named once,
// as itself.
func (r *Repo) status(leftOut []string) runner.Result {
	changed, err := r.changed(leftOut)
	if err != nil {
		return r.unreadable(err)
	}
	untracked, err := r.untracked(leftOut)
	if err != nil {
		return r.unreadable(err)
	}
	var out strings.Builder
	for _, path := range slices.Sorted(maps.Keys(changed)) {
		out.WriteString(changed[path] + " " + quoted(path) + "\n")
	}
	for _, path := range untracked {
		out.WriteString("?? " + quoted(path) + "\n")
	}
	return ok(out.String())
}

// unreadable fails the test, the checkout unreadable as err says, and is
// git failing.
func (r *Repo) unreadable(err error) runner.Result {
	r.t.Errorf("fakemac: read the checkout: %v", err)
	return failed(128, "fatal: "+err.Error())
}

// changed are the tracked files the checkout changed, but leftOut, each
// with status's code for it: main.go where Dirty, and each file HEAD holds
// that the checkout holds otherwise, " M", or not at all, " D".
func (r *Repo) changed(leftOut []string) (map[string]string, error) {
	codes := map[string]string{}
	if r.Dirty {
		codes["main.go"] = " M"
	}
	for path, text := range r.Commits[r.Head] {
		data, err := os.ReadFile(filepath.Join(r.Root, path))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			codes[path] = " D"
		case err != nil:
			return nil, err
		case string(data) != text:
			codes[path] = " M"
		}
	}
	maps.DeleteFunc(codes, func(path, _ string) bool { return leftOutOf(path, leftOut) })
	return codes, nil
}

// untracked are the paths status lists as untracked, sorted, but leftOut.
func (r *Repo) untracked(leftOut []string) ([]string, error) {
	listed := map[string]bool{}
	err := filepath.WalkDir(r.Root, func(full string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == ".git":
			return filepath.SkipDir
		case d.IsDir():
			return nil
		}
		path, err := filepath.Rel(r.Root, full)
		if err != nil {
			return err
		}
		if _, tracked := r.Commits[r.Head][path]; !tracked && !leftOutOf(path, leftOut) && !r.ignored(path).OK() {
			listed[r.untrackedName(path)] = true
		}
		return nil
	})
	return slices.Sorted(maps.Keys(listed)), err
}

// leftOutOf reports whether path is one of leftOut, or in it.
func leftOutOf(path string, leftOut []string) bool {
	return slices.ContainsFunc(leftOut, func(dir string) bool { return under(path, dir) })
}

// untrackedName is how status names the untracked file path: by the
// outermost folder holding it that holds nothing tracked, else by itself.
func (r *Repo) untrackedName(path string) string {
	parts := strings.Split(path, "/")
	for i := 1; i < len(parts); i++ {
		if dir := strings.Join(parts[:i], "/"); !r.holdsTracked(dir) {
			return dir + "/"
		}
	}
	return path
}

// holdsTracked reports whether HEAD tracks a file in the folder dir.
func (r *Repo) holdsTracked(dir string) bool {
	for tracked := range r.Commits[r.Head] {
		if under(tracked, dir) {
			return true
		}
	}
	return false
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
// exclude), :! or :^ taking such a path away. Each name ends in end: a NUL,
// the name as it is, as with -z, or a newline, the name quoted as git
// quotes one.
func (r *Repo) diff(a, b string, specs []string, end string) runner.Result {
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
	var out strings.Builder
	for _, path := range changed {
		if end == "\n" {
			path = quoted(path)
		}
		out.WriteString(path + end)
	}
	return ok(out.String())
}

// quoted is path as git lists it but with -z: in double quotes, with C's
// escapes, where it holds a control character, a quote, a backslash or a
// byte not in ASCII, as core.quotePath has it by default; else as it is.
func quoted(path string) string {
	escapes := map[byte]string{'\a': `\a`, '\b': `\b`, '\t': `\t`, '\n': `\n`, '\v': `\v`, '\f': `\f`, '\r': `\r`, '"': `\"`, '\\': `\\`}
	var b strings.Builder
	plain := true
	for i := range len(path) {
		c := path[i]
		switch escape, named := escapes[c]; {
		case named:
			b.WriteString(escape)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, `\%03o`, c)
		default:
			b.WriteByte(c)
			continue
		}
		plain = false
	}
	if plain {
		return path
	}
	return `"` + b.String() + `"`
}

// excludedPath is the path an excluding pathspec takes away, and whether
// spec is one. The fake takes every path literally, as press names each.
func excludedPath(spec string) (string, bool) {
	for _, magic := range []string{excludePathspec, ":(top,exclude)", ":(exclude,top)", ":(exclude)", ":!", ":^"} {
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
	return "100644 blob " + strings.Repeat("1", 40) + "\t" + quoted(path) + "\n"
}

// folderEntry is ls-tree's line of the folder path.
func folderEntry(path string) string {
	return "040000 tree " + strings.Repeat("2", 40) + "\t" + quoted(path) + "\n"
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

// worktreeRemove removes the worktree at dir and git's note of it, or the
// note alone where its folder has gone, as git 2.56 does.
func (r *Repo) worktreeRemove(dir string) runner.Result {
	if _, noted := r.Worktrees[dir]; !noted {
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
