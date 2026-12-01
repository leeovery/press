package pipeline

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/work"
)

// inTree is build run on a fresh work folder holding j.Commit, the commit
// whose config j has: a worktree of it, given the checkout's
// worktree_include files, or, for a schema 1 App Store project, the
// checkout itself. A build of HEAD refuses a checkout whose tag wouldn't be
// what's built, before and after: an include git doesn't ignore is said as
// such first, as it's an untracked file too.
func inTree(build job.StepFunc) job.StepFunc {
	return func(ctx context.Context, j *job.Job) error {
		if err := refuseTree(ctx, j); err != nil {
			return beforeSetUpError{err}
		}
		if err := setUp(ctx, j); err != nil {
			return err
		}
		if err := build(ctx, j); err != nil {
			return err
		}
		if j.Ref == "" {
			return j.Repo.EnsureUnmoved(ctx, j.Commit)
		}
		return nil
	}
}

// beforeSetUpError is an error met before the build set the work folder
// up: nothing in it is this run's, so nothing is dropped, an earlier build
// waiting to be kept among it.
type beforeSetUpError struct{ error }

func (e beforeSetUpError) Unwrap() error { return e.error }

// refuseTree refuses a build of j before anything of its own is in the work
// folder: an App Store project's of a ref, an include the build can't have,
// or, for a build of HEAD, a checkout whose tag wouldn't be what's built.
func refuseTree(ctx context.Context, j *job.Job) error {
	p, head := j.Project, j.Ref == ""
	if p.BuildInCheckout && !head {
		return failure.Fail(
			"an App Store project is archived from the checkout, where its gitignored settings are, so not from "+j.Ref,
			"check out "+j.Ref+", then run press there",
		)
	}
	for _, path := range p.WorktreeInclude {
		if err := checkInclude(ctx, j, path); err != nil {
			return err
		}
	}
	if !head {
		return nil
	}
	if _, err := checkCheckout(ctx, j); err != nil {
		return err
	}
	return j.Repo.EnsureUnmoved(ctx, j.Commit)
}

// setUp clears the work folder, makes the worktree of j.Commit and gives it
// the includes, and saves the state of what's to be built. An App Store
// build's state carries its build number from the start, as the Python
// press's did.
func setUp(ctx context.Context, j *job.Job) error {
	w, p := j.Work, j.Project
	if err := w.Clear(ctx, j.Repo); err != nil {
		return fmt.Errorf("clear the work folder: %w", err)
	}
	for _, dir := range []string{w.Out, w.Dist, w.Temp, w.Embedded} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("make the work folder: %w", err)
		}
	}
	state := work.State{Version: j.Version, Commit: j.Commit, Ref: cmp.Or(j.Ref, "HEAD"), Head: j.Ref == ""}
	if p.Route() == config.RouteAppStore {
		state.BuildNumber = version.BuildNumber(j.Now())
	}
	if !p.BuildInCheckout {
		if err := j.Repo.WorktreeAdd(ctx, w.Tree, j.Commit); err != nil {
			return err
		}
		included, err := include(j.Repo.Root, w.Tree, p.WorktreeInclude)
		if err != nil {
			return err
		}
		state.Included = included
	}
	return w.Save(state)
}

// checkCheckout refuses a checkout whose HEAD isn't what the release tool is
// to tag: one with changes beyond the bookkeeping, or whose tag is made
// already. An App Store project's tag made at HEAD is a release built
// again. It says how the checkout stands.
func checkCheckout(ctx context.Context, j *job.Job) (string, error) {
	clean, change, err := j.Repo.Clean(ctx)
	if err != nil {
		return "", err
	}
	appStore := j.Project.Route() == config.RouteAppStore
	if !clean {
		builds := "builds"
		if appStore {
			builds = "archives"
		}
		return "", checkoutChanged(change, "press "+builds+" HEAD")
	}
	head, err := j.Repo.Head(ctx)
	if err != nil {
		return "", err
	}
	stands := "clean at " + gitrepo.Short(head)
	if len(j.Project.Bookkeeping) > 0 {
		stands += ", but for the bookkeeping"
	}
	tagged, err := j.Tagged(ctx)
	switch {
	case err != nil:
		return "", err
	case j.Tag == "":
		return stands, nil
	case !tagged:
		return stands + "; " + j.Tag + " is free", nil
	case !appStore:
		return "", failure.Fail(
			j.Tag+" is tagged already, so HEAD isn't what's to be tagged",
			"build the tag: "+j.Builds(j.Version, j.Tag)+" builds it",
		)
	}
	at, err := j.Repo.Commit(ctx, j.Tag)
	if err != nil {
		return "", err
	}
	if at != head {
		return "", failure.Fail(j.Tag+" is tagged already, at another commit than HEAD", "check out "+j.Tag+" to build it again")
	}
	return stands + "; " + j.Tag + " is HEAD", nil
}

