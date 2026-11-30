package work

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// asideSuffix is the suffix of a kept release a keep set aside.
const asideSuffix = ".replaced"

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
