package appstore

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/work"
)

// Keep keeps the archive and the .ipa with their commit, and the press that
// built them, in the release's folder, <cache>/<name>/<version>; prunes the
// releases kept over 30 days; and clears the work folder. A build of HEAD
// is kept only while HEAD is still what it built, and a work folder with no
// archive isn't kept.
func Keep(ctx context.Context, j *job.Job) error {
	w := j.Work
	state, err := w.Load()
	if err != nil {
		return err
	}
	if state.Head {
		if err := j.Repo.EnsureUnmoved(ctx, state.Commit); err != nil {
			return err
		}
	}
	if archive := archivePath(w.Dist, j.Project); !files.IsRegular(filepath.Join(archive, "Info.plist")) {
		return failure.Fail(w.Dist+" holds no "+filepath.Base(archive)+" to keep", "press build archives it")
	}
	records := []struct{ name, text string }{
		{"commit", state.Commit},
		{"built-by", "press version " + buildinfo.Version},
	}
	for _, r := range records {
		if err := os.WriteFile(filepath.Join(w.Dist, r.name), []byte(r.text+"\n"), 0o644); err != nil {
			return fmt.Errorf("keep the release: %w", err)
		}
	}
	kept := w.Kept(state.Version)
	if err := os.RemoveAll(kept); err != nil {
		return fmt.Errorf("keep the release: %w", err)
	}
	if err := os.Rename(w.Dist, kept); err != nil {
		return fmt.Errorf("keep the release: %w", err)
	}
	if err := sayKept(j, kept); err != nil {
		return err
	}
	if err := work.PruneKept(w.Home, state.Version, j.Now(), j.Log.Say); err != nil {
		j.Log.Sayf("Couldn't prune the kept releases: %v", err)
	}
	if err := w.Clear(context.WithoutCancel(ctx), j.Repo); err != nil {
		j.Log.Sayf("Couldn't clear the work folder, %s, which the next build clears: %v", w.Root, err)
	}
	return nil
}

// sayKept says what's kept in kept, each with its size in bytes, a folder's
// the sum of its files'.
func sayKept(j *job.Job, kept string) error {
	entries, err := os.ReadDir(kept)
	if err != nil {
		return fmt.Errorf("read what's kept: %w", err)
	}
	j.Log.Sayf("Kept in %s:", kept)
	for _, e := range entries {
		size, err := sizeOf(filepath.Join(kept, e.Name()))
		if err != nil {
			return fmt.Errorf("read what's kept: %w", err)
		}
		j.Log.Sayf("  %s  %s", e.Name(), strconv.FormatInt(size, 10))
	}
	return nil
}

// sizeOf is a file's bytes, or every file's in a folder, as an .xcarchive's,
// links aside.
func sizeOf(path string) (int64, error) {
	var size int64
	err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		return nil
	})
	return size, err
}