// checkoutChanged refuses a checkout with changes, its fix led by what press
// makes of HEAD: change, where a bookkeeping file is one, else what git's
// status lists.
func checkoutChanged(change gitrepo.Change, makes string) error {
	if change.Why != "" {
		return failure.Fail("the checkout has changes: "+change.Why, makes+", so "+change.Undo)
	}
	return failure.Fail("the checkout has changes", makes+", so commit or remove them, or have git ignore them")
}

// checkInclude refuses a worktree_include path the build can't be given: one
// that isn't in the checkout; that git tracks, there or in the ref to build,
// whose worktree holds it already; that git doesn't ignore, as go would
// stamp a build beside it as modified; or a link that wouldn't resolve from
// the worktree.
func checkInclude(ctx context.Context, j *job.Job, path string) error {
	info, err := includeInfo(j.Repo.Root, path)
	if err != nil {
		return err
	}
	tracked, err := j.Repo.Tracked(ctx, path)
	if err != nil {
		return err
	}
	if tracked {
		return failure.Fail("worktree_include lists "+path+", which git tracks", "a worktree of the commit holds it already, so drop it from worktree_include")
	}
	if j.Ref != "" {
		tracked, err := j.Repo.TracksAt(ctx, j.Commit, path)
		if err != nil {
			return err
		}
		if tracked {
			return failure.Fail("worktree_include lists "+path+", which "+j.Ref+" tracks", "a worktree of "+j.Ref+" holds it already, so drop it from worktree_include")
		}
	}
	ignored, err := j.Repo.Ignored(ctx, path)
	if err != nil {
		return err
	}
	if !ignored {
		return failure.Fail("worktree_include lists "+path+", which git doesn't ignore", "add it to .gitignore: go stamps a build beside an untracked file git doesn't ignore as modified")
	}
	return checkResolves(j.Repo.Root, path, info)
}

// includeInfo is the worktree_include path in the checkout at root, refused
// where it isn't there.
func includeInfo(root, path string) (fs.FileInfo, error) {
	info, err := os.Lstat(filepath.Join(root, path))
	if err != nil {
		return nil, failure.Fail("worktree_include lists "+path+", which isn't in the checkout", "the build copies it from the checkout into the worktree, so put it there")
	}
	return info, nil
}

// checkResolves refuses path in the checkout at root, info its Lstat, where
// it's a link that wouldn't resolve from the worktree.
func checkResolves(root, path string, info fs.FileInfo) error {
	if info.Mode()&fs.ModeSymlink != 0 {
		return checkLink(root, path)
	}
	return nil
}

// checkLink refuses the link path in the checkout at root where it wouldn't
// resolve from its place in a worktree: a relative one climbing out of the
// repository, or one to nothing.
func checkLink(root, path string) error {
	target, err := os.Readlink(filepath.Join(root, path))
	if err != nil {
		return fmt.Errorf("read the link %s: %w", path, err)
	}
	if !filepath.IsAbs(target) && !filepath.IsLocal(filepath.Join(filepath.Dir(path), target)) {
		return danglingLink(path, target)
	}
	if _, err := os.Stat(filepath.Join(root, path)); err != nil {
		return danglingLink(path, target)
	}
	return nil
}

func danglingLink(path, target string) error {
	return failure.Fail(
		"worktree_include lists "+path+", a link to "+target+", which doesn't resolve from the worktree",
		"link to an absolute path, or to a file the worktree holds",
	)
}

// include copies each path from the checkout at root into the tree, with
// its modes and links, and gives the sha256 of each file copied by its
// path. Nothing is written outside the tree, and no link in it is followed
// to write: a path, or a folder it's in or holds, that the tree holds as a
// link, as the commit has it or as an include before made it, is refused,
// before anything is copied and again as each is written, and a file's path
// is cleared first. Each link copied must resolve from its place in the
// tree.
func include(root, tree string, paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	dest, err := os.OpenRoot(tree)
	if err != nil {
		return nil, fmt.Errorf("open the worktree: %w", err)
	}
	defer func() { _ = dest.Close() }()
	c := copier{root: root, dest: dest, sums: map[string]string{}}
	for _, path := range paths {
		if err := c.checkParents(path); err != nil {
			return nil, err
		}
	}
	for _, path := range paths {
		c.path = path
		if err := c.checkParents(path); err != nil {
			return nil, err
		}
		if err := c.parents(path); err != nil {
			return nil, copyFailed(path, err)
		}
		if err := filepath.WalkDir(filepath.Join(root, path), c.entry); err != nil {
			return nil, copyFailed(path, err)
		}
	}
	for _, link := range c.links {
		if _, err := os.Stat(filepath.Join(tree, link.path)); err != nil {
			return nil, danglingLink(link.path, link.target)
		}
	}
	if err := c.modes(); err != nil {
		return nil, fmt.Errorf("copy into the worktree: %w", err)
	}
	return c.sums, nil
}

