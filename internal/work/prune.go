package work

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/version"
)

// keepFor is how long a kept release is kept, as its logs are.
const keepFor = 30 * 24 * time.Hour

// PruneKept settles what a keep cut short left aside, then removes the
// releases kept in home more than 30 days before now, but keep's, and the
// tap's dispatches kept for releases published elsewhere, saying each
// through say. A release left aside is put back where nothing else of its
// version is kept, and removed where something is. Only a folder named as a
// release that names its commit is a kept release: nothing else in home
// goes.
func PruneKept(home, keep string, now time.Time, say func(string)) error {
	errs := settleAside(home, say)
	entries, err := os.ReadDir(home)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("prune kept releases: %w", err)
	}
	for _, e := range entries {
		old := filepath.Join(home, e.Name())
		if e.Name() == keep || !e.IsDir() || !prunable(old) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if now.Sub(info.ModTime()) <= keepFor {
			continue
		}
		if err := os.RemoveAll(old); err != nil {
			errs = append(errs, err)
			continue
		}
		say(fmt.Sprintf("Pruned %s, kept over 30 days", old))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("prune kept releases: %w", err)
	}
	return nil
}

// prunable reports whether the folder at path is one prune removes once
// it's old: a kept release, or a dispatch kept for a release published
// elsewhere.
func prunable(path string) bool {
	name := filepath.Base(path)
	if v, served := strings.CutSuffix(name, servedSuffix); served {
		return version.IsRelease(v)
	}
	return version.IsRelease(name) && namesACommit(path)
}

// settleAside puts back each release a keep cut short left aside in home,
// where nothing else of its version is kept, and removes it where
// something is.
func settleAside(home string, say func(string)) []error {
	entries, err := os.ReadDir(home)
	if err != nil {
		return nil
	}
	var errs []error
	for _, e := range entries {
		v, aside := strings.CutSuffix(e.Name(), asideSuffix)
		if !aside || !e.IsDir() || !version.IsRelease(v) {
			continue
		}
		path, kept := filepath.Join(home, e.Name()), filepath.Join(home, v)
		switch _, err := os.Lstat(kept); {
		case err == nil:
			if err := os.RemoveAll(path); err != nil {
				errs = append(errs, err)
				continue
			}
			say(fmt.Sprintf("Removed %s, the release kept before %s, left aside by a keep cut short", path, kept))
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Rename(path, kept); err != nil {
				errs = append(errs, err)
				continue
			}
			say(fmt.Sprintf("Put %s back, left aside by a keep cut short as nothing else of %s is kept", kept, v))
		default:
			errs = append(errs, err)
		}
	}
	return errs
}

// namesACommit reports whether the folder kept holds the commit it was built
// from.
func namesACommit(kept string) bool {
	data, err := os.ReadFile(filepath.Join(kept, "commit"))
	return err == nil && gitrepo.IsCommit(strings.TrimSuffix(string(data), "\n"))
}
