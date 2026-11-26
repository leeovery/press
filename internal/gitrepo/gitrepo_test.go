package gitrepo_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
	// tagged is the commit v1.2.3 names.
	tagged = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	// blob is a file's object name, as git's verify gives it.
	blob = "1111111111111111111111111111111111111111"
)

func ok(stdout string) runner.Result { return runner.Result{Stdout: stdout} }

func code(n int, stderr string) runner.Result { return runner.Result{Code: n, Stderr: stderr} }

func git(args ...string) []string { return append([]string{"git"}, args...) }

// shows are the commands Show runs of path at ref, which names the commit
// sha, holding text.
func shows(ref, sha, path, text string) []runnertest.Answer {
	return []runnertest.Answer{
		{Argv: git("rev-parse", "-q", "--verify", ref+"^{commit}"), Result: ok(sha + "\n")},
		{Argv: git("rev-parse", "-q", "--verify", sha+":"+path), Result: ok(blob + "\n")},
		{Argv: git("show", sha+":"+path), Result: ok(text)},
	}
}

// lacks are the commands Show runs of path at ref, which names the commit
// sha, not holding it: git's quiet verify exits 1, saying nothing.
func lacks(ref, sha, path string) []runnertest.Answer {
	return []runnertest.Answer{
		{Argv: git("rev-parse", "-q", "--verify", ref+"^{commit}"), Result: ok(sha + "\n")},
		{Argv: git("rev-parse", "-q", "--verify", sha+":"+path), Result: code(1, "")},
	}
}

// inTheCLocale fails t unless each command fake ran is git in the C
// locale, so its words are English whatever the user's language.
func inTheCLocale(t *testing.T, fake *runnertest.Fake) {
	t.Helper()
	for _, c := range fake.Ran() {
		if c.Name != "git" || !slices.Equal(c.Env, []string{"LC_ALL=C"}) {
			t.Errorf("ran %s with the environment %q, want git with LC_ALL=C alone", c, c.Env)
		}
	}
}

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
	inTheCLocale(t, fake)
}

func TestFind_AFolderInNoCheckoutIsNoneFound(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stderr string
	}{
		{name: "no repository", stderr: "fatal: not a git repository (or any of the parent directories): .git"},
		{name: "a repository's .git, or a bare one", stderr: "fatal: this operation must be run in a work tree"},
		{name: "a warning first", stderr: "warning: unable to access '/Users/someone/.config/git/attributes': Permission denied\nfatal: not a git repository (or any of the parent directories): .git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, runnertest.Answer{Argv: git("rev-parse", "--show-toplevel"), Result: code(128, tt.stderr+"\n")})

			repo, found, err := gitrepo.Find(t.Context(), fake, "/tmp")

			if err != nil || found || repo != nil {
				t.Errorf("Find() with git saying %q = %+v, %v, %v, want none, and no error", tt.stderr, repo, found, err)
			}
		})
	}
}

func TestFind_NoGitIsNoneFound(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: git("rev-parse", "--show-toplevel"), Result: code(runner.CodeNotFound, "git: executable file not found in $PATH")})

	repo, found, err := gitrepo.Find(t.Context(), fake, "/tmp")

	if err != nil || found || repo != nil {
		t.Errorf("Find() with no git = %+v, %v, %v, want none, and no error: press check says git is missing", repo, found, err)
	}
}

func TestFind_GitFailingAnyOtherWayFails(t *testing.T) {
	t.Parallel()
	said := "fatal: detected dubious ownership in repository at '/Users/someone/Code/kit'"
	fake := runnertest.New(t, runnertest.Answer{Argv: git("rev-parse", "--show-toplevel"), Result: code(128, said)})

	repo, found, err := gitrepo.Find(t.Context(), fake, root)

	want := "git can't say which repository " + root + " is in: " + said
	if _, isFailure := errors.AsType[*failure.Error](err); !isFailure || err.Error() != want || found || repo != nil {
		t.Errorf("Find() in a repository git won't trust = %+v, %v, %v, want the failure %q", repo, found, err, want)
	}
}

