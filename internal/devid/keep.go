package devid

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/work"
)

// Keep keeps the release with its commit, pruning old ones: the records
// written into dist, which becomes <cache>/<name>/<version>, then the
// releases kept over 30 days pruned and the work folder cleared.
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
	records, err := keptRecords(j, state)
	if err != nil {
		return err
	}
	for _, r := range records {
		if err := os.WriteFile(filepath.Join(w.Dist, r.name), []byte(r.text), 0o644); err != nil {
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

// record is a file keep writes beside the archives: its name and text.
type record struct{ name, text string }

// keptRecords are what keep writes beside what's built: the commit, the
// submission Apple accepted where anything's notarised, the sum of each
// file the worktree was given where it was given any, and the press that
// built it. A build that needs notarising and isn't, since it was last
// signed, is refused.
func keptRecords(j *job.Job, state work.State) ([]record, error) {
	records := []record{{"commit", state.Commit + "\n"}}
	if j.Project.NeedsNotarising() {
		if state.Notarised == "" {
			return nil, failure.Fail("Apple hasn't notarised what's built in "+j.Work.Root+" since it was last signed", "press notarise sends it")
		}
		records = append(records, record{"notarised", state.Notarised + "\n"})
	}
	if len(state.Included) > 0 {
		var lines strings.Builder
		for _, path := range slices.Sorted(maps.Keys(state.Included)) {
			lines.WriteString(state.Included[path] + "  " + path + "\n")
		}
		records = append(records, record{"included", lines.String()})
	}
	return append(records, record{"built-by", "press version " + buildinfo.Version + "\n"}), nil
}

// sayKept says where the release is kept, and each file there with its
// size.
func sayKept(j *job.Job, kept string) error {
	entries, err := os.ReadDir(kept)
	if err != nil {
		return fmt.Errorf("keep the release: %w", err)
	}
	j.Log.Sayf("Kept in %s:", kept)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return fmt.Errorf("keep the release: %w", err)
		}
		j.Log.Sayf("  %s  %d", e.Name(), info.Size())
	}
	return nil
}
