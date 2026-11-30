package fakemac_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

// gitIn runs git with args in dir on m.
func gitIn(t *testing.T, m *fakemac.Mac, dir string, args ...string) runner.Result {
	t.Helper()
	return m.Run(t.Context(), runner.Command{Name: "git", Args: args, Dir: dir})
}

// cloned is a clone of m's tap, in a folder of the test's own.
func cloned(t *testing.T, m *fakemac.Mac) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "homebrew-tap")
	if res := gitIn(t, m, filepath.Dir(dir), "clone", "--origin", "origin", m.Tap.URL, dir); !res.OK() {
		t.Fatalf("git clone = %+v", res)
	}
	return dir
}

// commitIn writes text at path in the clone at dir, then stages and commits
// it.
func commitIn(t *testing.T, m *fakemac.Mac, dir, path, text string) {
	t.Helper()
	writeTo(t, filepath.Join(dir, path), text)
	for _, args := range [][]string{{"add", "--", path}, {"commit", "-m", "Update " + path}} {
		if res := gitIn(t, m, dir, args...); !res.OK() {
			t.Fatalf("git %q = %+v", args, res)
		}
	}
}

func writeTo(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTap_ACloneHoldsTheTipAndPushesOntoIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	dir := cloned(t, m)
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil || string(readme) != "# Example's tap\n" {
		t.Fatalf("the clone's README.md = %q, %v, want the tap's", readme, err)
	}
	commitIn(t, m, dir, "Formula/kit.rb", "class Kit < Formula\nend\n")

	res := gitIn(t, m, dir, "push", "--porcelain", "origin", "HEAD:refs/heads/main")

	if !res.OK() || res.Stdout != "To "+m.Tap.URL+"\n \tHEAD:refs/heads/main\t0000001..0000002\nDone\n" {
		t.Errorf("git push = %+v, want it pushed", res)
	}
	if got, _ := m.Tap.File("Formula/kit.rb"); got != "class Kit < Formula\nend\n" || m.Tap.Tip().Message != "Update Formula/kit.rb" {
		t.Errorf("the tap's tip holds %q, %q; want the commit pushed", got, m.Tap.Tip().Message)
	}
}

func TestTap_APushBehindTheTipIsRejected(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	dir := cloned(t, m)
	commitIn(t, m, dir, "Formula/kit.rb", "class Kit < Formula\nend\n")
	m.Tap.Commit("Update mint formula", map[string]string{"Formula/mint.rb": "class Mint < Formula\nend\n"})

	unfetched := gitIn(t, m, dir, "push", "--porcelain", "origin", "HEAD:refs/heads/main")
	gitIn(t, m, dir, "fetch", "--prune", "origin")
	fetched := gitIn(t, m, dir, "push", "--porcelain", "origin", "HEAD:refs/heads/main")

	if want := "To " + m.Tap.URL + "\n!\tHEAD:refs/heads/main\t[rejected] (fetch first)\n"; unfetched.Code != 1 || unfetched.Stdout != want {
		t.Errorf("git push behind a tip not fetched = %+v, want %q", unfetched, want)
	}
	if want := "To " + m.Tap.URL + "\n!\tHEAD:refs/heads/main\t[rejected] (non-fast-forward)\n"; fetched.Code != 1 || fetched.Stdout != want {
		t.Errorf("git push behind a tip fetched = %+v, want %q", fetched, want)
	}
	if _, found := m.Tap.File("Formula/kit.rb"); found {
		t.Error("the tap took a push behind its tip")
	}
}

