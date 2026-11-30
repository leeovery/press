package gitrepo_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner/runnertest"
)

// statusLeavingOut is git status of the checkout leaving each of paths out,
// git listing listed.
func statusLeavingOut(listed string, paths ...string) runnertest.Answer {
	args := []string{"status", "--porcelain", "--untracked-files=normal", "--"}
	for _, path := range paths {
		args = append(args, ":(top,literal,exclude)"+path)
	}
	return runnertest.Answer{Argv: git(args...), Result: ok(listed)}
}

// cleanOf is what Clean says of g's checkout: whether it's clean, and why
// not.
func cleanOf(ctx context.Context, g *gitrepo.Repo) (any, error) {
	clean, why, err := g.Clean(ctx)
	return [2]any{clean, why}, err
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

	if got, err := cleanOf(t.Context(), g); err != nil || got != [2]any{true, ""} {
		t.Errorf("Clean() = %v, %v, want the checkout clean", got, err)
	}
}

func TestClean_TakesItsOwnCopyOfTheBookkeeping(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, statusLeavingOut("", "CHANGELOG.md"))
	g := gitrepo.New(fake, root)
	bookkeeping := []config.Bookkeeping{changelog}
	g.LeaveOut(bookkeeping)

	bookkeeping[0] = config.Bookkeeping{Path: "main.go"}

	if got, err := cleanOf(t.Context(), g); err != nil || got != [2]any{true, ""} {
		t.Errorf("Clean() = %v, %v, want the checkout clean, CHANGELOG.md left out as given", got, err)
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
		{
			// git can't commit it into the tag, nor does the worktree build see it.
			name:  "new in the checkout, and ignored",
			files: map[string]string{"VERSION": "VERSION = 1.2.3\n"},
			script: append(lacks("HEAD", commit, "VERSION"),
				runnertest.Answer{Argv: git("check-ignore", "-q", "--", "VERSION"), Result: ok("")}),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, slices.Concat([]runnertest.Answer{statusLeavingOut("", "CHANGELOG.md", "VERSION")}, tt.script)...)
			g := gitrepo.New(fake, checkout(t, tt.files))
			g.LeaveOut([]config.Bookkeeping{changelog, versionFile})

			if got, err := cleanOf(t.Context(), g); err != nil || got != [2]any{true, ""} {
				t.Errorf("Clean() with VERSION %s = %v, %v, want the checkout clean", tt.name, got, err)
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
		want   string
	}{
		{
			name:   "another line changed",
			files:  map[string]string{"VERSION": "z\nVERSION = 1.2.3\ny\n"},
			script: shows("HEAD", commit, "VERSION", "x\nVERSION = 1.2.2\ny\n"),
			want:   "bookkeeping lets VERSION change on its version line alone, and more of it changed",
		},
		{
			name:  "new in the checkout, and not ignored",
			files: map[string]string{"VERSION": "VERSION = 1.2.3\n"},
			script: append(lacks("HEAD", commit, "VERSION"),
				runnertest.Answer{Argv: git("check-ignore", "-q", "--", "VERSION"), Result: code(1, "")}),
			want: "bookkeeping lets VERSION change on its version line alone, and it's new",
		},
		{
			name:   "gone from the checkout",
			script: shows("HEAD", commit, "VERSION", "VERSION = 1.2.2\n"),
			want:   "bookkeeping lets VERSION change on its version line alone, and it's gone",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, slices.Concat([]runnertest.Answer{statusLeavingOut("", "VERSION")}, tt.script)...)
			g := gitrepo.New(fake, checkout(t, tt.files))
			g.LeaveOut([]config.Bookkeeping{versionFile})

			if got, err := cleanOf(t.Context(), g); err != nil || got != [2]any{false, tt.want} {
				t.Errorf("Clean() with VERSION %s = %v, %v, want a change, as %q", tt.name, got, err, tt.want)
			}
		})
	}
}

func TestClean_AChangeGitListsReadsNoLinePatternFile(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, statusLeavingOut(" M main.go\n", "VERSION"))
	g := gitrepo.New(fake, checkout(t, map[string]string{"VERSION": "VERSION = 1.2.3\n"}))
	g.LeaveOut([]config.Bookkeeping{versionFile})

	if got, err := cleanOf(t.Context(), g); err != nil || got != [2]any{false, ""} {
		t.Errorf("Clean() with main.go changed = %v, %v, want a change git lists, VERSION never read", got, err)
	}
}

func TestClean_ALinePatternNamingAFolderIsRefused(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, slices.Concat([]runnertest.Answer{statusLeavingOut("", "VERSION")}, lacks("HEAD", commit, "VERSION"))...)
	g := gitrepo.New(fake, checkout(t, map[string]string{"VERSION/notes.md": "x\n"}))
	g.LeaveOut([]config.Bookkeeping{versionFile})

	_, _, err := g.Clean(t.Context())

	e, ok := errors.AsType[*failure.Error](err)
	wantWhat, wantFix := "bookkeeping's entry for VERSION names a folder in the checkout, and a line is a file's", "name the file the line is in, or list the folder whole"
	if !ok || e.Kind != failure.KindConfig || e.What != wantWhat || e.Fix != wantFix {
		t.Errorf("Clean() with VERSION a folder = %v, want the config refused, %q, fix %q", err, wantWhat, wantFix)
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

func TestEnsureUnmoved_NamesTheBookkeepingFileThatChangedBeyondItsVersionLine(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, slices.Concat(
		[]runnertest.Answer{
			{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")},
			statusLeavingOut("", "VERSION"),
		},
		shows("HEAD", commit, "VERSION", "x\nVERSION = 1.2.2\n"),
	)...)
	g := gitrepo.New(fake, checkout(t, map[string]string{"VERSION": "y\nVERSION = 1.2.3\n"}))
	g.LeaveOut([]config.Bookkeeping{versionFile})

	err := g.EnsureUnmoved(t.Context(), commit)

	e, ok := errors.AsType[*failure.Error](err)
	wantWhat := "the checkout changed during the release of aaaaaaa: bookkeeping lets VERSION change on its version line alone, and more of it changed, so the tag would hold changes press didn't build"
	wantFix := "undo or commit that change, then release again"
	if !ok || e.What != wantWhat || e.Fix != wantFix {
		t.Errorf("EnsureUnmoved(%s) with VERSION changed beyond its version line = %v, want %q, fix %q", commit, err, wantWhat, wantFix)
	}
}
