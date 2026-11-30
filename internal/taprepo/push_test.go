package taprepo_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/taprepo"
)

// mintFormula is mint's formula, as another release pushes it.
const mintFormula = "class Mint < Formula\n  version \"0.4.0\"\nend\n"

func TestPush_WritesCommitsAndPushesTheWholeFile(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	before := m.Tap.Tip()
	c, _ := newClone(t, m)

	outcome, err := c.Push(t.Context(), kitChange())

	if err != nil || outcome != taprepo.OutcomePushed {
		t.Fatalf("Push() = %s, %v, want pushed", outcome, err)
	}
	tip := m.Tap.Tip()
	want := map[string]string{"README.md": "# Example's tap\n", "Formula/kit.rb": kitFormula}
	if len(tip.Files) != len(want) || tip.Files["Formula/kit.rb"] != kitFormula || tip.Files["README.md"] != want["README.md"] {
		t.Errorf("the tap's tip holds %q, want %q", tip.Files, want)
	}
	if tip.Message != "Update kit formula to 1.2.3" || tip.Parent != before.ID {
		t.Errorf("the tap's tip is %q on %s, want %q on the tip before, %s", tip.Message, tip.Parent, "Update kit formula to 1.2.3", before.ID)
	}
}

func TestPush_AFileThatMatchesCommitsNothing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Tap.Commit("Update kit formula to 1.2.3", map[string]string{"Formula/kit.rb": kitFormula})
	commits := len(m.Tap.Commits)
	c, _ := newClone(t, m)

	outcome, err := c.Push(t.Context(), kitChange())

	if err != nil || outcome != taprepo.OutcomeHeld {
		t.Fatalf("Push() of what the tap holds = %s, %v, want held", outcome, err)
	}
	if got := gitIn(t, m, c.Dir, 0); ranAny(got, "commit", "push") || len(m.Tap.Commits) != commits {
		t.Errorf("Push() of what the tap holds ran %q, leaving %d commits; want nothing committed or pushed, %d", got, len(m.Tap.Commits), commits)
	}
}

func TestPush_LeavesTheTapWhereTheChangeSaysSo(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	c, _ := newClone(t, m)
	ch := kitChange()
	ch.Make = func(taprepo.Tree) (taprepo.File, error) { return taprepo.File{Leave: true}, nil }

	outcome, err := c.Push(t.Context(), ch)

	if err != nil || outcome != taprepo.OutcomeLeft {
		t.Fatalf("Push() = %s, %v, want the tap left", outcome, err)
	}
	if got := gitIn(t, m, c.Dir, 0); ranAny(got, "add", "commit", "push") || len(m.Tap.Commits) != 1 {
		t.Errorf("Push() of a change that leaves the tap ran %q, want nothing staged, committed or pushed", got)
	}
}

// anotherReleaseOnPush has another release push mint's formula to the tap
// as each of the first n pushes press makes is under way, so the tap moves
// on ahead of it.
func anotherReleaseOnPush(m *fakemac.Mac, n int32) {
	var pushes atomic.Int32
	m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
		if pushes.Add(1) <= n {
			m.Tap.Commit("Update mint formula to 0.4.0", map[string]string{"Formula/mint.rb": mintFormula})
		}
		return m.Simulate(c)
	})
}

func TestPush_ARejectedPushIsRedoneFromTheFreshTip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		anotherReleaseOnPush(m, 1)
		c, _ := newClone(t, m)
		ch := kitChange()
		var sawMint []bool
		ch.Make = func(tap taprepo.Tree) (taprepo.File, error) {
			_, found, err := tap.Read("Formula/mint.rb")
			sawMint = append(sawMint, found)
			return taprepo.File{Text: kitFormula}, err
		}
		start := time.Now()

		outcome, err := c.Push(t.Context(), ch)

		if err != nil || outcome != taprepo.OutcomePushed {
			t.Fatalf("Push() = %s, %v, want pushed once the tap moved on", outcome, err)
		}
		if !slices.Equal(sawMint, []bool{false, true}) {
			t.Errorf("Push() made the file from taps holding mint's formula %v, want made again from the fresh tip, which holds it", sawMint)
		}
		tip := m.Tap.Tip()
		if mint := m.Tap.Commits[len(m.Tap.Commits)-2]; tip.Parent != mint.ID || tip.Files["Formula/mint.rb"] != mintFormula || tip.Files["Formula/kit.rb"] != kitFormula {
			t.Errorf("the tap's tip is %+v, want kit's formula on mint's release, holding both", tip)
		}
		if waited := time.Since(start); waited < time.Second || waited >= 2*time.Second {
			t.Errorf("Push() waited %v before pushing again, want a second or two", waited)
		}
	})
}