func TestTap_ResetAndCleanTakeTheFetchedTipAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	dir := cloned(t, m)
	commitIn(t, m, dir, "Formula/kit.rb", "class Kit < Formula\nend\n")
	writeTo(t, filepath.Join(dir, "stray.rb"), "x\n")
	m.Tap.Commit("Update mint formula", map[string]string{"Formula/mint.rb": "class Mint < Formula\nend\n"})

	for _, args := range [][]string{{"fetch", "--prune", "origin"}, {"checkout", "--force", "-B", "main", "refs/remotes/origin/main"}, {"reset", "--hard", "refs/remotes/origin/main"}, {"clean", "-ffdx"}} {
		if res := gitIn(t, m, dir, args...); !res.OK() {
			t.Fatalf("git %q = %+v", args, res)
		}
	}

	for path, want := range map[string]bool{"Formula/mint.rb": true, "Formula/kit.rb": false, "stray.rb": false, "README.md": true} {
		if _, err := os.Stat(filepath.Join(dir, path)); (err == nil) != want {
			t.Errorf("the clone holds %s: %v, want %v", path, err == nil, want)
		}
	}
	if res := gitIn(t, m, dir, "diff", "--cached", "--quiet"); !res.OK() {
		t.Errorf("git diff --cached --quiet once reset = %+v, want nothing staged", res)
	}
}

func TestTap_LsRemoteNamesItsDefaultBranch(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Tap.Branch = "trunk"

	res := gitIn(t, m, "", "ls-remote", "--symref", m.Tap.URL, "HEAD")

	if want := "ref: refs/heads/trunk\tHEAD\n" + m.Tap.Tip().ID + "\tHEAD\n"; !res.OK() || res.Stdout != want {
		t.Errorf("git ls-remote --symref = %+v, want %q", res, want)
	}
}

func TestTap_GitActsOnTheRepositoryItsEnvironmentNames(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	dir := cloned(t, m)
	m.Env = map[string]string{"GIT_DIR": filepath.Join(m.Repo.Root, ".git"), "GIT_WORK_TREE": m.Repo.Root}
	tests := []struct {
		name string
		c    runner.Command
		want string
	}{
		{
			name: "the hook's, inherited",
			c:    runner.Command{Name: "git", Args: []string{"rev-parse", "--show-toplevel"}, Dir: dir},
			want: m.Repo.Root,
		},
		{
			name: "the clone, withholding the hook's",
			c:    runner.Command{Name: "git", Args: []string{"rev-parse", "--show-toplevel"}, Dir: dir, Withhold: []string{"GIT_DIR", "GIT_WORK_TREE"}},
			want: resolved(t, dir),
		},
		{
			name: "the clone, its own given from anywhere",
			c:    runner.Command{Name: "git", Args: []string{"rev-parse", "--show-toplevel"}, Env: []string{"GIT_DIR=" + filepath.Join(dir, ".git"), "GIT_WORK_TREE=" + dir}},
			want: resolved(t, dir),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if res := m.Run(t.Context(), tt.c); !res.OK() || res.Stdout != tt.want+"\n" {
				t.Errorf("git rev-parse --show-toplevel = %+v, want %s", res, tt.want)
			}
		})
	}
}

// resolved is path, its links resolved, as git names a repository's top.
func resolved(t *testing.T, path string) string {
	t.Helper()
	got, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTap_ACloneRefusesAnInheritedWorkTree(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Env = map[string]string{"GIT_WORK_TREE": m.Repo.Root}
	dir := filepath.Join(t.TempDir(), "homebrew-tap")

	res := gitIn(t, m, filepath.Dir(dir), "clone", "--origin", "origin", m.Tap.URL, dir)

	if want := "fatal: working tree '" + m.Repo.Root + "' already exists."; res.Code != 128 || res.Stderr != want {
		t.Errorf("git clone with GIT_WORK_TREE inherited = %+v, want 128, %q", res, want)
	}
}

func TestTap_AFolderNoLongerAGitRepositoryIsntOne(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	dir := cloned(t, m)
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}

	res := gitIn(t, m, dir, "rev-parse", "--show-toplevel")

	if res.Code != 128 {
		t.Errorf("git rev-parse --show-toplevel in a clone without its .git = %+v, want 128", res)
	}
}
