package gitrepo_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner/runnertest"
)

func TestLeaveOut_LeavesAPathInTheCheckoutOutOfClean(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// path and dir are what LeaveOut is given, each with {root} the
		// checkout's top and {link} a link to it; want, the path left out,
		// "" for none.
		path, dir string
		want      string
	}{
		{name: "a file at the top", path: "{root}/NEXT_RELEASE.md", want: "NEXT_RELEASE.md"},
		{name: "a file in a folder", path: "{root}/docs/notes.md", want: "docs/notes.md"},
		{name: "a path from the folder press runs in", path: "../NEXT_RELEASE.md", dir: "{root}/cmd", want: "NEXT_RELEASE.md"},
		{name: "a path through a link to the checkout", path: "{link}/NEXT_RELEASE.md", want: "NEXT_RELEASE.md"},
		{name: "a file outside the checkout", path: "{root}/../NEXT_RELEASE.md"},
		{name: "a file not there", path: "{root}/GONE.md"},
		{name: "a folder", path: "{root}/docs"},
		{name: "the checkout itself", path: "{root}"},
		{name: "none", path: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			top := t.TempDir()
			checkout := filepath.Join(top, "kit")
			if err := os.MkdirAll(filepath.Join(checkout, "cmd"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"kit/NEXT_RELEASE.md", "kit/docs/notes.md", "NEXT_RELEASE.md"} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(top, file)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(top, file), []byte("## 1.2.3\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(top, "link")
			if err := os.Symlink(checkout, link); err != nil {
				t.Fatal(err)
			}
			expand := strings.NewReplacer("{root}", checkout, "{link}", link).Replace
			status := git("status", "--porcelain")
			if tt.want != "" {
				status = append(status, "--", ":(top,literal,exclude)"+tt.want)
			}
			fake := runnertest.New(t, runnertest.Answer{Argv: status, Result: ok("")})
			g := gitrepo.New(fake, checkout)

			g.LeaveOut(expand(tt.path), expand(tt.dir))

			if clean, err := g.Clean(t.Context()); err != nil || !clean {
				t.Errorf("Clean() = %v, %v, want the checkout clean", clean, err)
			}
		})
	}
}

func TestEnsureUnmoved_LeavesOutWhatLeaveOutNames(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")},
		runnertest.Answer{Argv: git("status", "--porcelain", "--", ":(top,literal,exclude)NEXT_RELEASE.md"), Result: ok("")},
	)
	g := gitrepo.New(fake, checkout)
	notes := filepath.Join(checkout, "NEXT_RELEASE.md")
	if err := os.WriteFile(notes, []byte("## 1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.LeaveOut(notes, checkout)

	if err := g.EnsureUnmoved(t.Context(), commit); err != nil {
		t.Errorf("EnsureUnmoved(%s) = %v, want nil", commit, err)
	}
}
