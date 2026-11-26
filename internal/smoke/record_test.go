//go:build !smoke

package smoke_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/press/internal/smoke"
)

func TestRecord_AddsALineForEachRepositoryBesideItsFolder(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "press", "smoke-worktrees")

	for _, repo := range []string{"/Users/someone/Code/kit", "/Users/someone/Code/ferry"} {
		if err := smoke.Record(record, repo, "/tmp/press-smoke.abc"); err != nil {
			t.Fatalf("Record(%s) error = %v", repo, err)
		}
	}

	got, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if want := "/Users/someone/Code/kit\t/tmp/press-smoke.abc\n/Users/someone/Code/ferry\t/tmp/press-smoke.abc\n"; string(got) != want {
		t.Errorf("the record reads %q, want %q", got, want)
	}
}

func TestRecord_RefusesAPathThatWouldSplitItsLine(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "smoke-worktrees")

	err := smoke.Record(record, "/Users/someone/a\tb", "/tmp/press-smoke.abc")

	if want := "record /Users/someone/a\tb beside /tmp/press-smoke.abc: a tab or a line break would split its line"; err == nil || err.Error() != want {
		t.Errorf("Record() error = %v, want %q", err, want)
	}
}
