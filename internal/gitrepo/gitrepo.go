// Package gitrepo is press's git: the one place git runs, reading the
// repository press runs in and making and removing the worktrees it builds
// in, each command in the repository's root.
package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// Repo is the git repository press runs in.
type Repo struct {
	// Root is the top of its checkout.
	Root string
	r    runner.Runner
	// leftOut is the bookkeeping Clean leaves out.
	leftOut []config.Bookkeeping
}

// New is the repository whose checkout's top is root, its commands run by r.
func New(r runner.Runner, root string) *Repo { return &Repo{Root: root, r: r} }

// command is git run with args in dir, in the C locale: press reads git's
// words, which a git built with gettext otherwise says in the user's
// language. LC_ALL wins over LANG, LC_MESSAGES and LANGUAGE alike.
func command(dir string, args ...string) runner.Command {
	return runner.Command{Name: "git", Args: args, Dir: dir, Env: []string{"LC_ALL=C"}}
}

// Command is git run with args in dir as press runs every git, for another
// repository than the one press runs in: the tap's clone.
func Command(dir string, args ...string) runner.Command { return command(dir, args...) }

// noRepository is git saying a folder is in no checkout: in no repository,
// or in a repository's own .git or a bare one. A warning may come first.
var noRepository = regexp.MustCompile(`(?m)^fatal: (not a git repository|this operation must be run in a work tree)`)

// Find finds the repository dir is in, and whether there is one: none
// where git says dir is in no checkout, or there's no git, which press check
// then says. git failing any other way, as on a repository it won't trust,
// fails.
func Find(ctx context.Context, r runner.Runner, dir string) (*Repo, bool, error) {
	res := r.Run(ctx, command(dir, "rev-parse", "--show-toplevel"))
	if err := ctx.Err(); err != nil {
		return nil, false, fmt.Errorf("find the git repository: %w", err)
	}
	switch {
	case res.OK():
		return New(r, strings.TrimSpace(res.Stdout)), true, nil
	case res.Code == runner.CodeNotFound, res.Code == 128 && noRepository.MatchString(res.Stderr):
		return nil, false, nil
	}
	return nil, false, failed(res, "git can't say which repository "+dir+" is in")
}

// git runs git with args in the root, and what it came to.
func (g *Repo) git(ctx context.Context, args ...string) (runner.Result, error) {
	res := g.r.Run(ctx, command(g.Root, args...))
	if err := ctx.Err(); err != nil {
		return res, fmt.Errorf("git %s: %w", args[0], err)
	}
	return res, nil
}

// must runs git with args in the root, failing with why where it fails.
func (g *Repo) must(ctx context.Context, why string, args ...string) (string, error) {
	res, err := runner.Must(ctx, g.r, command(g.Root, args...), why)
	return strings.TrimSpace(res.Stdout), err
}

// answer runs a git that answers yes or no by its code, 0 or 1: any other
// code fails with why.
func (g *Repo) answer(ctx context.Context, why string, args ...string) (bool, error) {
	res, err := g.git(ctx, args...)
	if err != nil {
		return false, err
	}
	return yesOrNo(res, why)
}

// yesOrNo is res as git's yes or no, 0 or 1: any other code fails with why.
func yesOrNo(res runner.Result, why string) (bool, error) {
	switch res.Code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	}
	return false, failed(res, why)
}

// failed is git's run res, failing, said as why, then what git said.
func failed(res runner.Result, why string) error {
	if said := res.Both(); said != "" {
		return failure.Failf("%s: %s", why, said)
	}
	return failure.Fail(why, "")
}

// Show is the text of path at ref, and whether ref holds it. ref is read as
// the commit it names first, so a branch of a tag's name can't make it
// ambiguous, then whether that commit holds path, as git's quiet verify says
// by exiting 1 in any language.
func (g *Repo) Show(ctx context.Context, ref, path string) (text string, found bool, err error) {
	why := "git can't show " + path + " at " + ref
	commit, named, err := g.commitOf(ctx, ref, why)
	switch {
	case err != nil:
		return "", false, err
	case !named:
		return "", false, failure.Failf("%s: %s names no commit", why, ref)
	}
	held, err := g.answer(ctx, why, "rev-parse", "-q", "--verify", commit+":"+path)
	if err != nil || !held {
		return "", false, err
	}
	res, err := runner.Must(ctx, g.r, command(g.Root, "show", commit+":"+path), why)
	if err != nil {
		return "", false, err
	}
	return res.Stdout, true, nil
}

