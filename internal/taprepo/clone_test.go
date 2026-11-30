package taprepo_test

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/taprepo"
	"github.com/leeovery/press/internal/work"
)

func TestNew_IsTheTapsCloneInTheCache(t *testing.T) {
	t.Parallel()
	c := taprepo.New("/Users/someone/Library/Caches/press", config.Tap{URL: "git@github.com:example/homebrew-tap.git"}, nil, nil)

	if want := "/Users/someone/Library/Caches/press/taps/homebrew-tap"; c.Dir != want || c.URL != "git@github.com:example/homebrew-tap.git" {
		t.Errorf("New() = %s of %s, want %s of the tap's URL", c.Dir, c.URL, want)
	}
}

func TestClone_ClonesWhereThereIsNone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	c, _ := newClone(t, m)

	if _, err := c.Push(t.Context(), kitChange()); err != nil {
		t.Fatalf("Push() error = %v", err)
	}

	first := m.Commands()[0]
	want := cloneArgs(m, c)
	if got := gitIn(t, m, filepath.Dir(c.Dir), 0); first.Dir != filepath.Dir(c.Dir) || !slices.EqualFunc(got, [][]string{want}, slices.Equal) {
		t.Errorf("Push() ran first %s in %s, want git %q in %s", first, first.Dir, want, filepath.Dir(c.Dir))
	}
	if info, err := os.Stat(filepath.Join(c.Dir, ".git")); err != nil || !info.IsDir() {
		t.Errorf("Push() left no clone in %s", c.Dir)
	}
}

func TestClone_EachUseFetchesThenResetsAndCleansToTheDefaultBranch(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Tap.Branch = "trunk"
	c, _ := newClone(t, m)
	if _, err := c.Push(t.Context(), writes("Formula/mint.rb", "class Mint < Formula\nend\n")); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(c.Dir, "Formula", "stray.rb")
	writeFile(t, stray, "left by a run cut short\n")
	writeFile(t, filepath.Join(c.Dir, "README.md"), "changed by hand\n")
	from := len(m.Commands())

	if _, err := c.Push(t.Context(), kitChange()); err != nil {
		t.Fatalf("Push() error = %v", err)
	}

	want := [][]string{
		{"rev-parse", "--show-toplevel"},
		{"config", "--get", "remote.origin.url"},
		{"fetch", "--prune", "origin"},
		{"ls-remote", "--symref", "origin", "HEAD"},
		{"checkout", "--force", "-B", "trunk", "refs/remotes/origin/trunk"},
		{"reset", "--hard", "refs/remotes/origin/trunk"},
		{"clean", "-ffdx"},
		{"add", "--", "Formula/kit.rb"},
		{"diff", "--cached", "--quiet"},
		{"commit", "-m", "Update kit formula to 1.2.3"},
		{"push", "--porcelain", "origin", "HEAD:refs/heads/trunk"},
	}
	if got := gitIn(t, m, c.Dir, from); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Push() ran git\n%q\nwant\n%q", got, want)
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Errorf("Push() left %s: %v; want the clone cleaned", stray, err)
	}
	if got, err := os.ReadFile(filepath.Join(c.Dir, "README.md")); err != nil || string(got) != "# Example's tap\n" {
		t.Errorf("the clone's README.md = %q, %v; want the change by hand reset away", got, err)
	}
}

func TestClone_ADamagedCloneIsClonedAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		damage  func(m *fakemac.Mac, c taprepo.Clone) error
		wantWhy string
	}{
		{
			name: "not a repository",
			damage: func(_ *fakemac.Mac, c taprepo.Clone) error {
				return os.RemoveAll(filepath.Join(c.Dir, ".git"))
			},
			wantWhy: "it isn't a git repository",
		},
		{
			name: "another origin",
			damage: func(m *fakemac.Mac, c taprepo.Clone) error {
				m.Tap.Reorigin(c.Dir, "git@github.com:example/other.git")
				return nil
			},
			wantWhy: "its origin is git@github.com:example/other.git, not git@github.com:example/homebrew-tap.git",
		},
		{
			name: "a reset failing",
			damage: func(m *fakemac.Mac, _ taprepo.Clone) error {
				var resets atomic.Int32
				m.On(fakemac.Argv("git", "reset", "--hard"), func(cmd runner.Command) runner.Result {
					if resets.Add(1) == 1 {
						return runner.Result{Code: 128, Stderr: "fatal: unable to write new index file\n"}
					}
					return m.Simulate(cmd)
				})
				return nil
			},
			wantWhy: "git reset --hard refs/remotes/origin/main failed: fatal: unable to write new index file",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			c, s := newClone(t, m)
			if _, err := c.Push(t.Context(), writes("Formula/mint.rb", "class Mint < Formula\nend\n")); err != nil {
				t.Fatal(err)
			}
			if err := tt.damage(m, c); err != nil {
				t.Fatal(err)
			}
			from := len(m.Commands())

			outcome, err := c.Push(t.Context(), kitChange())

			if err != nil || outcome != taprepo.OutcomePushed {
				t.Fatalf("Push() of a damaged clone = %s, %v, want it cloned again and pushed", outcome, err)
			}
			if got := gitIn(t, m, filepath.Dir(c.Dir), from); !slices.EqualFunc(got, [][]string{cloneArgs(m, c)}, slices.Equal) {
				t.Errorf("Push() of a damaged clone ran %q in the taps' folder, want it cloned again, once", got)
			}
			if want := []string{"Cloning the tap again into " + c.Dir + ", as " + tt.wantWhy + "."}; !slices.Equal(s.all(), want) {
				t.Errorf("Push() said %q, want %q", s.all(), want)
			}
		})
	}
}

func TestClone_AFreshCloneThatWontResetFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	c, _ := newClone(t, m)
	m.On(fakemac.Argv("git", "clean"), fakemac.Gives(runner.Result{Code: 1, Stderr: "warning: failed to remove Formula/: Permission denied\n"}))

	_, err := c.Push(t.Context(), kitChange())

	checkFailure(t, err, "the tap's clone, "+c.Dir+", cloned afresh, won't reset: git clean -ffdx failed: warning: failed to remove Formula/: Permission denied",
		"put right what git says, then remove "+c.Dir+", and press clones the tap again")
	if clones := len(gitIn(t, m, filepath.Dir(c.Dir), 0)); clones != 1 {
		t.Errorf("Push() cloned the tap %d times, want once: a fresh clone that won't reset isn't cloned again", clones)
	}
}

func TestClone_AFetchThatFailsFailsAndKeepsTheClone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	c, _ := newClone(t, m)
	if _, err := c.Push(t.Context(), writes("Formula/mint.rb", "class Mint < Formula\nend\n")); err != nil {
		t.Fatal(err)
	}
	m.On(fakemac.Argv("git", "fetch"), fakemac.Gives(runner.Result{Code: 128, Stderr: "ssh: Could not resolve hostname github.com: nodename nor servname provided, or not known\nfatal: Could not read from remote repository.\n"}))
	from := len(m.Commands())

	_, err := c.Push(t.Context(), kitChange())

	checkFailure(t, err, "git can't fetch the tap, git@github.com:example/homebrew-tap.git: ssh: Could not resolve hostname github.com: nodename nor servname provided, or not known\nfatal: Could not read from remote repository.",
		"should git say the clone itself is broken, remove "+c.Dir+", and press clones the tap again")
	if !files.IsRegular(filepath.Join(c.Dir, "Formula", "mint.rb")) || len(gitIn(t, m, filepath.Dir(c.Dir), from)) != 0 {
		t.Errorf("Push() with a fetch failing removed or cloned the clone again, want it kept: the network or the key failed, not the clone")
	}
}

func TestClone_ACloneNotTheTapsOnceClonedAgainFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	c, _ := newClone(t, m)
	if _, err := c.Push(t.Context(), writes("Formula/mint.rb", "class Mint < Formula\nend\n")); err != nil {
		t.Fatal(err)
	}
	m.On(fakemac.Argv("git", "config", "--get", "remote.origin.url"), fakemac.Gives(runner.Result{Stdout: "git@github.com:example/other.git\n"}))
	from := len(m.Commands())

	_, err := c.Push(t.Context(), kitChange())

	checkFailure(t, err,
		"the tap's clone, "+c.Dir+", cloned again, isn't the tap's still: its origin is git@github.com:example/other.git, not git@github.com:example/homebrew-tap.git",
		"put right what git says, then remove "+c.Dir+", and press clones the tap again")
	if got := gitIn(t, m, c.Dir, from); ranAny(got, "fetch", "checkout", "reset", "clean", "add", "commit", "push") {
		t.Errorf("Push() of a clone not the tap's, cloned again, went on, running %q", got)
	}
	if clones := len(gitIn(t, m, filepath.Dir(c.Dir), from)); clones != 1 {
		t.Errorf("Push() cloned the tap %d times, want once more", clones)
	}
}