func TestPush_GivesUpAfterFiveTries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		anotherReleaseOnPush(m, 1000)
		c, _ := newClone(t, m)
		start := time.Now()

		_, err := c.Push(t.Context(), kitChange())

		checkFailure(t, err, "the tap, git@github.com:example/homebrew-tap.git, moved on each of the 5 times press pushed Formula/kit.rb to it", "")
		pushes := slices.DeleteFunc(gitIn(t, m, c.Dir, 0), func(argv []string) bool { return argv[0] != "push" })
		if len(pushes) != 5 {
			t.Errorf("Push() pushed %d times, want 5", len(pushes))
		}
		if waited := time.Since(start); waited < 4*time.Second || waited >= 8*time.Second {
			t.Errorf("Push() gave up after %v, want four waits of a second or two", waited)
		}
	})
}

func TestPush_NeverMergesOrRebases(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		anotherReleaseOnPush(m, 2)
		c, _ := newClone(t, m)

		if _, err := c.Push(t.Context(), kitChange()); err != nil {
			t.Fatalf("Push() error = %v", err)
		}

		for _, argv := range gitIn(t, m, c.Dir, 0) {
			forced := argv[0] == "push" && (slices.Contains(argv, "--force") || slices.Contains(argv, "-f") || strings.HasPrefix(argv[len(argv)-1], "+"))
			if forced || slices.Contains([]string{"merge", "rebase", "pull", "cherry-pick"}, argv[0]) {
				t.Errorf("Push() ran git %q, want the tap's tip taken, never merged, rebased or pushed by force", argv)
			}
		}
	})
}

func TestPush_AnyOtherFailureFailsAtOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		answer   runner.Result
		wantWhat string
		wantFix  string
	}{
		{
			name: "a hook refusing it",
			answer: runner.Result{
				Code:   1,
				Stdout: "To git@github.com:example/homebrew-tap.git\n!\tHEAD:refs/heads/main\t[remote rejected] (pre-receive hook declined)\n",
				Stderr: "error: failed to push some refs to 'git@github.com:example/homebrew-tap.git'\n",
			},
			wantWhat: "git can't push to the tap, git@github.com:example/homebrew-tap.git: To git@github.com:example/homebrew-tap.git\n!\tHEAD:refs/heads/main\t[remote rejected] (pre-receive hook declined)\nerror: failed to push some refs to 'git@github.com:example/homebrew-tap.git'",
		},
		{
			name:     "a key that would ask for its passphrase",
			answer:   runner.Result{Code: 128, Stderr: "git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.\n"},
			wantWhat: "git can't push to the tap, git@github.com:example/homebrew-tap.git: git wants a credential, and can't ask for one, as press gives it no terminal: git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.",
			wantFix:  "load the tap's SSH key into the agent, as ssh-add --apple-use-keychain ~/.ssh/<key> does",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.On(fakemac.Argv("git", "push"), fakemac.Gives(tt.answer))
			c, _ := newClone(t, m)

			_, err := c.Push(t.Context(), kitChange())

			checkFailure(t, err, tt.wantWhat, tt.wantFix)
			if pushes := slices.DeleteFunc(gitIn(t, m, c.Dir, 0), func(argv []string) bool { return argv[0] != "push" }); len(pushes) != 1 {
				t.Errorf("Push() pushed %d times, want once", len(pushes))
			}
		})
	}
}

// linksIn has the tap, once the clone is reset to it, hold link, a path in
// it, as a symbolic link to a file or folder outside the clone holding kit's
// formula, which it gives.
func linksIn(t *testing.T, m *fakemac.Mac, c taprepo.Clone, link string) string {
	t.Helper()
	outside := filepath.Join(t.TempDir(), "outside")
	target := outside
	if link == "Formula" {
		target = filepath.Join(outside, "kit.rb")
	}
	writeFile(t, target, "class Elsewhere < Formula\nend\n")
	m.On(fakemac.Argv("git", "clean"), func(cmd runner.Command) runner.Result {
		res := m.Simulate(cmd)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(c.Dir, link)), 0o755); err != nil {
			return runner.Result{Code: 1, Stderr: err.Error()}
		}
		if err := os.Symlink(outside, filepath.Join(c.Dir, link)); err != nil {
			return runner.Result{Code: 1, Stderr: err.Error()}
		}
		return res
	})
	return target
}

