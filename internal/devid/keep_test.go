package devid_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/work"
)

// builtToKeep lays out what j's build, sign and notarise would have, of
// state, with an archive in dist, and saves state.
func builtToKeep(t *testing.T, j *job.Job, state work.State) {
	t.Helper()
	built(t, j)
	writeFile(t, filepath.Join(j.Work.Dist, "kit_1.2.3_darwin_arm64.tar.gz"), "arm64\n", 0o644)
	if err := os.MkdirAll(j.Work.Tree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := j.Work.Save(state); err != nil {
		t.Fatal(err)
	}
}

// keptAt keeps a release named name in home, holding commit where it's not
// "", last changed age before distNow.
func keptAt(t *testing.T, home, name, commit string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(home, name)
	writeFile(t, filepath.Join(dir, "kit.tar.gz"), "old\n", 0o644)
	if commit != "" {
		writeFile(t, filepath.Join(dir, "commit"), commit+"\n", 0o644)
	}
	at := distNow.Add(-age)
	if err := os.Chtimes(dir, at, at); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestKeep_KeepsOthersPruningOnlyOldReleases(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := distJob(t, m, distKit)
	builtToKeep(t, j, work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "v1.2.3", Notarised: "sub-1"})
	const month = 31 * 24 * time.Hour
	home := j.Work.Home
	old := keptAt(t, home, "1.0.0", fakemac.Commit, month)
	recent := keptAt(t, home, "1.1.0", fakemac.Commit, 24*time.Hour)
	notARelease := keptAt(t, home, "notes", fakemac.Commit, month)
	noCommit := keptAt(t, home, "0.9.0", "", month)
	again := keptAt(t, home, "1.2.3", fakemac.Commit, month)

	if err := devid.Keep(t.Context(), j); err != nil {
		t.Fatalf("Keep() error = %v", err)
	}

	if exists(old) {
		t.Errorf("Keep() left %s, kept over 30 days", old)
	}
	for _, dir := range []string{recent, notARelease, noCommit} {
		if !exists(dir) {
			t.Errorf("Keep() pruned %s, which isn't a release kept over 30 days", dir)
		}
	}
	if got := readFile(t, filepath.Join(again, "kit_1.2.3_darwin_arm64.tar.gz")); got != "arm64\n" || exists(filepath.Join(again, "kit.tar.gz")) {
		t.Errorf("Keep() kept %s holding the release kept before, want only this build", again)
	}
	if exists(j.Work.Root) {
		t.Errorf("Keep() left the work folder, %s", j.Work.Root)
	}
	if !slices.Contains(lines(said), "Pruned "+old+", kept over 30 days") {
		t.Errorf("Keep() said %q, want the release pruned said", lines(said))
	}
}

func TestKeep_SaysWhereItsKeptAndWhatsThere(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := distJob(t, m, distKit)
	builtToKeep(t, j, work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "v1.2.3", Notarised: "sub-1"})

	if err := devid.Keep(t.Context(), j); err != nil {
		t.Fatalf("Keep() error = %v", err)
	}

	want := []string{
		"Kept in " + j.Work.Kept("1.2.3") + ":",
		"  built-by  18",
		"  commit  41",
		"  kit_1.2.3_darwin_arm64.tar.gz  6",
		"  notarised  6",
	}
	if got := lines(said); !slices.Equal(got, want) {
		t.Errorf("Keep() said\n%q\nwant\n%q", got, want)
	}
}

func TestKeep_NeedsTheBuildNotarised(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := distJob(t, m, distKit)
	builtToKeep(t, j, work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "v1.2.3"})

	err := devid.Keep(t.Context(), j)

	refused(t, err, "Apple hasn't notarised what's built in "+j.Work.Root+" since it was last signed", "press notarise sends it")
	if exists(j.Work.Kept("1.2.3")) || !exists(j.Work.Dist) {
		t.Errorf("Keep() of a build Apple hasn't notarised kept it")
	}
}

func TestKeep_RefusesACheckoutChangedSinceTheBuild(t *testing.T) {
	t.Parallel()
	moved := strings.Repeat("b", 40)
	tests := []struct {
		name     string
		change   func(r *fakemac.Repo)
		wantWhat string
		wantFix  string
	}{
		{
			name:     "a change to what git tracks",
			change:   func(r *fakemac.Repo) { r.Dirty = true },
			wantWhat: "the checkout changed during the release of aaaaaaa: the tag would hold changes press didn't build",
			wantFix:  "undo, remove or commit them, or have git ignore them, then release again",
		},
		{
			name:     "HEAD moved",
			change:   func(r *fakemac.Repo) { r.Head = r.Child(fakemac.Commit, moved, nil) },
			wantWhat: "HEAD moved from " + fakemac.Commit + ", the commit this release builds, to " + moved + ", so the tag would name a commit press didn't build",
			wantFix:  "release again",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := distJob(t, m, distKit)
			builtToKeep(t, j, work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true, Notarised: "sub-1"})
			tt.change(m.Repo)

			err := devid.Keep(t.Context(), j)

			refused(t, err, tt.wantWhat, tt.wantFix)
			if exists(j.Work.Kept("1.2.3")) {
				t.Errorf("Keep() kept a build of a checkout that changed since")
			}
		})
	}
}

func TestKeep_ARefBuildLeavesTheCheckoutUnasked(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := distJob(t, m, distKit)
	builtToKeep(t, j, work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "v1.2.3", Notarised: "sub-1"})
	m.Repo.Dirty = true

	if err := devid.Keep(t.Context(), j); err != nil {
		t.Errorf("Keep() of a ref's build, the checkout changed = %v, want it kept", err)
	}
}

func TestKeep_RecordsTheIncludedFilesAndWhoBuiltIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := distJob(t, m, distKit)
	builtToKeep(t, j, work.State{
		Version: "1.2.3", Commit: fakemac.Commit, Ref: "v1.2.3", Notarised: "sub-1",
		Included: map[string]string{"Config/Local.xcconfig": arm64Sum, "Config/Assets/key.txt": amd64Sum},
	})

	if err := devid.Keep(t.Context(), j); err != nil {
		t.Fatalf("Keep() error = %v", err)
	}

	kept := j.Work.Kept("1.2.3")
	for name, want := range map[string]string{
		"commit":    fakemac.Commit + "\n",
		"notarised": "sub-1\n",
		"included":  amd64Sum + "  Config/Assets/key.txt\n" + arm64Sum + "  Config/Local.xcconfig\n",
		"built-by":  "press version dev\n",
	} {
		if got := readFile(t, filepath.Join(kept, name)); got != want {
			t.Errorf("Keep() recorded %s as %q, want %q", name, got, want)
		}
	}
}

func TestKeep_NoIncludedRecordWithoutIncludedFiles(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := distJob(t, m, distKit)
	builtToKeep(t, j, work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "v1.2.3", Notarised: "sub-1"})

	if err := devid.Keep(t.Context(), j); err != nil {
		t.Fatalf("Keep() error = %v", err)
	}

	if path := filepath.Join(j.Work.Kept("1.2.3"), "included"); exists(path) {
		t.Errorf("Keep() of a build given no files wrote %s", path)
	}
}