// Commit is the commit ref names, refused where it names none.
func (g *Repo) Commit(ctx context.Context, ref string) (string, error) {
	commit, named, err := g.commitOf(ctx, ref, "git can't say which commit "+ref+" names")
	switch {
	case err != nil:
		return "", err
	case !named && ref == "HEAD":
		return "", failure.Fail("HEAD names no commit to build", "make the repository's first commit: press builds a commit, never the checkout as it stands")
	case !named:
		return "", failure.Failf("%s names no commit to build", ref)
	}
	return commit, nil
}

// commitOf is the commit ref names, and whether it names one, as git's quiet
// verify says by exiting 1: git failing any other way fails with why.
func (g *Repo) commitOf(ctx context.Context, ref, why string) (commit string, named bool, err error) {
	res, err := g.git(ctx, "rev-parse", "-q", "--verify", ref+"^{commit}")
	if err != nil {
		return "", false, err
	}
	named, err = yesOrNo(res, why)
	return strings.TrimSpace(res.Stdout), named, err
}

// Head is the commit HEAD names.
func (g *Repo) Head(ctx context.Context) (string, error) {
	return g.must(ctx, "git can't read HEAD", "rev-parse", "HEAD")
}

// Clean reports whether the checkout is as HEAD has it: no tracked file
// changed, no submodule moved, and no file untracked that git doesn't
// ignore, whatever the user's settings, but the bookkeeping LeaveOut names.
// A path listed whole is left out of git's status, a folder with all it
// holds; a path with a line pattern is left out of it too, then may differ
// from HEAD's on its version line alone. Where such a file is why the
// checkout isn't clean, change says how; it's none where git's status lists
// the change.
func (g *Repo) Clean(ctx context.Context) (clean bool, change Change, err error) {
	args := []string{"status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"}
	if len(g.leftOut) > 0 {
		args = append(args, "--")
	}
	for _, b := range g.leftOut {
		args = append(args, ":(top,literal,exclude)"+b.Path)
	}
	changed, err := g.must(ctx, "git can't say whether the checkout has changes", args...)
	if err != nil || changed != "" {
		return false, Change{}, err
	}
	for _, b := range g.leftOut {
		if b.Line == "" {
			continue
		}
		if change, err := g.versionLineAloneInCheckout(ctx, b); change.Why != "" || err != nil {
			return false, change, err
		}
	}
	return true, Change{}, nil
}

// LeaveOut has Clean, and so the unmoved check, leave bookkeeping out: the
// files a release may change before its tag, each a path from the top of
// the checkout.
func (g *Repo) LeaveOut(bookkeeping []config.Bookkeeping) { g.leftOut = slices.Clone(bookkeeping) }

// Origin is the URL the remote origin names, and whether there's one: git
// exits 2 for a remote it hasn't.
func (g *Repo) Origin(ctx context.Context) (url string, found bool, err error) {
	why := "git can't say where origin is"
	res, err := g.git(ctx, "remote", "get-url", "origin")
	switch {
	case err != nil:
		return "", false, err
	case res.Code == 2:
		return "", false, nil
	case !res.OK():
		return "", false, failed(res, why)
	}
	return strings.TrimSpace(res.Stdout), true, nil
}

// Tagged reports whether tag is a tag.
func (g *Repo) Tagged(ctx context.Context, tag string) (bool, error) {
	return g.answer(ctx, "git can't say whether "+tag+" is a tag", "rev-parse", "-q", "--verify", "refs/tags/"+tag)
}

// IsAncestor reports whether commit a is b or comes before it. A commit this
// clone doesn't have comes before nothing, as git's 128 says.
func (g *Repo) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	res, err := g.git(ctx, "merge-base", "--is-ancestor", a, b)
	if err != nil || res.Code == 128 {
		return false, err
	}
	return yesOrNo(res, "git can't say whether "+b+" comes after "+a)
}