func TestRepo_EachCommandsArgv(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		script []runnertest.Answer
		run    func(*gitrepo.Repo) (any, error)
		want   any
	}{
		{
			name:   "show",
			script: shows("v1.2.3", tagged, ".press.toml", "name = \"kit\"\n"),
			run: func(g *gitrepo.Repo) (any, error) {
				text, found, err := g.Show(t.Context(), "v1.2.3", ".press.toml")
				return [2]any{text, found}, err
			},
			want: [2]any{"name = \"kit\"\n", true},
		},
		{
			name:   "show, where the ref lacks the path",
			script: lacks("v1.2.3", tagged, ".mint.toml"),
			run: func(g *gitrepo.Repo) (any, error) {
				text, found, err := g.Show(t.Context(), "v1.2.3", ".mint.toml")
				return [2]any{text, found}, err
			},
			want: [2]any{"", false},
		},
		{
			name:   "show, of a name not in ASCII",
			script: shows("v1.2.3", tagged, "Résumé/café.txt", "crème\n"),
			run: func(g *gitrepo.Repo) (any, error) {
				text, found, err := g.Show(t.Context(), "v1.2.3", "Résumé/café.txt")
				return [2]any{text, found}, err
			},
			want: [2]any{"crème\n", true},
		},
		{
			name:   "commit",
			script: []runnertest.Answer{{Argv: git("rev-parse", "-q", "--verify", "v1.2.3^{commit}"), Result: ok(commit + "\n")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Commit(t.Context(), "v1.2.3") },
			want:   commit,
		},
		{
			name:   "head",
			script: []runnertest.Answer{{Argv: git("rev-parse", "HEAD"), Result: ok(commit + "\n")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Head(t.Context()) },
			want:   commit,
		},
		{
			name:   "clean",
			script: []runnertest.Answer{{Argv: git("status", "--porcelain", "--untracked-files=no"), Result: ok("")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Clean(t.Context()) },
			want:   true,
		},
		{
			name:   "changed",
			script: []runnertest.Answer{{Argv: git("status", "--porcelain", "--untracked-files=no"), Result: ok(" M main.go\n")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Clean(t.Context()) },
			want:   false,
		},
		{
			name:   "tagged",
			script: []runnertest.Answer{{Argv: git("rev-parse", "-q", "--verify", "refs/tags/v1.2.3"), Result: ok(commit + "\n")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tagged(t.Context(), "v1.2.3") },
			want:   true,
		},
		{
			name:   "not tagged",
			script: []runnertest.Answer{{Argv: git("rev-parse", "-q", "--verify", "refs/tags/v1.2.3"), Result: code(1, "")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tagged(t.Context(), "v1.2.3") },
			want:   false,
		},
		{
			name:   "an ancestor",
			script: []runnertest.Answer{{Argv: git("merge-base", "--is-ancestor", commit, "v1.2.3"), Result: ok("")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.IsAncestor(t.Context(), commit, "v1.2.3") },
			want:   true,
		},
		{
			name:   "not an ancestor",
			script: []runnertest.Answer{{Argv: git("merge-base", "--is-ancestor", commit, "v1.2.3"), Result: code(1, "")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.IsAncestor(t.Context(), commit, "v1.2.3") },
			want:   false,
		},
		{
			name:   "a commit this clone doesn't have",
			script: []runnertest.Answer{{Argv: git("merge-base", "--is-ancestor", commit, "v1.2.3"), Result: code(128, "fatal: Not a valid commit name "+commit)}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.IsAncestor(t.Context(), commit, "v1.2.3") },
			want:   false,
		},
		{
			name:   "tracked at a commit",
			script: []runnertest.Answer{{Argv: git("ls-tree", commit, "--", "Config"), Result: ok("040000 tree 1111111111111111111111111111111111111111\tConfig\n")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.TracksAt(t.Context(), commit, "Config") },
			want:   true,
		},
		{
			name:   "untracked at a commit",
			script: []runnertest.Answer{{Argv: git("ls-tree", commit, "--", "Config/Local.xcconfig"), Result: ok("")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.TracksAt(t.Context(), commit, "Config/Local.xcconfig") },
			want:   false,
		},
		{
			name:   "changed beyond",
			script: []runnertest.Answer{{Argv: git("diff", "--name-only", "-z", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md"), Result: ok("main.go\x00go.mod\x00")}},
			run: func(g *gitrepo.Repo) (any, error) {
				return g.ChangedBeyond(t.Context(), commit, "v1.2.3", []string{"CHANGELOG.md"})
			},
			want: []string{"main.go", "go.mod"},
		},
		{
			name:   "changed beyond, a name not in ASCII",
			script: []runnertest.Answer{{Argv: git("diff", "--name-only", "-z", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md"), Result: ok("Résumé/café.txt\x00")}},
			run: func(g *gitrepo.Repo) (any, error) {
				return g.ChangedBeyond(t.Context(), commit, "v1.2.3", []string{"CHANGELOG.md"})
			},
			want: []string{"Résumé/café.txt"},
		},
		{
			name:   "changed beyond, a name with a space first",
			script: []runnertest.Answer{{Argv: git("diff", "--name-only", "-z", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md"), Result: ok(" notes.md\x00main.go\x00")}},
			run: func(g *gitrepo.Repo) (any, error) {
				return g.ChangedBeyond(t.Context(), commit, "v1.2.3", []string{"CHANGELOG.md"})
			},
			want: []string{" notes.md", "main.go"},
		},
		{
			name:   "a worktree added",
			script: []runnertest.Answer{{Argv: git("worktree", "add", "--quiet", "--detach", "/cache/kit/work/tree", commit), Result: ok("")}},
			run: func(g *gitrepo.Repo) (any, error) {
				return nil, g.WorktreeAdd(t.Context(), "/cache/kit/work/tree", commit)
			},
		},
		{
			name:   "tracked",
			script: []runnertest.Answer{{Argv: git("ls-files", "--error-unmatch", "--", "Config/Local.xcconfig"), Result: ok("Config/Local.xcconfig\n")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tracked(t.Context(), "Config/Local.xcconfig") },
			want:   true,
		},
		{
			name:   "untracked",
			script: []runnertest.Answer{{Argv: git("ls-files", "--error-unmatch", "--", "Config/Local.xcconfig"), Result: code(1, "error: pathspec 'Config/Local.xcconfig' did not match any file(s) known to git")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Tracked(t.Context(), "Config/Local.xcconfig") },
			want:   false,
		},
		{
			name:   "ignored",
			script: []runnertest.Answer{{Argv: git("check-ignore", "-q", "--", "Config/Local.xcconfig"), Result: ok("")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Ignored(t.Context(), "Config/Local.xcconfig") },
			want:   true,
		},
		{
			name:   "not ignored",
			script: []runnertest.Answer{{Argv: git("check-ignore", "-q", "--", "Config/Local.xcconfig"), Result: code(1, "")}},
			run:    func(g *gitrepo.Repo) (any, error) { return g.Ignored(t.Context(), "Config/Local.xcconfig") },
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.script...)

			got, err := tt.run(gitrepo.New(fake, root))

			if err != nil {
				t.Fatalf("%s error = %v", tt.name, err)
			}
			if !equal(got, tt.want) {
				t.Errorf("%s = %#v, want %#v", tt.name, got, tt.want)
			}
			for _, c := range fake.Ran() {
				if c.Dir != root {
					t.Errorf("%s ran git in %s, want the repository's root", tt.name, c.Dir)
				}
			}
			inTheCLocale(t, fake)
		})
	}
}

func TestRepo_WorktreeRemoveRemovesTheOneWorktreeByItsPath(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: git("worktree", "remove", "-f", "-f", "/cache/kit/work/tree"), Result: ok("")})

	err := gitrepo.New(fake, root).WorktreeRemove(t.Context(), "/cache/kit/work/tree")

	if ran := fake.Ran(); err != nil || len(ran) != 1 {
		t.Errorf("WorktreeRemove() = %v, running %v, want git worktree remove alone, and no prune", err, ran)
	}
}

func TestRepo_WorktreeRemoveForgetsItsOwnFolderGoneAndNoUsersWorktree(t *testing.T) {
	t.Parallel()
	common := t.TempDir()
	tree := filepath.Join(t.TempDir(), "kit", "work", "tree")
	writeNote(t, common, "tree", tree+"/.git\n")
	writeNote(t, common, "unmounted", "/Volumes/Projects/kit-feature/.git\n")
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("worktree", "remove", "-f", "-f", tree), Result: code(128, "fatal: validation failed, cannot remove working tree: '"+tree+"' does not exist")},
		runnertest.Answer{Argv: git("rev-parse", "--path-format=absolute", "--git-common-dir"), Result: ok(common + "\n")},
	)

	err := gitrepo.New(fake, root).WorktreeRemove(t.Context(), tree)

	if err != nil {
		t.Fatalf("WorktreeRemove() of a worktree whose folder has gone = %v", err)
	}
	if _, err := os.Stat(filepath.Join(common, "worktrees", "tree")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("WorktreeRemove() left git's note of %s, its folder gone: %v", tree, err)
	}
	if _, err := os.Stat(filepath.Join(common, "worktrees", "unmounted", "gitdir")); err != nil {
		t.Errorf("WorktreeRemove() of press's worktree forgot a worktree of the user's whose folder is missing: %v", err)
	}
	for _, c := range fake.Ran() {
		if slices.Contains(c.Args, "prune") {
			t.Errorf("WorktreeRemove() ran %v, which forgets every worktree whose folder is missing", c)
		}
	}
}

func TestRepo_WorktreeRemoveLeavesAFolderGitNeverMade(t *testing.T) {
	t.Parallel()
	common := t.TempDir()
	writeNote(t, common, "feature", "/Users/someone/Code/kit-feature/.git\n")
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("worktree", "remove", "-f", "-f", "/cache/kit/work/tree"), Result: code(128, "fatal: '/cache/kit/work/tree' is not a working tree")},
		runnertest.Answer{Argv: git("rev-parse", "--path-format=absolute", "--git-common-dir"), Result: ok(common + "\n")},
	)

	err := gitrepo.New(fake, root).WorktreeRemove(t.Context(), "/cache/kit/work/tree")

	if err != nil {
		t.Errorf("WorktreeRemove() of a folder git never made = %v, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(common, "worktrees", "feature", "gitdir")); err != nil {
		t.Errorf("WorktreeRemove() of a folder git never made forgot another worktree: %v", err)
	}
}

func TestRepo_WorktreeRemoveForgetsANoteNamingTheFolderItsLinksResolved(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// under is the worktree's path in the cache, a link to another
		// folder, where nothing of it is left.
		under string
	}{
		{name: "the folder holding it there", under: "tree"},
		{name: "the work folder holding it gone too", under: "kit/work/tree"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			common, real := t.TempDir(), t.TempDir()
			linked := filepath.Join(t.TempDir(), "cache")
			if err := os.Symlink(real, linked); err != nil {
				t.Fatal(err)
			}
			resolved, err := filepath.EvalSymlinks(real)
			if err != nil {
				t.Fatal(err)
			}
			tree := filepath.Join(linked, tt.under)
			writeNote(t, common, "tree", filepath.Join(resolved, tt.under, ".git")+"\n")
			fake := runnertest.New(t,
				runnertest.Answer{Argv: git("worktree", "remove", "-f", "-f", tree), Result: code(128, "fatal: '"+tree+"' does not exist")},
				runnertest.Answer{Argv: git("rev-parse", "--path-format=absolute", "--git-common-dir"), Result: ok(common + "\n")},
			)

			if err := gitrepo.New(fake, root).WorktreeRemove(t.Context(), tree); err != nil {
				t.Fatalf("WorktreeRemove() = %v", err)
			}

			if _, err := os.Stat(filepath.Join(common, "worktrees", "tree")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("WorktreeRemove(%s) left the note naming it as git writes it, %s: %v", tree, filepath.Join(resolved, tt.under), err)
			}
		})
	}
}

func TestRepo_WorktreeRemoveForgetsANoteNamingItsFolderRelatively(t *testing.T) {
	t.Parallel()
	common, cache := t.TempDir(), t.TempDir()
	tree := filepath.Join(cache, "kit", "work", "tree")
	// As git writes a gitdir under worktree.useRelativePaths: from its note's
	// folder.
	relative := func(path string) string {
		rel, err := filepath.Rel(filepath.Join(common, "worktrees", "x"), path)
		if err != nil {
			t.Fatal(err)
		}
		return rel + "\n"
	}
	writeNote(t, common, "tree", relative(filepath.Join(tree, ".git")))
	writeNote(t, common, "feature", relative(filepath.Join(cache, "kit-feature", ".git")))
	fake := runnertest.New(t,
		runnertest.Answer{Argv: git("worktree", "remove", "-f", "-f", tree), Result: code(128, "fatal: '"+tree+"' does not exist")},
		runnertest.Answer{Argv: git("rev-parse", "--path-format=absolute", "--git-common-dir"), Result: ok(common + "\n")},
	)

	if err := gitrepo.New(fake, root).WorktreeRemove(t.Context(), tree); err != nil {
		t.Fatalf("WorktreeRemove() = %v", err)
	}

	if _, err := os.Stat(filepath.Join(common, "worktrees", "tree")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("WorktreeRemove(%s) left the note naming it from the note's folder: %v", tree, err)
	}
	if _, err := os.Stat(filepath.Join(common, "worktrees", "feature", "gitdir")); err != nil {
		t.Errorf("WorktreeRemove(%s) forgot another worktree, its note naming it from the note's folder too: %v", tree, err)
	}
}

// writeNote writes git's note of a worktree, named name, in the common git
// folder common, its gitdir holding gitdir.
func writeNote(t *testing.T, common, name, gitdir string) {
	t.Helper()
	dir := filepath.Join(common, "worktrees", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gitdir"), []byte(gitdir), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRepo_ShowReadsTheRefAsItsCommitFirst(t *testing.T) {
	t.Parallel()
	script := shows("v1", tagged, ".press.toml", "name = \"kit\"\n")
	// A branch of the tag's name: git warns, and the commit's name ends it.
	script[0].Result.Stderr = "warning: refname 'v1' is ambiguous.\n"
	fake := runnertest.New(t, script...)

	text, found, err := gitrepo.New(fake, root).Show(t.Context(), "v1", ".press.toml")

	if text != "name = \"kit\"\n" || !found || err != nil {
		t.Errorf("Show() of a ref git calls ambiguous = %q, %v, %v, want .press.toml at the commit it names", text, found, err)
	}
}

func TestRepo_ShowFailsWhereGitFailsAnyOtherWay(t *testing.T) {
	t.Parallel()
	verify := git("rev-parse", "-q", "--verify", "v9.9.9^{commit}")
	held := git("rev-parse", "-q", "--verify", tagged+":.press.toml")
	tests := []struct {
		name   string
		script []runnertest.Answer
		want   string
	}{
		{
			name:   "a ref naming nothing",
			script: []runnertest.Answer{{Argv: verify, Result: code(1, "")}},
			want:   "git can't show .press.toml at v9.9.9: v9.9.9 names no commit",
		},
		{
			name:   "git failing to read the ref",
			script: []runnertest.Answer{{Argv: verify, Result: code(128, "fatal: not a git repository (or any of the parent directories): .git")}},
			want:   "git can't show .press.toml at v9.9.9: fatal: not a git repository (or any of the parent directories): .git",
		},
		{
			name:   "git failing to look for the path",
			script: []runnertest.Answer{{Argv: verify, Result: ok(tagged + "\n")}, {Argv: held, Result: code(128, "fatal: bad object")}},
			want:   "git can't show .press.toml at v9.9.9: fatal: bad object",
		},
		{
			name: "git failing to show the file",
			script: []runnertest.Answer{
				{Argv: verify, Result: ok(tagged + "\n")},
				{Argv: held, Result: ok(blob + "\n")},
				{Argv: git("show", tagged+":.press.toml"), Result: code(128, "")},
			},
			want: "git can't show .press.toml at v9.9.9",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.script...)

			text, found, err := gitrepo.New(fake, root).Show(t.Context(), "v9.9.9", ".press.toml")

			if _, isFailure := errors.AsType[*failure.Error](err); text != "" || found || !isFailure || err.Error() != tt.want {
				t.Errorf("Show() with %s = %q, %v, %v, want the failure %q", tt.name, text, found, err, tt.want)
			}
		})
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
			name:   "a commit git can't say",
			answer: runnertest.Answer{Argv: git("rev-parse", "-q", "--verify", "HEAD^{commit}"), Result: code(128, "fatal: not a git repository (or any of the parent directories): .git")},
			run:    func(g *gitrepo.Repo) error { _, err := g.Commit(t.Context(), "HEAD"); return err },
			want:   "git can't say which commit HEAD names: fatal: not a git repository (or any of the parent directories): .git",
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
	fake := runnertest.New(t, slices.Concat(
		lacks("v1.2.3", tagged, ".mint.toml"),
		[]runnertest.Answer{{Argv: git("diff", "--name-only", "-z", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml"), Result: ok("")}},
	)...)

	why, err := gitrepo.BookkeepingOnly(t.Context(), gitrepo.New(fake, root), commit, "v1.2.3")

	if err != nil || why != "" {
		t.Errorf("BookkeepingOnly() = %q, %v, want nothing beyond the bookkeeping", why, err)
	}
}

func TestBookkeepingOnly_SaysWhatElseChanged(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, slices.Concat(
		shows("v1.2.3", tagged, ".mint.toml", "diff_exclude = ['go.sum']\n"),
		[]runnertest.Answer{{Argv: git("diff", "--name-only", "-z", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml"), Result: ok("main.go\x00")}},
	)...)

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
			fake := runnertest.New(t, slices.Concat(
				shows("v1.2.3", tagged, ".mint.toml", mint),
				[]runnertest.Answer{{Argv: git("diff", "--name-only", "-z", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml", ":(top,exclude)plugin.json"), Result: ok("")}},
				shows(commit, commit, "plugin.json", before),
				shows("v1.2.3", tagged, "plugin.json", tt.atTag),
			)...)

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
	fake := runnertest.New(t, slices.Concat(
		shows("v1.2.3", tagged, ".mint.toml", mint),
		[]runnertest.Answer{{Argv: git("diff", "--name-only", "-z", commit, "v1.2.3", "--", ".", ":(top,exclude)CHANGELOG.md", ":(top,exclude).mint.toml", ":(top,exclude)VERSION"), Result: ok("")}},
		lacks(commit, commit, "VERSION"),
		shows("v1.2.3", tagged, "VERSION", "1.2.3\n"),
	)...)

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