func TestClone_GitActsOnTheCloneAloneWhateverPressInherits(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	project := filepath.Join(m.Repo.Root, ".git")
	m.Env = map[string]string{
		"GIT_DIR": project, "GIT_WORK_TREE": m.Repo.Root, "GIT_INDEX_FILE": filepath.Join(project, "index"),
		"GIT_REFERENCE_BACKEND": "files://" + project, "GIT_AUTHOR_DATE": "@0 +0000",
	}
	c, _ := newClone(t, m)
	head := m.Repo.Head

	for _, text := range []string{kitFormula, strings.Replace(kitFormula, "1.2.3", "1.2.4", 1)} {
		if outcome, err := c.Push(t.Context(), writes("Formula/kit.rb", text)); err != nil || outcome != taprepo.OutcomePushed {
			t.Fatalf("Push() under a git hook's environment = %s, %v, want it pushed", outcome, err)
		}
	}

	if got, _ := m.Tap.File("Formula/kit.rb"); !strings.Contains(got, "1.2.4") || m.Repo.Head != head {
		t.Errorf("the tap's Formula/kit.rb =\n%s\nand the project's HEAD %s; want 1.2.4 pushed, and the project as it was, at %s", got, m.Repo.Head, head)
	}
	gitIn(t, m, filepath.Dir(c.Dir), 0)
	gitIn(t, m, c.Dir, 0)
}

