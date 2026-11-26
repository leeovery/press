package work

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/leeovery/press/internal/version"
)

// keepFor is how long a kept release is kept, as its logs are.
const keepFor = 30 * 24 * time.Hour

// commitRecord is a kept release's commit file: a SHA-1 or SHA-256 commit.
var commitRecord = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?\n?$`)

// PruneKept removes the releases kept in home more than 30 days before now,
// but keep's, saying each through say. Only a folder named as a release that
// names its commit is a kept release: nothing else in home goes.
func PruneKept(home, keep string, now time.Time, say func(string)) error {
	entries, err := os.ReadDir(home)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("prune kept releases: %w", err)
	}
	var errs []error
	for _, e := range entries {
		old := filepath.Join(home, e.Name())
		if e.Name() == keep || !e.IsDir() || !version.IsRelease(e.Name()) || !namesACommit(old) {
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

// namesACommit reports whether the folder kept holds the commit it was built
// from.
func namesACommit(kept string) bool {
	data, err := os.ReadFile(filepath.Join(kept, "commit"))
	return err == nil && commitRecord.Match(data)
}
