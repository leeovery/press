package gitrepo_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

const (
	root   = "/Users/someone/Code/kit"
	commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func ok(stdout string) runner.Result { return runner.Result{Stdout: stdout} }

func code(n int, stderr string) runner.Result { return runner.Result{Code: n, Stderr: stderr} }

func git(args ...string) []string { return append([]string{"git"}, args...) }

func TestFind_TheRepositoryTheFolderIsIn(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: git("rev-parse", "--show-toplevel"), Result: ok(root + "\n")})

	repo, found, err := gitrepo.Find(t.Context(), fake, root+"/cmd")

	if err != nil || !found || repo.Root != root {
		t.Fatalf("Find() = %+v, %v, %v, want %s", repo, found, err, root)
	}
	if dir := fake.Ran()[0].Dir; dir != root+"/cmd" {
		t.Errorf("Find() ran git in %s, want the folder given", dir)
	}
}

func TestFind_NoRepositoryIsNoneFound(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: git("rev-parse", "--show-toplevel"), Result: code(128, "fatal: not a git repository")})

	repo, found, err := gitrepo.Find(t.Context(), fake, "/tmp")

	if err != nil || found || repo != nil {
		t.Errorf("Find() outside a repository = %+v, %v, %v, want none, and no error", repo, found, err)
	}
}

func TestRepo_EachCommandsArgv(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		answer runnertest.Answer
		run    func(*gitrepo.Repo) (any, error)
		want   any
	}{
		{
			name:   "show",
			answer: runnertest.Answer{Argv: git("show", "v1.2.3:.press.toml"), Result: ok("name = \"kit\"\n")},
			run: func(g *gitrepo.Repo) (any, error) {
				text, found, err := g.Show(t.Context(), "v1.2.3", ".press.toml")
				return [2]any{text, found}, err
			},
			want: [2]any{"name = \"kit\"\n", true},
		},
		{
			name:   "show, where the ref lacks the path",
			answer: runnertest.Answer{Argv: git("show", "v1.2.3:.mint.toml"), Result: code(128, "fatal: path '.mint.toml' does not exist in 'v1.2.3'")},
			run: func(g *gitrepo.Repo) (any, error) {
				text, found, err := g.Show(t.Context(), "v1.2.3", ".mint.toml")
				return [2]any{text, found}, err
			},
			want: [2]any{"", false},
		},
		{
			name:   "commit",
			answer: runnertest.Answer{Argv: git("rev-parse", "-q", "--verify", "v1.2.3^{commit}"), Result: ok(commit + "\n")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Commit(t.Context(), "v1.2.3") },
			want:   commit,
		},
		{
			name:   "head",
			answer: runnertest.Answer{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Head(t.Context()) },
			want:   commit,
		},
		{
			name:   "clean",
			answer: runnertest.Answer{Argv: git("status", "--porcelain", "--untracked-files=no"), Result: ok("")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Clean(t.Context()) },
			want:   true,
		},
		{
			name:   "changed",
			answer: runnertest.Answer{Argv: git("status", "--porcelain", "--untracked-files=no"), Result: ok(" M main.go\n")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Clean(t.Context()) },
			want:   false,
		},
		{
			name:   "tagged",
			answer: runnertest.Answer{Argv: git("rev-parse", "-q", "--verify", "refs/tags/v1.2.3"), Result: ok(commit + "\n")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tagged(t.Context(), "v1.2.3") },
			want:   true,
		},
		{
			name:   "not tagged",
			answer: runnertest.Answer{Argv: git("rev-parse", "-q", "--verify", "refs/tags/v1.2.3"), Result: code(1, "")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tagged(t.Context(), "v1.2.3") },
			want:   false,
		},
		{
			name:   "an ancestor",
			answer: runnertest.Answer{Argv: git("merge-base", "--is-ancestor", commit, "v1.2.3"), Result: ok("")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.IsAncestor(t.Context(), commit, "v1.2.3") },
			want:   true,
		},
		{
			name:   "not an ancestor",
			answer: runnertest.Answer{Argv: git("merge-base", "--is-ancestor", commit, "v1.2.3"), Result: code(1, "")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.IsAncestor(t.Context(), commit, "v1.2.3") },
			want:   false,
		},
		{
			name:   "a commit this clone doesn't have",
			answer: runnertest.Answer{Argv: git("merge-base", "--is-ancestor", commit, "v1.2.3"), Result: code(128, "fatal: Not a valid commit name "+commit)},
			run:    func(g *gitrepo.Repo) (any, error) { return g.IsAncestor(t.Context(), commit, "v1.2.3") },
			want:   false,
		},
		{
			name:   "tracked at a commit",
			answer: runnertest.Answer{Argv: git("ls-tree", commit, "--", "Config"), Result: ok("040000 tree 1111111111111111111111111111111111111111\tConfig\n")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.TracksAt(t.Context(), commit, "Config") },
			want:   true,
		},
		{
			name:   "untracked at a commit",
			answer: runnertest.Answer{Argv: git("ls-tree", commit, "--", "Config/Local.xcconfig"), Result: ok("")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.TracksAt(t.Context(), commit, "Config/Local.xcconfig") },
			want:   false,
		},
		{
			name:   "changed beyond",
			answer: runnertest.Answer{Argv: git("diff", "--name-only", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md"), Result: ok("main.go\ngo.mod\n")},
			run: func(g *gitrepo.Repo) (any, error) {
				return g.ChangedBeyond(t.Context(), commit, "v1.2.3", []string{"CHANGELOG.md"})
			},
			want: []string{"main.go", "go.mod"},
		},
		{
			name:   "a worktree added",
			answer: runnertest.Answer{Argv: git("worktree", "add", "--quiet", "--detach", "/cache/kit/work/tree", commit), Result: ok("")},
			run: func(g *gitrepo.Repo) (any, error) {
				return nil, g.WorktreeAdd(t.Context(), "/cache/kit/work/tree", commit)
			},
		},
		{
			name:   "tracked",
			answer: runnertest.Answer{Argv: git("ls-files", "--error-unmatch", "--", "Config/Local.xcconfig"), Result: ok("Config/Local.xcconfig\n")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tracked(t.Context(), "Config/Local.xcconfig") },
			want:   true,
		},
		{
			name:   "untracked",
			answer: runnertest.Answer{Argv: git("ls-files", "--error-unmatch", "--", "Config/Local.xcconfig"), Result: code(1, "error: pathspec 'Config/Local.xcconfig' did not match any file(s) known to git")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tracked(t.Context(), "Config/Local.xcconfig") },
			want:   false,
		},
		{
			name:   "ignored",
			answer: runnertest.Answer{Argv: git("check-ignore", "-q", "--", "Config/Local.xcconfig"), Result: ok("")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Ignored(t.Context(), "Config/Local.xcconfig") },
			want:   true,
		},
		{
			name:   "not ignored",
			answer: runnertest.Answer{Argv: git("check-ignore", "-q", "--", "Config/Local.xcconfig"), Result: code(1, "")},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Ignored(t.Context(), "Config/Local.xcconfig") },
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.answer)

			got, err := tt.run(gitrepo.New(fake, root))

			if err != nil {
				t.Fatalf("%s error = %v", tt.name, err)
			}
			if !equal(got, tt.want) {
				t.Errorf("%s = %#v, want %#v", tt.name, got, tt.want)
			}
			if dir := fake.Ran()[0].Dir; dir != root {
				t.Errorf("%s ran git in %s, want the repository's root", tt.name, dir)
			}
		})
	}
}