// ChangedBeyond are the files that differ between a and b, a submodule's
// commit among them whatever the user's settings, but those in exclude,
// each a path from the repository's top taken literally, a folder with all
// it holds. They're as named: git quotes a name not in ASCII, and trims
// none, but where it lists them each ending in NUL.
func (g *Repo) ChangedBeyond(ctx context.Context, a, b string, exclude []string) ([]string, error) {
	args := []string{"diff", "--name-only", "-z", "--ignore-submodules=none", a, b, "--", "."}
	for _, p := range exclude {
		args = append(args, ":(top,literal,exclude)"+p)
	}
	res, err := runner.Must(ctx, g.r, command(g.Root, args...), "git couldn't compare "+b+" with "+a)
	if err != nil || res.Stdout == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(res.Stdout, "\x00"), "\x00"), nil
}

// WorktreeAdd checks commit out, detached, into a worktree at dir.
func (g *Repo) WorktreeAdd(ctx context.Context, dir, commit string) error {
	_, err := g.must(ctx, "git couldn't make a worktree of "+commit, "worktree", "add", "--quiet", "--detach", dir, commit)
	return err
}

// WorktreeRemove removes the worktree at dir, changed or not, and git's note
// of it, by its path: a folder git never made is left for its caller. Where
// git can't, as an older git can't once the folder has gone, git's one note
// of it is forgotten by hand. No other worktree's note is touched, nor
// pruned, though its folder be missing, as one on a volume not mounted is.
func (g *Repo) WorktreeRemove(ctx context.Context, dir string) error {
	res, err := g.git(ctx, "worktree", "remove", "-f", "-f", dir)
	if err != nil || res.OK() {
		return err
	}
	return g.forgetWorktree(ctx, dir)
}

// forgetWorktree drops git's note of the worktree at dir: the folder in the
// common git folder's worktrees whose gitdir names dir's .git, and no other.
// The two are compared as resolved, as git writes a gitdir with its links
// resolved, or relative to its note's folder where worktree.useRelativePaths
// is set.
func (g *Repo) forgetWorktree(ctx context.Context, dir string) error {
	common, err := g.must(ctx, "git can't say where it notes its worktrees", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	noted := filepath.Join(common, "worktrees")
	entries, err := os.ReadDir(noted)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read git's notes of its worktrees: %w", err)
	}
	want := resolved(filepath.Join(dir, ".git"))
	for _, e := range entries {
		note := filepath.Join(noted, e.Name())
		gitdir, err := os.ReadFile(filepath.Join(note, "gitdir"))
		if err != nil {
			continue
		}
		named := strings.TrimSuffix(string(gitdir), "\n")
		if !filepath.IsAbs(named) {
			named = filepath.Join(note, named)
		}
		if resolved(named) != want {
			continue
		}
		if err := os.RemoveAll(note); err != nil {
			return fmt.Errorf("forget the worktree %s: %w", dir, err)
		}
	}
	return nil
}

// resolved is path, cleaned, its links resolved as far as it's there: the
// rest, gone, is joined on as named.
func resolved(path string) string {
	there, gone := filepath.Clean(path), ""
	for {
		if real, err := filepath.EvalSymlinks(there); err == nil {
			return filepath.Join(real, gone)
		}
		up := filepath.Dir(there)
		if up == there {
			return filepath.Clean(path)
		}
		gone = filepath.Join(filepath.Base(there), gone)
		there = up
	}
}

// Tracked reports whether git tracks path.
func (g *Repo) Tracked(ctx context.Context, path string) (bool, error) {
	return g.answer(ctx, "git can't say whether it tracks "+path, "ls-files", "--error-unmatch", "--", path)
}

// TracksAt reports whether commit tracks path, a file or a folder.
func (g *Repo) TracksAt(ctx context.Context, commit, path string) (bool, error) {
	listed, err := g.must(ctx, "git can't list "+path+" at "+commit, "ls-tree", commit, "--", path)
	return listed != "", err
}

// Ignored reports whether git ignores path.
func (g *Repo) Ignored(ctx context.Context, path string) (bool, error) {
	return g.answer(ctx, "git can't say whether it ignores "+path, "check-ignore", "-q", "--", path)
}