func TestClone_ACredentialGitCantAskForSaysSo(t *testing.T) {
	t.Parallel()
	const (
		key     = "git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository."
		noKey   = ": " + noKeyMeans + ": "
		helper  = "fatal: could not read Username for 'https://github.com': terminal prompts disabled"
		cant    = ": git wants a credential, and can't ask for one, as press gives it no terminal: "
		setup   = "set a credential helper that answers for the tap's host, as gh auth setup-git does"
		host    = "Host key verification failed.\nfatal: Could not read from remote repository."
		unknown = ": ssh doesn't know the tap's host, and can't ask whether to trust it, as press gives it no terminal: "
		trust   = "run ssh -T git@github.com once in a terminal, and accept the host's key"
	)
	tests := []struct {
		name     string
		failing  string
		said     string
		wantWhat string
		wantFix  string
	}{
		{name: "a clone, over SSH", failing: "clone", said: key, wantWhat: "git can't clone the tap, git@github.com:example/homebrew-tap.git" + noKey + key, wantFix: noKeyFix},
		{name: "a fetch, over HTTPS", failing: "fetch", said: helper, wantWhat: "git can't fetch the tap, git@github.com:example/homebrew-tap.git" + cant + helper, wantFix: setup},
		{name: "a listing of its HEAD", failing: "ls-remote", said: key, wantWhat: "git can't reach the tap, git@github.com:example/homebrew-tap.git" + noKey + key, wantFix: noKeyFix},
		{name: "a clone from a host ssh doesn't know", failing: "clone", said: host, wantWhat: "git can't clone the tap, git@github.com:example/homebrew-tap.git" + unknown + host, wantFix: trust},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			c, _ := newClone(t, m)
			m.On(fakemac.Argv("git", tt.failing), fakemac.Gives(runner.Result{Code: 128, Stderr: tt.said + "\n"}))

			_, err := c.Push(t.Context(), kitChange())

			checkFailure(t, err, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestClone_IsHeldWhileInUse(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	c := taprepo.New(filepath.Join(m.Home, "cache"), tap(m), m, func(string) {})
	alive := func(pid int) bool { return pid == 1 }
	release, err := c.Hold(&work.Holds{}, 1, alive, func(string) {})
	if err != nil {
		t.Fatalf("Hold() by process 1 error = %v", err)
	}

	_, err = c.Hold(&work.Holds{}, 2, alive, func(string) {})

	checkFailure(t, err, "another press run, process 1, holds "+c.Dir, "run again once it ends")
	release()
	again, err := c.Hold(&work.Holds{}, 2, alive, func(string) {})
	if err != nil {
		t.Fatalf("Hold() by process 2, once process 1 let go, error = %v", err)
	}
	again()
}

func TestClone_ItsLockOutlivesAClean(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	c, _ := newClone(t, m)

	if _, err := c.Push(t.Context(), kitChange()); err != nil {
		t.Fatal(err)
	}

	if !files.IsRegular(c.Dir + ".lock") {
		t.Errorf("Push() left no lock beside the clone, %s.lock, while it's held", c.Dir)
	}
}

func TestReach_IsTheTapsDefaultBranchReadingNothingElse(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Tap.Branch = "trunk"

	branch, err := taprepo.Reach(t.Context(), m, tap(m))

	if err != nil || branch != "trunk" {
		t.Errorf("Reach() = %q, %v, want trunk", branch, err)
	}
	want := [][]string{{"git", "ls-remote", "--symref", m.Tap.URL, "HEAD"}}
	if got := m.Argvs(""); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Reach() ran %q, want %q", got, want)
	}
	checkInherits(t, m.Commands()[0])
}

func TestReach_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		url      string
		answer   runner.Result
		wantWhat string
		wantFix  string
	}{
		{
			name:     "a tap git can't reach",
			answer:   runner.Result{Code: 128, Stderr: "fatal: Could not read from remote repository.\n"},
			wantWhat: "git can't reach the tap, git@github.com:example/homebrew-tap.git: fatal: Could not read from remote repository.",
		},
		{
			name:     "a tap whose URL holds a token",
			url:      "https://someone:secret@git.example.com/example/homebrew-tap.git",
			answer:   runner.Result{Code: 128, Stderr: "fatal: repository 'https://git.example.com/example/homebrew-tap.git/' not found\n"},
			wantWhat: "git can't reach the tap, https://git.example.com/example/homebrew-tap.git: fatal: repository 'https://git.example.com/example/homebrew-tap.git/' not found",
		},
		{
			name:     "a host ssh doesn't know, on a port of its own",
			url:      "ssh://git@git.example.com:2222/example/homebrew-tap.git",
			answer:   runner.Result{Code: 128, Stderr: "Host key verification failed.\n"},
			wantWhat: "git can't reach the tap, ssh://git.example.com:2222/example/homebrew-tap.git: ssh doesn't know the tap's host, and can't ask whether to trust it, as press gives it no terminal: Host key verification failed.",
			wantFix:  "run ssh -T -p 2222 git@git.example.com once in a terminal, and accept the host's key",
		},
		{
			name:     "a host ssh doesn't know, named alone",
			url:      "git.example.com:example/homebrew-tap.git",
			answer:   runner.Result{Code: 128, Stderr: "Host key verification failed.\n"},
			wantWhat: "git can't reach the tap, git.example.com:example/homebrew-tap.git: ssh doesn't know the tap's host, and can't ask whether to trust it, as press gives it no terminal: Host key verification failed.",
			wantFix:  "run ssh -T git.example.com once in a terminal, and accept the host's key",
		},
		{
			name:     "a host ssh doesn't know, through a URL ssh doesn't reach",
			url:      "https://git.example.com/example/homebrew-tap.git",
			answer:   runner.Result{Code: 128, Stderr: "Host key verification failed.\n"},
			wantWhat: "git can't reach the tap, https://git.example.com/example/homebrew-tap.git: ssh doesn't know the tap's host, and can't ask whether to trust it, as press gives it no terminal: Host key verification failed.",
			wantFix:  "run ssh -T <the tap's host> once in a terminal, and accept the host's key",
		},
		{
			name:     "an empty tap",
			answer:   runner.Result{},
			wantWhat: "the tap, git@github.com:example/homebrew-tap.git, names no default branch: its HEAD is no branch, as an empty repository's isn't",
			wantFix:  "push its first commit",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.On(fakemac.Argv("git", "ls-remote"), fakemac.Gives(tt.answer))
			to := tap(m)
			to.URL = cmp.Or(tt.url, to.URL)

			_, err := taprepo.Reach(t.Context(), m, to)

			checkFailure(t, err, tt.wantWhat, tt.wantFix)
		})
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