func TestRepo_WorktreeRemoveForcesAndPrunes(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("worktree", "remove", "-f", "-f", "/cache/kit/work/tree"), Result: code(128, "fatal: '/cache/kit/work/tree' is not a working tree")},
		runnertest.Answer{Argv: git("worktree", "prune"), Result: ok("")},
	)

	if err := gitrepo.New(fake, root).WorktreeRemove(t.Context(), "/cache/kit/work/tree"); err != nil {
		t.Errorf("WorktreeRemove() of a folder git never made = %v, want nil", err)
	}
}

func TestRepo_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		answer runnertest.Answer
		run    func(*gitrepo.Repo) error
		want   string
	}{
		{
			name:   "a ref naming no commit",
			answer: runnertest.Answer{Argv: git("rev-parse", "-q", "--verify", "v9.9.9^{commit}"), Result: code(1, "")},
			run:    func(g *gitrepo.Repo) error { _, err := g.Commit(t.Context(), "v9.9.9"); return err },
			want:   "v9.9.9 names no commit to build",
		},
		{
			name:   "a worktree git can't make",
			answer: runnertest.Answer{Argv: git("worktree", "add", "--quiet", "--detach", "/cache/kit/work/tree", commit), Result: code(128, "fatal: '/cache/kit/work/tree' already exists")},
			run:    func(g *gitrepo.Repo) error { return g.WorktreeAdd(t.Context(), "/cache/kit/work/tree", commit) },
			want:   "git couldn't make a worktree of " + commit + ": fatal: '/cache/kit/work/tree' already exists",
		},
		{
			name:   "an ignore git can't read",
			answer: runnertest.Answer{Argv: git("check-ignore", "-q", "--", "x"), Result: code(128, "fatal: not a git repository")},
			run:    func(g *gitrepo.Repo) error { _, err := g.Ignored(t.Context(), "x"); return err },
			want:   "git can't say whether it ignores x: fatal: not a git repository",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.answer)

			err := tt.run(gitrepo.New(fake, root))

			if _, isFailure := errors.AsType[*failure.Error](err); !isFailure || err.Error() != tt.want {
				t.Errorf("%s = %v, want the failure %q", tt.name, err, tt.want)
			}
		})
	}
}

