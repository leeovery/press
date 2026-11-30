package appstore_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/work"
)

// keptBefore keeps a release named name in home, built from commit where
// it's given, as kept age before now.
func keptBefore(t *testing.T, home, name, commit string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(home, name)
	write(t, filepath.Join(dir, "Ferry.ipa"), "an old build\n")
	if commit != "" {
		write(t, filepath.Join(dir, "commit"), commit+"\n")
	}
	if err := os.Chtimes(dir, now.Add(-age), now.Add(-age)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestKeep_IsPrunedAt30DaysAsAReleaseIs(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, out := newJob(t, m, s, nil)
	home := work.New(j.Machine.Cache, "Ferry").Home
	old := keptBefore(t, home, "1.0.0", fakemac.Commit, 31*24*time.Hour)
	recent := keptBefore(t, home, "1.1.0", fakemac.Commit, 29*24*time.Hour)
	notes := keptBefore(t, home, "notes", fakemac.Commit, 90*24*time.Hour)
	unnamed := keptBefore(t, home, "0.9.0", "", 90*24*time.Hour)
	j.Version = "1.2.3"

	if err := pipeline.Run(t.Context(), j, "prepare"); err != nil {
		t.Fatalf("Run(prepare) error = %v", err)
	}

	if exists(old) || !out.has("Pruned "+old+", kept over 30 days") {
		t.Errorf("a release kept 31 days ago is there: %v, or its pruning unsaid in\n%s", exists(old), strings.Join(out.lines(), "\n"))
	}
	for _, stays := range []string{recent, notes, unnamed} {
		if !exists(stays) {
			t.Errorf("Run(prepare) pruned %s, which isn't a release kept over 30 days", stays)
		}
	}
}

func TestKeep_KeepsTheArchiveTheIPAAndWhatBuiltThem(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, out := newJob(t, m, s, nil)
	j.Version = "1.2.3"

	if err := pipeline.Run(t.Context(), j, "prepare"); err != nil {
		t.Fatalf("Run(prepare) error = %v", err)
	}

	kept := j.Work.Kept("1.2.3")
	entries, err := os.ReadDir(kept)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"Ferry.ipa", "Ferry.xcarchive", "built-by", "commit"}; !slices.Equal(names, want) {
		t.Errorf("Run(prepare) kept %q, want %q", names, want)
	}
	if got := read(t, filepath.Join(kept, "commit")); got != fakemac.Commit+"\n" {
		t.Errorf("the kept commit is %q, want HEAD's, %s", got, fakemac.Commit)
	}
	if got := read(t, filepath.Join(kept, "built-by")); got != "press version dev\n" {
		t.Errorf("built-by is %q, want press version dev", got)
	}
	if !out.has("Kept in "+kept+":") || !out.has("  commit  41") || !out.has("  built-by  18") {
		t.Errorf("Run(prepare) said\n%s\nwant what's kept in %s said, each with its size", strings.Join(out.lines(), "\n"), kept)
	}
	if exists(j.Work.Root) {
		t.Errorf("Run(prepare) left the work folder %s", j.Work.Root)
	}
}

func TestKeep_AHeadBuildIsKeptOnlyWhileHEADIsWhatItBuilt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		change   func(*fakemac.Mac)
		wantWhat string
		wantFix  string
	}{
		{
			name: "HEAD moved",
			change: func(m *fakemac.Mac) {
				m.Repo.Head = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), m.Repo.Commits[fakemac.Commit])
			},
			wantWhat: "HEAD moved from " + fakemac.Commit + ", the commit this release builds, to " + strings.Repeat("b", 40) + ", so the tag would name a commit press didn't build",
			wantFix:  "release again",
		},
		{
			name:     "the checkout changed",
			change:   func(m *fakemac.Mac) { m.Repo.Dirty = true },
			wantWhat: "the checkout changed during the release of aaaaaaa: the tag would hold changes press didn't build",
			wantFix:  "undo, remove or commit them, or have git ignore them, then release again",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferry)
			j, _ := newJob(t, m, s, nil)
			j.Version = "1.2.3"
			if err := pipeline.Alone(t.Context(), j, config.BlockArchive); err != nil {
				t.Fatalf("build 1.2.3 error = %v", err)
			}
			tt.change(m)

			err := pipeline.Alone(t.Context(), j, config.BlockKeep)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if exists(j.Work.Kept("1.2.3")) {
				t.Errorf("keep kept a build of a HEAD that's changed")
			}
		})
	}
}

func TestKeep_AWorkFolderWithNoArchiveIsntKept(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)
	j.Version = "1.2.3"
	if err := pipeline.Alone(t.Context(), j, config.BlockArchive); err != nil {
		t.Fatalf("build 1.2.3 error = %v", err)
	}
	if err := os.RemoveAll(filepath.Join(j.Work.Dist, "Ferry.xcarchive")); err != nil {
		t.Fatal(err)
	}

	err := pipeline.Alone(t.Context(), j, config.BlockKeep)

	refusedWith(t, err, j.Work.Dist+" holds no Ferry.xcarchive to keep", "press archive archives it")
	if exists(j.Work.Kept("1.2.3")) {
		t.Error("keep kept a release with no archive")
	}
}
