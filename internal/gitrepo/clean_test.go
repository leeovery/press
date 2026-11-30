package gitrepo_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner/runnertest"
)

// statusLeavingOut is git status of the checkout leaving each of paths out,
// git listing listed.
func statusLeavingOut(listed string, paths ...string) runnertest.Answer {
	args := []string{"status", "--porcelain", "--"}
	for _, path := range paths {
		args = append(args, ":(top,literal,exclude)"+path)
	}
	return runnertest.Answer{Argv: git(args...), Result: ok(listed)}
}

// checkout is a checkout's top, holding each file of files, by its path
// there, with what it holds.
func checkout(t *testing.T, files map[string]string) string {
	t.Helper()
	top := t.TempDir()
	for path, text := range files {
		full := filepath.Join(top, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return top
}

func TestClean_LeavesTheBookkeepingOut(t *testing.T) {
	t.Parallel()
	notesFile := config.Bookkeeping{Path: "Release Notes.md"}
	fake := runnertest.New(t, statusLeavingOut("", "CHANGELOG.md", "docs/releases", "Release Notes.md"))
	g := gitrepo.New(fake, root)

	g.LeaveOut([]config.Bookkeeping{changelog, notes, notesFile})

	if clean, err := g.Clean(t.Context()); err != nil || !clean {
		t.Errorf("Clean() = %v, %v, want the checkout clean", clean, err)
	}
}

func TestClean_TakesItsOwnCopyOfTheBookkeeping(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, statusLeavingOut("", "CHANGELOG.md"))
	g := gitrepo.New(fake, root)
	bookkeeping := []config.Bookkeeping{changelog}
	g.LeaveOut(bookkeeping)

	bookkeeping[0] = config.Bookkeeping{Path: "main.go"}

	if clean, err := g.Clean(t.Context()); err != nil || !clean {
		t.Errorf("Clean() = %v, %v, want the checkout clean, CHANGELOG.md left out as given", clean, err)
	}
}

func TestClean_ALinePatternFileMayDifferOnItsVersionLineAlone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// files are the checkout's; script, what git answers once its status
		// leaves CHANGELOG.md and VERSION out.
		files  map[string]string
		script []runnertest.Answer
	}{
		{
			name:   "its version line changed",
			files:  map[string]string{"VERSION": "x\nVERSION = 1.2.3\ny\n"},
			script: shows("HEAD", commit, "VERSION", "x\nVERSION = 1.2.2\ny\n"),
		},
		{
			name:   "as HEAD has it",
			files:  map[string]string{"VERSION": "x\nVERSION = 1.2.2\ny\n"},
			script: shows("HEAD", commit, "VERSION", "x\nVERSION = 1.2.2\ny\n"),
		},
		{
			name:   "in neither HEAD nor the checkout",
			script: lacks("HEAD", commit, "VERSION"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, slices.Concat([]runnertest.Answer{statusLeavingOut("", "CHANGELOG.md", "VERSION")}, tt.script)...)
			g := gitrepo.New(fake, checkout(t, tt.files))
			g.LeaveOut([]config.Bookkeeping{changelog, versionFile})

			if clean, err := g.Clean(t.Context()); err != nil || !clean {
				t.Errorf("Clean() with VERSION %s = %v, %v, want the checkout clean", tt.name, clean, err)
			}
		})
	}
}

func TestClean_ALinePatternFileDifferingElsewhereIsAChange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// files are the checkout's; script, what git answers once its status
		// leaves VERSION out.
		files  map[string]string
		script []runnertest.Answer
	}{
		{
			name:   "another line changed",
			files:  map[string]string{"VERSION": "z\nVERSION = 1.2.3\ny\n"},
			script: shows("HEAD", commit, "VERSION", "x\nVERSION = 1.2.2\ny\n"),
		},
		{
			name:   "added in the checkout",
			files:  map[string]string{"VERSION": "VERSION = 1.2.3\n"},
			script: lacks("HEAD", commit, "VERSION"),
		},
		{
			name:   "removed from the checkout",
			script: shows("HEAD", commit, "VERSION", "VERSION = 1.2.2\n"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, slices.Concat([]runnertest.Answer{statusLeavingOut("", "VERSION")}, tt.script)...)
			g := gitrepo.New(fake, checkout(t, tt.files))
			g.LeaveOut([]config.Bookkeeping{versionFile})

			if clean, err := g.Clean(t.Context()); err != nil || clean {
				t.Errorf("Clean() with VERSION %s = %v, %v, want a change", tt.name, clean, err)
			}
		})
	}
}

func TestClean_AChangeGitListsReadsNoLinePatternFile(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, statusLeavingOut(" M main.go\n", "VERSION"))
	g := gitrepo.New(fake, checkout(t, map[string]string{"VERSION": "VERSION = 1.2.3\n"}))
	g.LeaveOut([]config.Bookkeeping{versionFile})

	if clean, err := g.Clean(t.Context()); err != nil || clean {
		t.Errorf("Clean() with main.go changed = %v, %v, want a change, VERSION never read", clean, err)
	}
}

func TestEnsureUnmoved_ABookkeepingChangeIsNone(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, slices.Concat(
		[]runnertest.Answer{
			{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")},
			statusLeavingOut("", "CHANGELOG.md", "VERSION"),
		},
		shows("HEAD", commit, "VERSION", "VERSION = 1.2.2\n"),
	)...)
	g := gitrepo.New(fake, checkout(t, map[string]string{"CHANGELOG.md": "## 1.2.3\n", "VERSION": "VERSION = 1.2.3\n"}))
	g.LeaveOut([]config.Bookkeeping{changelog, versionFile})

	if err := g.EnsureUnmoved(t.Context(), commit); err != nil {
		t.Errorf("EnsureUnmoved(%s) with the bookkeeping changed = %v, want nil", commit, err)
	}
}