func TestBookkeepingOnly_LeavesMintsBookkeepingOut(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("show", "v1.2.3:.mint.toml"), Result: code(128, "fatal: path '.mint.toml' does not exist in 'v1.2.3'")},
		runnertest.Answer{Argv: git("diff", "--name-only", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml"), Result: ok("")},
	)

	why, err := gitrepo.BookkeepingOnly(t.Context(), gitrepo.New(fake, root), commit, "v1.2.3")

	if err != nil || why != "" {
		t.Errorf("BookkeepingOnly() = %q, %v, want nothing beyond the bookkeeping", why, err)
	}
}

func TestBookkeepingOnly_SaysWhatElseChanged(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("show", "v1.2.3:.mint.toml"), Result: ok("diff_exclude = ['go.sum']\n")},
		runnertest.Answer{Argv: git("diff", "--name-only", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml"), Result: ok("main.go\n")},
	)

	why, err := gitrepo.BookkeepingOnly(t.Context(), gitrepo.New(fake, root), commit, "v1.2.3")

	if want := "changes more than mint's bookkeeping:\nmain.go"; err != nil || why != want {
		t.Errorf("BookkeepingOnly() = %q, %v, want %q", why, err, want)
	}
}

func TestBookkeepingOnly_TheVersionFileOnItsVersionLineAlone(t *testing.T) {
	t.Parallel()
	mint := "[release]\nversion_file = 'plugin.json'\nversion_pattern = '\"version\": \"{version}\"'\n"
	before := "{\n  \"name\": \"x\",\n  \"version\": \"1.2.2\"\n}\n"
	tests := []struct {
		name  string
		atTag string
		want  string
	}{
		{name: "the version alone", atTag: "{\n  \"name\": \"x\",\n  \"version\": \"1.2.3\"\n}\n"},
		{name: "more", atTag: "{\n  \"name\": \"y\",\n  \"version\": \"1.2.3\"\n}\n", want: "changes plugin.json beyond its version line"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t,
				runnertest.Answer{Argv: git("show", "v1.2.3:.mint.toml"), Result: ok(mint)},
				runnertest.Answer{Argv: git("diff", "--name-only", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml", ":(top,exclude)plugin.json"), Result: ok("")},
				runnertest.Answer{Argv: git("show", commit+":plugin.json"), Result: ok(before)},
				runnertest.Answer{Argv: git("show", "v1.2.3:plugin.json"), Result: ok(tt.atTag)},
			)

			why, err := gitrepo.BookkeepingOnly(t.Context(), gitrepo.New(fake, root), commit, "v1.2.3")

			if err != nil || why != tt.want {
				t.Errorf("BookkeepingOnly() = %q, %v, want %q", why, err, tt.want)
			}
		})
	}
}

func TestBookkeepingOnly_AVersionFileOnlyOneSideHolds(t *testing.T) {
	t.Parallel()
	mint := "[release]\nversion_file = 'VERSION'\nversion_pattern = '{version}'\n"
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("show", "v1.2.3:.mint.toml"), Result: ok(mint)},
		runnertest.Answer{Argv: git("diff", "--name-only", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml", ":(top,exclude)VERSION"), Result: ok("")},
		runnertest.Answer{Argv: git("show", commit+":VERSION"), Result: code(128, "fatal: path 'VERSION' does not exist")},
		runnertest.Answer{Argv: git("show", "v1.2.3:VERSION"), Result: ok("1.2.3\n")},
	)

	why, err := gitrepo.BookkeepingOnly(t.Context(), gitrepo.New(fake, root), commit, "v1.2.3")

	if want := "changes VERSION beyond its version line"; err != nil || why != want {
		t.Errorf("BookkeepingOnly() = %q, %v, want %q", why, err, want)
	}
}

// equal compares what a row's act gave with its want: a list by its items.
func equal(got, want any) bool {
	if g, ok := got.([]string); ok {
		w, _ := want.([]string)
		return slices.Equal(g, w)
	}
	return got == want
}
