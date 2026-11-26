package logs_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/press/internal/logs"
)

func TestPrune_RemovesOnlyThisProjectsOldLogs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := started
	old, recent := now.Add(-31*24*time.Hour), now.Add(-29*24*time.Hour)
	keep := logs.ReleasePath(dir, "kit", "1.2.9")
	for name, at := range map[string]time.Time{
		"kit-1.2.3.log":                  old,
		"kit-1.2.4-rc.1.log":             old,
		"kit-2026.log":                   old,
		"kit-sign-20261020-101500.log":   old,
		"kit.log":                        old,
		"kit-1.2.5.log":                  recent,
		"kit-1.2.9.log":                  old,
		"kitten-1.0.0.log":               old,
		"kit-notes.log":                  old,
		"kit-1.2.3.log.gz":               old,
		"switchboard-0.0.6.log":          old,
		"kit-sign-2026102-101500.log":    old,
		"Ferry-sign-20261020-101500.log": old,
	} {
		touch(t, filepath.Join(dir, name), at)
	}
	if err := os.Mkdir(filepath.Join(dir, "kit-1.0.0.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "kit-1.0.0.log"), old, old); err != nil {
		t.Fatal(err)
	}

	if err := logs.Prune(dir, "kit", keep, now); err != nil {
		t.Fatalf("Prune(kit) error = %v", err)
	}

	want := []string{
		"Ferry-sign-20261020-101500.log",
		"kit-1.0.0.log",
		"kit-1.2.3.log.gz",
		"kit-1.2.5.log",
		"kit-1.2.9.log",
		"kit-notes.log",
		"kit-sign-2026102-101500.log",
		"kitten-1.0.0.log",
		"switchboard-0.0.6.log",
	}
	if got := names(t, dir); !slices.Equal(got, want) {
		t.Errorf("after Prune(kit), the folder holds %q, want %q", got, want)
	}
}

func TestPrune_NoFolderHoldsNothingToPrune(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "none")

	if err := logs.Prune(dir, "kit", logs.ReleasePath(dir, "kit", "1.2.3"), started); err != nil {
		t.Errorf("Prune(a folder that isn't there) error = %v, want none", err)
	}
}

func TestPaths_NameTheProjectAndTheReleaseOrTheVerbAndWhenItBegan(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "a release's", got: logs.ReleasePath("/logs", "kit", "1.2.3"), want: "/logs/kit-1.2.3.log"},
		{name: "another run's", got: logs.RunPath("/logs", "sitrep", "sign", started), want: "/logs/sitrep-sign-20261126-140312.log"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.got != tt.want {
				t.Errorf("the log of %s = %q, want %q", tt.name, tt.got, tt.want)
			}
		})
	}
}

// touch writes an empty file at path, last modified at.
func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	return got
}