// copier copies from the checkout at root into the tree dest.
type copier struct {
	root string
	dest *os.Root
	// path is the include being copied.
	path  string
	sums  map[string]string
	links []link
	// folders are the folders copied, given their modes once what they
	// hold is, as a folder that can't be written can't be filled.
	folders []folder
}

// link is a link copied: its path and its target.
type link struct{ path, target string }

// folder is a folder copied: its path and its mode.
type folder struct {
	rel  string
	mode fs.FileMode
}

// checkParents refuses path where the tree holds a folder it's in as a
// link, which a copy would write through, into what the commit tracks or
// out of the tree.
func (c *copier) checkParents(path string) error {
	dir, err := files.LinkedParent(c.dest, path)
	switch {
	case err != nil:
		return fmt.Errorf("copy %s into the worktree: %w", path, err)
	case dir != "":
		return throughLink(path, dir)
	}
	return nil
}

// parents makes each folder path is in that the tree lacks, with the
// checkout's modes.
func (c *copier) parents(path string) error {
	for _, dir := range files.Parents(path) {
		if _, err := c.dest.Lstat(dir); err == nil {
			continue
		}
		info, err := os.Stat(filepath.Join(c.root, dir))
		if err != nil {
			return err
		}
		if err := c.dir(dir, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

// entry copies the entry from, met walking an include, into the tree.
func (c *copier) entry(from string, d fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(c.root, from)
	if err != nil {
		return err
	}
	info, err := d.Info()
	if err != nil {
		return err
	}
	switch {
	case d.IsDir():
		return c.dir(rel, info.Mode().Perm())
	case d.Type()&fs.ModeSymlink != 0:
		return c.link(from, rel)
	}
	return c.file(from, rel, info.Mode().Perm())
}

// dir makes the folder rel, where an include before hasn't, to be given
// mode by modes. One the tree holds as a link is refused, as what's copied
// into it would be written through the link.
func (c *copier) dir(rel string, mode fs.FileMode) error {
	err := c.dest.Mkdir(rel, 0o700)
	if errors.Is(err, fs.ErrExist) {
		err = c.notLink(rel)
	}
	if err != nil {
		return err
	}
	c.folders = append(c.folders, folder{rel: rel, mode: mode})
	return nil
}

// notLink refuses rel where the tree holds it as a link.
func (c *copier) notLink(rel string) error {
	info, err := c.dest.Lstat(rel)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return throughLink(c.path, rel)
	}
	return err
}

// throughLink refuses the include path, as the tree holds dir, path or a
// folder it's in or holds, as a link a copy would write through.
func throughLink(path, dir string) error {
	return failure.Fail(
		"worktree_include lists "+path+", and the worktree holds "+filepath.ToSlash(dir)+" as a link: copying it would write through the link",
		"drop it from worktree_include, or make "+filepath.ToSlash(dir)+" a folder, not a link",
	)
}

// copyFailed is err, met copying path into the tree: press's refusal as it
// is, anything else as what press was doing.
func copyFailed(path string, err error) error {
	if _, refused := errors.AsType[*failure.Error](err); refused {
		return err
	}
	return fmt.Errorf("copy %s into the worktree: %w", path, err)
}

// modes gives each folder copied its mode, whatever the umask, the deepest
// first, so a folder's mode never keeps what's in it from its own.
func (c *copier) modes() error {
	depth := func(rel string) int { return strings.Count(rel, string(filepath.Separator)) }
	slices.SortStableFunc(c.folders, func(a, b folder) int { return cmp.Compare(depth(b.rel), depth(a.rel)) })
	for _, f := range c.folders {
		if err := c.dest.Chmod(f.rel, f.mode); err != nil {
			return err
		}
	}
	return nil
}

func (c *copier) link(from, rel string) error {
	target, err := os.Readlink(from)
	if err != nil {
		return err
	}
	if err := c.clear(rel); err != nil {
		return err
	}
	c.links = append(c.links, link{path: filepath.ToSlash(rel), target: target})
	return c.dest.Symlink(target, rel)
}

func (c *copier) file(from, rel string, mode fs.FileMode) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	if err := c.clear(rel); err != nil {
		return err
	}
	dst, err := c.dest.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	sum := sha256.New()
	_, werr := io.Copy(io.MultiWriter(dst, sum), src)
	if err := errors.Join(werr, dst.Close()); err != nil {
		return err
	}
	c.sums[filepath.ToSlash(rel)] = hex.EncodeToString(sum.Sum(nil))
	return c.dest.Chmod(rel, mode)
}

// clear removes what's at rel in the tree, so a write there can't follow a
// link.
func (c *copier) clear(rel string) error {
	if err := c.dest.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