// links are the paths a symbolic link in the tap can be on the way to
// Formula/kit.rb, and press's refusal of each.
var links = []struct {
	name, link, wantWhat, wantFix string
}{
	{
		name:     "the file",
		link:     "Formula/kit.rb",
		wantWhat: "the tap's Formula/kit.rb is a symbolic link, and press reads and writes a tap's files as themselves, never through one",
		wantFix:  "replace the link in the tap with the file itself",
	},
	{
		name:     "its folder",
		link:     "Formula",
		wantWhat: "the tap's Formula/kit.rb is in Formula, a symbolic link, and press reads and writes a tap's files as themselves, never through one",
		wantFix:  "replace the link in the tap with the folder itself",
	},
}

func TestPush_NeverWritesThroughASymbolicLink(t *testing.T) {
	t.Parallel()
	for _, tt := range links {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			c, _ := newClone(t, m)
			target := linksIn(t, m, c, tt.link)

			_, err := c.Push(t.Context(), kitChange())

			checkFailure(t, err, tt.wantWhat, tt.wantFix)
			if got, err := os.ReadFile(target); err != nil || string(got) != "class Elsewhere < Formula\nend\n" {
				t.Errorf("Push() through a link left %s holding %q, %v; want it as it was", target, got, err)
			}
		})
	}
}

func TestTree_NeverReadsThroughASymbolicLink(t *testing.T) {
	t.Parallel()
	for _, tt := range links {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			c, _ := newClone(t, m)
			linksIn(t, m, c, tt.link)
			var read error
			reads := kitChange()
			reads.Make = func(tree taprepo.Tree) (taprepo.File, error) {
				_, _, read = tree.Read("Formula/kit.rb")
				return taprepo.File{Leave: true}, nil
			}

			if _, err := c.Push(t.Context(), reads); err != nil {
				t.Fatal(err)
			}

			checkFailure(t, read, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestPush_AnInterruptWaitingToPushAgainStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		anotherReleaseOnPush(m, 1000)
		c, _ := newClone(t, m)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(500*time.Millisecond, cancel)

		_, err := c.Push(ctx, kitChange())

		if !isCanceled(err) {
			t.Errorf("Push() interrupted while it waits = %v, want the interrupt", err)
		}
	})
}

func TestPush_DryRunShowsTheDiffAndPushesNothing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	commits := len(m.Tap.Commits)
	c, _ := newClone(t, m)

	diff, outcome, err := c.Diff(t.Context(), kitChange())

	if err != nil || outcome != taprepo.OutcomeShown {
		t.Fatalf("Diff() = %s, %v, want the diff shown", outcome, err)
	}
	want := "diff --git a/Formula/kit.rb b/Formula/kit.rb\nnew file mode 100644\n--- /dev/null\n+++ b/Formula/kit.rb\n@@ -0,0 +1,3 @@\n+class Kit < Formula\n+  version \"1.2.3\"\n+end\n"
	if diff != want {
		t.Errorf("Diff() =\n%s\nwant\n%s", diff, want)
	}
	if got := gitIn(t, m, c.Dir, 0); ranAny(got, "commit", "push") || len(m.Tap.Commits) != commits {
		t.Errorf("Diff() ran %q, want nothing committed or pushed", got)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "Formula", "kit.rb")); !os.IsNotExist(err) {
		t.Errorf("Diff() left the formula in the clone: %v; want the clone reset", err)
	}
}

func TestPush_DryRunOfWhatTheTapHoldsShowsNothing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Tap.Commit("Update kit formula to 1.2.3", map[string]string{"Formula/kit.rb": kitFormula})
	c, _ := newClone(t, m)

	diff, outcome, err := c.Diff(t.Context(), kitChange())

	if err != nil || outcome != taprepo.OutcomeHeld || diff != "" {
		t.Errorf("Diff() of what the tap holds = %q, %s, %v, want no diff, held", diff, outcome, err)
	}
}
