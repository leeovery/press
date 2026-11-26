// Package work is a project's work folder, under the cache: where its verbs
// build, the lock that holds it for one run at a time, the state each verb
// hands the next, and the releases it keeps once they're built, pruned at
// 30 days. Its layout is the Python press's, so either press finds what the
// other kept.
package work

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/gitrepo"
)

// Folder is a project's folders under the cache.
type Folder struct {
	// Home is <cache>/<name>: the lock, the work folder, the Swift package
	// cache and each kept release.
	Home string
	// Root is the work folder: what a run builds, and its state.
	Root string
	// Tree is the worktree a run builds in.
	Tree string
	// Out holds what's built: Apps, and <os>_<arch>/<name> for a binary.
	Out, Apps string
	// Embedded holds apps that ship inside the binaries.
	Embedded string
	// Dist holds what's kept: the archives, their sums, and the records.
	Dist string
	// Temp is a build command's {temp}, emptied after each.
	Temp string
	// Submit, Stage and Unpacked hold copies of what's built: what's sent to
	// Apple, an archive's contents before it's made, and after it's opened.
	Submit, Stage, Unpacked string
	// Derived is Xcode's derived data; Packages its Swift package cache,
	// which outlives each run.
	Derived, Packages string
	// StateFile is the state each verb hands the next; Lock holds the folder.
	StateFile, Lock string
}

// New is the folders of the project name under cache.
func New(cache, name string) Folder {
	home := filepath.Join(cache, name)
	root := filepath.Join(home, "work")
	out := filepath.Join(root, "out")
	return Folder{
		Home:      home,
		Root:      root,
		Tree:      filepath.Join(root, "tree"),
		Out:       out,
		Apps:      filepath.Join(out, "apps"),
		Embedded:  filepath.Join(root, "embedded"),
		Dist:      filepath.Join(root, "dist"),
		Temp:      filepath.Join(root, "temp"),
		Submit:    filepath.Join(root, "submit"),
		Stage:     filepath.Join(root, "stage"),
		Unpacked:  filepath.Join(root, "unpacked"),
		Derived:   filepath.Join(root, "derived"),
		Packages:  filepath.Join(home, "packages"),
		StateFile: filepath.Join(root, "state.json"),
		Lock:      filepath.Join(home, "lock"),
	}
}

// Binary is where the binary name is built for t.
func (f Folder) Binary(t config.Target, name string) string {
	return filepath.Join(f.Out, t.Dir(), name)
}

// Kept is where the release of version is kept.
func (f Folder) Kept(version string) string { return filepath.Join(f.Home, version) }

// Clear removes the worktree a run left, through git where there's a
// repository, and the rest of the work folder.
func (f Folder) Clear(ctx context.Context, repo *gitrepo.Repo) error {
	if err := removeTree(ctx, repo, f.Tree); err != nil {
		return err
	}
	return os.RemoveAll(f.Root)
}

// writable gives each folder in tree, where there's one, its owner's
// write, so what a folder include that can't be written holds can go with
// it.
func writable(tree string) error {
	return filepath.WalkDir(tree, addWrite)
}

// addWrite is writable's step for the entry d at path, walked to with err:
// a folder gets its owner's write; what's gone as it's walked, the tree or
// what's in it, is passed over, and the walk carries on.
func addWrite(path string, d fs.DirEntry, err error) error {
	if err == nil && d.IsDir() {
		err = ownerWrite(path, d)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// ownerWrite gives the folder d at path its owner's write.
func ownerWrite(path string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return err
	}
	return os.Chmod(path, info.Mode().Perm()|0o700)
}

// DropBuilt removes what a failed run built that macOS could launch: each
// app, a signed copy it could open by its bundle identifier, every copy of
// them, and the worktree they were built in. The state, the binaries and any
// archive stay: no step after a failed build reads them without its worktree.
func (f Folder) DropBuilt(ctx context.Context, repo *gitrepo.Repo) error {
	var errs []error
	for _, dir := range []string{f.Apps, f.Embedded, f.Submit, f.Stage, f.Unpacked} {
		errs = append(errs, os.RemoveAll(dir))
	}
	errs = append(errs, removeTree(ctx, repo, f.Tree))
	return errors.Join(errs...)
}

// removeTree removes the worktree at tree, through git where there's a
// repository, so git forgets it too.
func removeTree(ctx context.Context, repo *gitrepo.Repo, tree string) error {
	if err := writable(tree); err != nil {
		return fmt.Errorf("remove the worktree %s: %w", tree, err)
	}
	if repo != nil {
		if err := repo.WorktreeRemove(ctx, tree); err != nil {
			return err
		}
	}
	return os.RemoveAll(tree)
}
