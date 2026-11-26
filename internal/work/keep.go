package work

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// The suffixes of the folders beside a kept release: one a keep set aside,
// and one holding the tap's dispatch for a release published elsewhere.
const (
	asideSuffix  = ".replaced"
	servedSuffix = ".served"
)

// Served is where the tap's dispatch for the release of version is kept
// where nothing of it is kept here, as of a release another Mac published:
// beside the kept releases, never in a folder named as one, and pruned as
// they are.
func (f Folder) Served(version string) string {
	return filepath.Join(f.Home, version+servedSuffix)
}

// Keep makes what's built in dist the release kept for version, in place of
// any kept before, and gives the kept folder. The one before is moved aside
// first, and removed only once dist is in its place, so a crash between
// leaves one of them, never neither: prune settles what's left aside. One
// that won't go is said through say.
func (f Folder) Keep(version string, say func(string)) (string, error) {
	kept := f.Kept(version)
	aside := kept + asideSuffix
	switch _, err := os.Lstat(kept); {
	case err == nil:
		if err := os.RemoveAll(aside); err != nil {
			return "", fmt.Errorf("keep the release: %w", err)
		}
		if err := os.Rename(kept, aside); err != nil {
			return "", fmt.Errorf("keep the release: %w", err)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("keep the release: %w", err)
	}
	if err := os.Rename(f.Dist, kept); err != nil {
		return "", fmt.Errorf("keep the release: %w", errors.Join(err, putBack(aside, kept)))
	}
	if err := os.RemoveAll(aside); err != nil {
		say(fmt.Sprintf("Couldn't remove %s, the release kept before, which the prune after each keep tries again: %v", aside, err))
	}
	return kept, nil
}

// putBack moves the release set aside back to kept, where there's one.
func putBack(aside, kept string) error {
	err := os.Rename(aside, kept)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
