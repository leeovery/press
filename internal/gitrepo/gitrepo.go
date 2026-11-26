// Package gitrepo is press's git: the one place git runs, reading the
// repository press runs in and making and removing the worktrees it builds
// in, each command in the repository's root.
package gitrepo

import (
	"context"
	"fmt"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// Repo is the git repository press runs in.
type Repo struct {
	// Root is the top of its checkout.
	Root string
	r    runner.Runner
}

// New is the repository whose checkout's top is root, its commands run by r.
func New(r runner.Runner, root string) *Repo { return &Repo{Root: root, r: r} }

// Find finds the repository dir is in, and whether there is one.
func Find(ctx context.Context, r runner.Runner, dir string) (*Repo, bool, error) {
	res := r.Run(ctx, runner.Command{Name: "git", Args: []string{"rev-parse", "--show-toplevel"}, Dir: dir})
	if err := ctx.Err(); err != nil {
		return nil, false, fmt.Errorf("find the git repository: %w", err)
	}
	if !res.OK() {
		return nil, false, nil
	}
	return New(r, strings.TrimSpace(res.Stdout)), true, nil
}

// git runs git with args in the root, and what it came to.
func (g *Repo) git(ctx context.Context, args ...string) (runner.Result, error) {
	res := g.r.Run(ctx, runner.Command{Name: "git", Args: args, Dir: g.Root})
	if err := ctx.Err(); err != nil {
		return res, fmt.Errorf("git %s: %w", args[0], err)
	}
	return res, nil
}

// must runs git with args in the root, failing with why where it fails.
func (g *Repo) must(ctx context.Context, why string, args ...string) (string, error) {
	res, err := runner.Must(ctx, g.r, runner.Command{Name: "git", Args: args, Dir: g.Root}, why)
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
	if said := res.Both(); said != "" {
		return false, failure.Failf("%s: %s", why, said)
	}
	return false, failure.Fail(why, "")
}

// Show is the text of path at ref, and whether ref holds it.
func (g *Repo) Show(ctx context.Context, ref, path string) (text string, found bool, err error) {
	res, err := g.git(ctx, "show", ref+":"+path)
	if err != nil || !res.OK() {
		return "", false, err
	}
	return res.Stdout, true, nil
}

// Commit is the commit ref names, refused where it names none.
func (g *Repo) Commit(ctx context.Context, ref string) (string, error) {
	res, err := g.git(ctx, "rev-parse", "-q", "--verify", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	if !res.OK() {
		return "", failure.Failf("%s names no commit to build", ref)
	}
	return strings.TrimSpace(res.Stdout), nil
}

// Head is the commit HEAD names.
func (g *Repo) Head(ctx context.Context) (string, error) {
	return g.must(ctx, "git can't read HEAD", "rev-parse", "HEAD")
}

// Clean reports whether the checkout's tracked files are as HEAD has them.
func (g *Repo) Clean(ctx context.Context) (bool, error) {
	changed, err := g.must(ctx, "git can't say whether the checkout has changes", "status", "--porcelain", "--untracked-files=no")
	return changed == "", err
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

// ChangedBeyond are the files that differ between a and b, but those in
// exclude, each a path from the repository's top.
func (g *Repo) ChangedBeyond(ctx context.Context, a, b string, exclude []string) ([]string, error) {
	args := []string{"diff", "--name-only", a, b, "--", "."}
	for _, p := range exclude {
		args = append(args, ":(top,exclude)"+p)
	}
	out, err := g.must(ctx, "git couldn't compare "+b+" with "+a, args...)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// WorktreeAdd checks commit out, detached, into a worktree at dir.
func (g *Repo) WorktreeAdd(ctx context.Context, dir, commit string) error {
	_, err := g.must(ctx, "git couldn't make a worktree of "+commit, "worktree", "add", "--quiet", "--detach", dir, commit)
	return err
}

// WorktreeRemove removes the worktree at dir, changed or not, and git's note
// of it, where git has one: a folder git never made is left for its caller.
func (g *Repo) WorktreeRemove(ctx context.Context, dir string) error {
	if _, err := g.git(ctx, "worktree", "remove", "-f", "-f", dir); err != nil {
		return err
	}
	_, err := g.git(ctx, "worktree", "prune")
	return err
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
