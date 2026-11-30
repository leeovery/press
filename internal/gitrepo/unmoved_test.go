package gitrepo_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner/runnertest"
)

func TestEnsureUnmoved_HEADAtTheCommitAndTheCheckoutClean(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")},
		runnertest.Answer{Argv: git("status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"), Result: ok("")},
	)

	if err := gitrepo.New(fake, root).EnsureUnmoved(t.Context(), commit); err != nil {
		t.Errorf("EnsureUnmoved(%s) = %v, want nil", commit, err)
	}
}

func TestEnsureUnmoved_Refusals(t *testing.T) {
	t.Parallel()
	moved := strings.Repeat("b", 40)
	tests := []struct {
		name     string
		script   []runnertest.Answer
		wantWhat string
		wantFix  string
	}{
		{
			name:     "HEAD moved",
			script:   []runnertest.Answer{{Argv: git("rev-parse", "HEAD"), Result: ok(moved + "\n")}},
			wantWhat: "HEAD moved from " + commit + ", the commit this release builds, to " + moved + ", so the tag would name a commit press didn't build",
			wantFix:  "release again",
		},
		{
			name: "the checkout changed",
			script: []runnertest.Answer{
				{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")},
				{Argv: git("status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"), Result: ok(" M main.go\n")},
			},
			wantWhat: "the checkout changed during the release of aaaaaaa: the tag would hold changes press didn't build",
			wantFix:  "undo, remove or commit them, or have git ignore them, then release again",
		},
		{
			name: "a file untracked that git doesn't ignore",
			script: []runnertest.Answer{
				{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")},
				{Argv: git("status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"), Result: ok("?? build.log\n")},
			},
			wantWhat: "the checkout changed during the release of aaaaaaa: the tag would hold changes press didn't build",
			wantFix:  "undo, remove or commit them, or have git ignore them, then release again",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.script...)

			err := gitrepo.New(fake, root).EnsureUnmoved(t.Context(), commit)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.What != tt.wantWhat || e.Fix != tt.wantFix {
				t.Errorf("EnsureUnmoved(%s) = %v, want %q, fix %q", commit, err, tt.wantWhat, tt.wantFix)
			}
		})
	}
}

func TestShort_IsTheFirstSevenCharacters(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ commit, want string }{{commit, "aaaaaaa"}, {"abc", "abc"}} {
		t.Run(tt.commit, func(t *testing.T) {
			t.Parallel()
			if got := gitrepo.Short(tt.commit); got != tt.want {
				t.Errorf("Short(%q) = %q, want %q", tt.commit, got, tt.want)
			}
		})
	}
}
