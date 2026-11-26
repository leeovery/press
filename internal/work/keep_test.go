package work_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/press/internal/work"
)

func TestKeep_ReplacesTheReleaseKeptBefore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// set lays out home before the keep: a release kept, or one set
		// aside by a keep a crash cut short.
		set func(t *testing.T, f work.Folder)
	}{
		{name: "none kept", set: func(*testing.T, work.Folder) {}},
		{name: "one kept", set: func(t *testing.T, f work.Folder) { write(t, filepath.Join(f.Kept("1.2.3"), "commit"), "before\n") }},
		{name: "one kept, and one left aside", set: func(t *testing.T, f work.Folder) {
			write(t, filepath.Join(f.Kept("1.2.3"), "commit"), "before\n")
			write(t, filepath.Join(f.Kept("1.2.3")+".replaced", "commit"), "long before\n")
		}},
		{name: "none kept, and one left aside", set: func(t *testing.T, f work.Folder) {
			write(t, filepath.Join(f.Kept("1.2.3")+".replaced", "commit"), "before\n")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := work.New(t.TempDir(), "kit")
			tt.set(t, f)
			write(t, filepath.Join(f.Dist, "commit"), "built\n")

			var said []string
			kept, err := f.Keep("1.2.3", func(line string) { said = append(said, line) })

			if err != nil || len(said) != 0 || kept != f.Kept("1.2.3") || read(t, filepath.Join(kept, "commit")) != "built\n" {
				t.Fatalf("Keep(1.2.3) = %s, %v, want what's built kept in %s", kept, err, f.Kept("1.2.3"))
			}
			if got := names(t, f.Home); !slices.Equal(got, []string{"1.2.3", "work"}) {
				t.Errorf("Keep(1.2.3) left %q in %s, want the release kept and the work folder alone", got, f.Home)
			}
		})
	}
}

func TestKeep_AKeepThatFailsLeavesTheReleaseKeptBefore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		aside bool
	}{
		{name: "kept"},
		{name: "left aside by a keep a crash cut short", aside: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := work.New(t.TempDir(), "kit")
			before := f.Kept("1.2.3")
			if tt.aside {
				before += ".replaced"
			}
			write(t, filepath.Join(before, "commit"), "before\n")

			_, err := f.Keep("1.2.3", func(string) {})

			if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("Keep(1.2.3) with nothing built = %v, want it to fail", err)
			}
			if got := read(t, filepath.Join(f.Kept("1.2.3"), "commit")); got != "before\n" {
				t.Errorf("a keep that failed left %q kept, want the release before", got)
			}
			if _, err := os.Stat(f.Kept("1.2.3") + ".replaced"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("a keep that failed left a release aside: %v", err)
			}
		})
	}
}

func TestKeep_SaysAReleaseBeforeThatWontGo(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	locked := filepath.Join(f.Kept("1.2.3"), "locked")
	write(t, filepath.Join(locked, "kit.tar.gz"), "before\n")
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(f.Kept("1.2.3")+".replaced", "locked"), 0o700) })
	write(t, filepath.Join(f.Dist, "commit"), "built\n")
	var said []string

	kept, err := f.Keep("1.2.3", func(line string) { said = append(said, line) })

	if err != nil || read(t, filepath.Join(kept, "commit")) != "built\n" {
		t.Fatalf("Keep(1.2.3) = %s, %v, want what's built kept", kept, err)
	}
	aside := f.Kept("1.2.3") + ".replaced"
	want := "Couldn't remove " + aside + ", the release kept before, which the prune after each keep tries again: unlinkat " + filepath.Join(aside, "locked", "kit.tar.gz") + ": permission denied"
	if !slices.Equal(said, []string{want}) {
		t.Errorf("Keep(1.2.3) said %q, want %q", said, want)
	}
}

func TestPruneKept_SettlesWhatAKeepCutShortLeftAside(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	write(t, filepath.Join(f.Kept("1.2.3"), "commit"), commit+"\n")
	write(t, filepath.Join(f.Kept("1.2.3")+".replaced", "commit"), commit+"\n")
	write(t, filepath.Join(f.Kept("1.2.2")+".replaced", "commit"), commit+"\n")
	write(t, filepath.Join(f.Home, "notes.replaced", "commit"), commit+"\n")
	var said []string

	if err := work.PruneKept(f.Home, "1.2.3", now, func(line string) { said = append(said, line) }); err != nil {
		t.Fatalf("PruneKept() error = %v", err)
	}

	if got, want := names(t, f.Home), []string{"1.2.2", "1.2.3", "notes.replaced"}; !slices.Equal(got, want) {
		t.Errorf("after PruneKept(), home holds %q, want %q", got, want)
	}
	want := []string{
		"Put " + f.Kept("1.2.2") + " back, left aside by a keep cut short as nothing else of 1.2.2 is kept",
		"Removed " + f.Kept("1.2.3") + ".replaced, the release kept before " + f.Kept("1.2.3") + ", left aside by a keep cut short",
	}
	if !slices.Equal(said, want) {
		t.Errorf("PruneKept() said %q, want %q", said, want)
	}
}

func TestPruneKept_PrunesTheTapsDispatchesForReleasesPublishedElsewhereAsReleases(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	for v, at := range map[string]time.Time{"1.2.2": now.Add(-31 * 24 * time.Hour), "1.2.3": now.Add(-29 * 24 * time.Hour)} {
		write(t, filepath.Join(f.Served(v), "tap.json"), "{}\n")
		if err := os.Chtimes(f.Served(v), at, at); err != nil {
			t.Fatal(err)
		}
	}
	var said []string

	if err := work.PruneKept(f.Home, "", now, func(line string) { said = append(said, line) }); err != nil {
		t.Fatalf("PruneKept() error = %v", err)
	}

	if got, want := names(t, f.Home), []string{"1.2.3.served"}; !slices.Equal(got, want) {
		t.Errorf("after PruneKept(), home holds %q, want %q", got, want)
	}
	if want := []string{"Pruned " + f.Served("1.2.2") + ", kept over 30 days"}; !slices.Equal(said, want) {
		t.Errorf("PruneKept() said %q, want %q", said, want)
	}
}

func TestKeep_LeavesTheTapsDispatchForAReleasePublishedElsewhere(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	write(t, filepath.Join(f.Served("1.2.3"), "tap.json"), "{}\n")
	write(t, filepath.Join(f.Dist, "commit"), "built\n")

	if _, err := f.Keep("1.2.3", func(string) {}); err != nil {
		t.Fatalf("Keep(1.2.3) error = %v", err)
	}

	if got, want := names(t, f.Home), []string{"1.2.3", "1.2.3.served", "work"}; !slices.Equal(got, want) {
		t.Errorf("after Keep(1.2.3), home holds %q, want %q", got, want)
	}
}
