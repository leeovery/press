package pipeline_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/work"
)

// kitWithIncludes is kit, its worktree given an ignored file and folder from
// the checkout.
var kitWithIncludes = strings.Replace(kit, `name = "kit"`, "name = \"kit\"\nworktree_include = [\"Config/Local.xcconfig\", \"secrets\"]", 1)

// buildable is j ready to build 1.2.3, its tag v1.2.3, from HEAD, with its
// process.
func buildable(t *testing.T, j *job.Job, text string) {
	t.Helper()
	j.Project = load(t, text)
	proc, err := process.Resolve(j.Project, j.Processes)
	if err != nil {
		t.Fatal(err)
	}
	j.Process = proc
	j.Work = work.New(j.Machine.Cache, j.Project.Name)
	j.Version, j.Tag, j.Commit = "1.2.3", version.Tag(j.Project.Tag, "1.2.3"), fakemac.Commit
	j.Repo.LeaveOut(j.Project.Bookkeeping)
}

// withVersionLine is a schema 2 project's config, text, listing VERSION as
// bookkeeping on its version line alone.
func withVersionLine(text string) string {
	return strings.Replace(text, "\n", "\nbookkeeping = [{ path = \"VERSION\", line = \"VERSION = {version}\" }]\n", 1)
}

// changedBeyondItsVersionLine has the checkout's VERSION differ from HEAD's
// on another line than its version line.
func changedBeyondItsVersionLine(r *fakemac.Repo) {
	r.Track("VERSION", "x\nVERSION = 1.2.2\n")
	r.Write("VERSION", "y\nVERSION = 1.2.3\n")
}

// built notes that the build ran, and what it found in the tree.
type built struct {
	ran  bool
	tree map[string]string
}

func (b *built) build(_ context.Context, j *job.Job) error {
	b.ran = true
	b.tree = map[string]string{}
	if !exists(j.Work.Tree) {
		return nil
	}
	return filepath.WalkDir(j.Work.Tree, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(j.Work.Tree, path)
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			b.tree[rel] = "-> " + link
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		b.tree[rel] = info.Mode().Perm().String() + " " + string(data)
		return err
	})
}

func TestTree_CopiesTheDeclaredUntrackedFiles(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kitWithIncludes, nil)
	m.Repo.Track("cmd/kit/main.go", "package main\n")
	m.Repo.Write("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
	m.Repo.Ignore("Config/Local.xcconfig")
	m.Repo.Write("secrets/key.txt", "made-up\n")
	m.Repo.Ignored = append(m.Repo.Ignored, "secrets")
	if err := os.Chmod(filepath.Join(m.Repo.Root, "secrets", "key.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("key.txt", filepath.Join(m.Repo.Root, "secrets", "current")); err != nil {
		t.Fatal(err)
	}
	m.Repo.Write("notes.txt", "not declared\n")
	m.Repo.Ignore("notes.txt")
	buildable(t, j, kitWithIncludes)
	b := &built{}

	if err := pipeline.InTree(b.build)(t.Context(), j); err != nil {
		t.Fatalf("a build in the tree error = %v", err)
	}

	want := map[string]string{
		".press.toml":           "-rw-r--r-- " + kitWithIncludes,
		"cmd/kit/main.go":       "-rw-r--r-- package main\n",
		"Config/Local.xcconfig": "-rw-r--r-- TEAM = ABCDE12345\n",
		"secrets/key.txt":       "-rw------- made-up\n",
		"secrets/current":       "-> key.txt",
	}
	if len(b.tree) != len(want) {
		t.Errorf("the build found %q in the tree, want %q", b.tree, want)
	}
	for path, w := range want {
		if b.tree[path] != w {
			t.Errorf("the tree's %s = %q, want %q", path, b.tree[path], w)
		}
	}
	state, err := j.Work.Load()
	if err != nil {
		t.Fatal(err)
	}
	wantSums := map[string]string{"Config/Local.xcconfig": sum("TEAM = ABCDE12345\n"), "secrets/key.txt": sum("made-up\n")}
	if !maps.Equal(state.Included, wantSums) {
		t.Errorf("the state holds the sums %q, want each file copied's, %q", state.Included, wantSums)
	}
	if state.Version != "1.2.3" || state.Commit != fakemac.Commit || state.Ref != "HEAD" || !state.Head {
		t.Errorf("the state = %+v, want 1.2.3 of HEAD, %s", state, fakemac.Commit)
	}
}

func TestTree_RefusesAnIncludeTheBuildCantHave(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		arrange  func(r *fakemac.Repo)
		wantWhat string
		wantFix  string
	}{
		{
			name: "missing",
			arrange: func(r *fakemac.Repo) {
				r.Write("secrets/key.txt", "x\n")
				r.Ignore("secrets/key.txt")
			},
			wantWhat: "worktree_include lists Config/Local.xcconfig, which isn't in the checkout",
			wantFix:  "the build copies it from the checkout into the worktree, so put it there",
		},
		{
			name: "tracked",
			arrange: func(r *fakemac.Repo) {
				r.Track("Config/Local.xcconfig", "x\n")
				r.Ignored = append(r.Ignored, "Config/Local.xcconfig")
			},
			wantWhat: "worktree_include lists Config/Local.xcconfig, which git tracks",
			wantFix:  "a worktree of the commit holds it already, so drop it from worktree_include",
		},
		{
			name:     "not ignored",
			arrange:  func(r *fakemac.Repo) { r.Write("Config/Local.xcconfig", "x\n") },
			wantWhat: "worktree_include lists Config/Local.xcconfig, which git doesn't ignore",
			wantFix:  "add it to .gitignore: go stamps a build beside an untracked file git doesn't ignore as modified",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, kitWithIncludes, nil)
			tt.arrange(m.Repo)
			buildable(t, j, kitWithIncludes)
			earlier := filepath.Join(j.Work.Apps, "kit.app")
			write(t, filepath.Join(earlier, "Contents", "Info.plist"), "{}")
			b := &built{}

			err := pipeline.InTree(b.build)(t.Context(), j)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if b.ran || !exists(earlier) {
				t.Errorf("a refused include ran the build (%v), or cleared an earlier one (%v)", b.ran, !exists(earlier))
			}
		})
	}
}

func TestTree_ARefBuildRefusesAnIncludeTheRefTracks(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kitWithIncludes, nil)
	m.Repo.Write("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
	m.Repo.Write("secrets/key.txt", "made-up\n")
	m.Repo.Ignore("Config/Local.xcconfig", "secrets")
	old := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kitWithIncludes, "secrets/key.txt": "committed\n"})
	m.Repo.Tags["v1.0.0"] = old
	buildable(t, j, kitWithIncludes)
	j.Version, j.Tag, j.Ref, j.Commit = "1.0.0", "", "v1.0.0", old
	b := &built{}

	err := pipeline.InTree(b.build)(t.Context(), j)

	refusedWith(t, err, "worktree_include lists secrets, which v1.0.0 tracks", "a worktree of v1.0.0 holds it already, so drop it from worktree_include")
	if b.ran {
		t.Error("an include the ref tracks ran the build")
	}
}

func TestTree_RefusesALinkThatWouldntResolveInTheWorktree(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, target string
	}{
		{name: "to a file beside the repository, which the checkout finds", target: "../../Local.xcconfig"},
		{name: "to nothing", target: "Missing.xcconfig"},
		{name: "to nothing, absolute", target: "/Users/someone/missing/Local.xcconfig"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, ferry, nil)
			write(t, filepath.Join(filepath.Dir(m.Repo.Root), "Local.xcconfig"), "TEAM = ABCDE12345\n")
			if err := os.MkdirAll(filepath.Join(m.Repo.Root, "Config"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tt.target, filepath.Join(m.Repo.Root, "Config", "Local.xcconfig")); err != nil {
				t.Fatal(err)
			}
			m.Repo.Ignore("Config/Local.xcconfig")
			buildable(t, j, ferry)
			b := &built{}

			err := pipeline.InTree(b.build)(t.Context(), j)

			refusedWith(t, err,
				"worktree_include lists Config/Local.xcconfig, a link to "+tt.target+", which doesn't resolve from the worktree",
				"link to an absolute path, or to a file the worktree holds")
			if b.ran {
				t.Error("a link that wouldn't resolve ran the build")
			}
		})
	}
}

func TestTree_RefusesAFolderHoldingALinkThatWouldntResolveInTheWorktree(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kitWithIncludes, nil)
	m.Repo.Write("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
	m.Repo.Write("notes.txt", "in the checkout alone\n")
	m.Repo.Ignore("Config/Local.xcconfig", "secrets", "notes.txt")
	if err := os.Mkdir(filepath.Join(m.Repo.Root, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../notes.txt", filepath.Join(m.Repo.Root, "secrets", "notes")); err != nil {
		t.Fatal(err)
	}
	buildable(t, j, kitWithIncludes)
	b := &built{}

	err := pipeline.InTree(b.build)(t.Context(), j)

	refusedWith(t, err,
		"worktree_include lists secrets/notes, a link to ../notes.txt, which doesn't resolve from the worktree",
		"link to an absolute path, or to a file the worktree holds")
	if b.ran {
		t.Error("a link that wouldn't resolve ran the build")
	}
}

func TestInclude_WritesNothingOutsideTheTree(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// arrange puts a link in the tree, to outside, where the include
		// would write.
		arrange func(t *testing.T, tree, outside string)
	}{
		{
			name: "a link where the file goes",
			arrange: func(t *testing.T, tree, outside string) {
				t.Helper()
				mkdir(t, filepath.Join(tree, "Config"), 0o755)
				symlink(t, filepath.Join(outside, "Local.xcconfig"), filepath.Join(tree, "Config", "Local.xcconfig"))
			},
		},
		{
			name: "a link where its folder goes",
			arrange: func(t *testing.T, tree, outside string) {
				t.Helper()
				symlink(t, outside, filepath.Join(tree, "Config"))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkout, tree, outside := t.TempDir(), t.TempDir(), t.TempDir()
			write(t, filepath.Join(checkout, "Config", "Local.xcconfig"), "TEAM = ABCDE12345\n")
			write(t, filepath.Join(outside, "Local.xcconfig"), "left alone\n")
			tt.arrange(t, tree, outside)

			_, _ = pipeline.Include(checkout, tree, []string{"Config/Local.xcconfig"})

			if got := read(t, filepath.Join(outside, "Local.xcconfig")); got != "left alone\n" {
				t.Errorf("the file outside the tree = %q, want it left alone", got)
			}
		})
	}
}

func TestInclude_RefusesAPathInsideAFolderTheCommitHoldsAsALink(t *testing.T) {
	t.Parallel()
	checkout, tree := t.TempDir(), t.TempDir()
	write(t, filepath.Join(checkout, "Config", "Local.xcconfig"), "TEAM = ABCDE12345\n")
	write(t, filepath.Join(tree, "Shared", "Local.xcconfig"), "tracked\n")
	symlink(t, "Shared", filepath.Join(tree, "Config"))

	_, err := pipeline.Include(checkout, tree, []string{"Config/Local.xcconfig"})

	refusedWith(t, err,
		"worktree_include lists Config/Local.xcconfig, and the worktree holds Config as a link: copying it would write through the link",
		"drop it from worktree_include, or make Config a folder, not a link")
	if got := read(t, filepath.Join(tree, "Shared", "Local.xcconfig")); got != "tracked\n" {
		t.Errorf("the tracked file the link leads to = %q, want it left alone", got)
	}
}

func TestInclude_RefusesAFolderTheTreeHoldsAsALink(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// arrange lays out the tree, the checkout holding Config/sub/Local.xcconfig.
		arrange func(t *testing.T, tree string)
		link    string
	}{
		{
			name: "the path itself",
			arrange: func(t *testing.T, tree string) {
				t.Helper()
				symlink(t, "Shared", filepath.Join(tree, "Config"))
			},
			link: "Config",
		},
		{
			name: "a folder the walk enters",
			arrange: func(t *testing.T, tree string) {
				t.Helper()
				mkdir(t, filepath.Join(tree, "Config"), 0o755)
				symlink(t, filepath.Join("..", "Shared"), filepath.Join(tree, "Config", "sub"))
			},
			link: "Config/sub",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkout, tree := t.TempDir(), t.TempDir()
			write(t, filepath.Join(checkout, "Config", "sub", "Local.xcconfig"), "TEAM = ABCDE12345\n")
			write(t, filepath.Join(tree, "Shared", "Local.xcconfig"), "tracked\n")
			write(t, filepath.Join(tree, "Shared", "sub", "Local.xcconfig"), "tracked\n")
			tt.arrange(t, tree)

			_, err := pipeline.Include(checkout, tree, []string{"Config"})

			what := "worktree_include lists Config, and the worktree holds " + tt.link + " as a link: copying it would write through the link"
			refusedWith(t, err, what, "drop it from worktree_include, or make "+tt.link+" a folder, not a link")
			if err != nil && err.Error() != what {
				t.Errorf("Include() refused with %q, want press's refusal alone, %q", err, what)
			}
			for _, tracked := range []string{filepath.Join("Shared", "Local.xcconfig"), filepath.Join("Shared", "sub", "Local.xcconfig")} {
				if got := read(t, filepath.Join(tree, tracked)); got != "tracked\n" {
					t.Errorf("%s, which the link leads to = %q, want it left alone", tracked, got)
				}
			}
		})
	}
}

func TestInclude_RefusesAPathInsideALinkAnIncludeBeforeMade(t *testing.T) {
	t.Parallel()
	checkout, tree := t.TempDir(), t.TempDir()
	write(t, filepath.Join(checkout, "Shared", "Local.xcconfig"), "TEAM = ABCDE12345\n")
	mkdir(t, filepath.Join(checkout, "Config"), 0o755)
	symlink(t, filepath.Join("..", "Shared"), filepath.Join(checkout, "Config", "sub"))
	write(t, filepath.Join(tree, "Shared", "Local.xcconfig"), "tracked\n")

	_, err := pipeline.Include(checkout, tree, []string{"Config", "Config/sub/Local.xcconfig"})

	refusedWith(t, err,
		"worktree_include lists Config/sub/Local.xcconfig, and the worktree holds Config/sub as a link: copying it would write through the link",
		"drop it from worktree_include, or make Config/sub a folder, not a link")
	if got := read(t, filepath.Join(tree, "Shared", "Local.xcconfig")); got != "tracked\n" {
		t.Errorf("the tracked file the copied link leads to = %q, want it left alone", got)
	}
}

func TestInclude_CopiesAFolderThatCantBeWritten(t *testing.T) {
	t.Parallel()
	checkout, tree := t.TempDir(), t.TempDir()
	write(t, filepath.Join(checkout, "secrets", "key.txt"), "made-up\n")
	chmod(t, filepath.Join(checkout, "secrets"), 0o555)
	t.Cleanup(func() {
		for _, dir := range []string{checkout, tree} {
			_ = os.Chmod(filepath.Join(dir, "secrets"), 0o755)
		}
	})

	if _, err := pipeline.Include(checkout, tree, []string{"secrets"}); err != nil {
		t.Fatalf("Include(secrets), a folder of mode 0555, error = %v", err)
	}

	info, err := os.Stat(filepath.Join(tree, "secrets"))
	if err != nil || info.Mode().Perm() != 0o555 || read(t, filepath.Join(tree, "secrets", "key.txt")) != "made-up\n" {
		t.Errorf("the tree's secrets = %v, %v, want mode 0555, holding key.txt", info, err)
	}
}

func TestInclude_GivesEachFolderTheCheckoutsMode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		paths []string
	}{
		{name: "a folder in a folder", paths: []string{"Config/keys"}},
		{name: "a folder an include before made", paths: []string{"Config/keys", "Config"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			checkout, tree := t.TempDir(), t.TempDir()
			write(t, filepath.Join(checkout, "Config", "keys", "key.txt"), "made-up\n")
			modes := map[string]os.FileMode{"Config": 0o750, filepath.Join("Config", "keys"): 0o700}
			for dir, mode := range modes {
				chmod(t, filepath.Join(checkout, dir), mode)
			}

			if _, err := pipeline.Include(checkout, tree, tt.paths); err != nil {
				t.Fatalf("Include(%q) error = %v", tt.paths, err)
			}

			for dir, mode := range modes {
				info, err := os.Stat(filepath.Join(tree, dir))
				if err != nil || info.Mode().Perm() != mode {
					t.Errorf("the tree's %s = %v, %v, want mode %v", dir, info, err, mode)
				}
			}
		})
	}
}

func TestTree_RefusesACheckoutTheReleaseToolWouldntTagAsBuilt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		text     string
		arrange  func(r *fakemac.Repo)
		wantWhat string
		wantFix  string
	}{
		{
			name:     "changes",
			text:     kit,
			arrange:  func(r *fakemac.Repo) { r.Dirty = true },
			wantWhat: "the checkout has changes",
			wantFix:  "press builds HEAD, so commit or remove them, or have git ignore them",
		},
		{
			name:     "an untracked file git doesn't ignore",
			text:     kit,
			arrange:  func(r *fakemac.Repo) { r.Write("notes/today.md", "x\n") },
			wantWhat: "the checkout has changes",
			wantFix:  "press builds HEAD, so commit or remove them, or have git ignore them",
		},
		{
			name:     "a version file changed beyond its version line",
			text:     withVersionLine(kit),
			arrange:  changedBeyondItsVersionLine,
			wantWhat: "the checkout has changes: bookkeeping lets VERSION change on its version line alone, and more of it changed",
			wantFix:  "press builds HEAD, so undo or commit that change",
		},
		{
			name: "an App Store project's version file changed beyond its version line",
			text: withVersionLine(ferry),
			arrange: func(r *fakemac.Repo) {
				r.Write("Config/Local.xcconfig", "x\n")
				r.Ignore("Config/Local.xcconfig")
				changedBeyondItsVersionLine(r)
			},
			wantWhat: "the checkout has changes: bookkeeping lets VERSION change on its version line alone, and more of it changed",
			wantFix:  "press archives HEAD, so undo or commit that change",
		},
		{
			name:     "a tag made already",
			text:     kit,
			arrange:  func(r *fakemac.Repo) { r.Tags["v1.2.3"] = fakemac.Commit },
			wantWhat: "v1.2.3 is tagged already, so HEAD isn't what's to be tagged",
			wantFix:  "build the tag: press run prepare 1.2.3 v1.2.3 builds it",
		},
		{
			name:     "a tag of the project's pattern made already",
			text:     withTag(kit, "kit-{version}"),
			arrange:  func(r *fakemac.Repo) { r.Tags["kit-1.2.3"] = fakemac.Commit },
			wantWhat: "kit-1.2.3 is tagged already, so HEAD isn't what's to be tagged",
			wantFix:  "build the tag: press run prepare 1.2.3 kit-1.2.3 builds it",
		},
		{
			name: "an App Store project's tag at another commit",
			text: ferry,
			arrange: func(r *fakemac.Repo) {
				r.Write("Config/Local.xcconfig", "x\n")
				r.Ignore("Config/Local.xcconfig")
				other := strings.Repeat("b", 40)
				r.Commits[other] = map[string]string{}
				r.Tags["v1.2.3"] = other
			},
			wantWhat: "v1.2.3 is tagged already, at another commit than HEAD",
			wantFix:  "check out v1.2.3 to build it again",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, tt.text, nil)
			tt.arrange(m.Repo)
			buildable(t, j, tt.text)
			b := &built{}

			err := pipeline.InTree(b.build)(t.Context(), j)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if b.ran {
				t.Error("a refused checkout ran the build")
			}
		})
	}
}

func TestTree_AnAppStoreProjectsTagAtHeadIsARebuild(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, ferry, nil)
	m.Repo.Write("Config/Local.xcconfig", "x\n")
	m.Repo.Ignore("Config/Local.xcconfig")
	m.Repo.Tags["v1.2.3"] = fakemac.Commit
	buildable(t, j, ferry)
	b := &built{}

	if err := pipeline.InTree(b.build)(t.Context(), j); err != nil || !b.ran {
		t.Errorf("an App Store build of its tag at HEAD = %v, ran %v, want it built", err, b.ran)
	}
}

func TestTree_AnAppStoreBuildsStateCarriesItsBuildNumber(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, ferry, nil)
	m.Repo.Write("Config/Local.xcconfig", "x\n")
	m.Repo.Ignore("Config/Local.xcconfig")
	buildable(t, j, ferry)
	var during work.State
	build := func(_ context.Context, j *job.Job) error {
		var err error
		during, err = j.Work.Load()
		return err
	}

	if err := pipeline.InTree(build)(t.Context(), j); err != nil {
		t.Fatalf("an App Store build error = %v", err)
	}

	if during.BuildNumber != "2611260930" || during.Version != "1.2.3" || during.Commit != fakemac.Commit {
		t.Errorf("the state an App Store build found = %+v, want 1.2.3 of %s, build 2611260930, the run's time", during, fakemac.Commit)
	}
}

func TestTree_ARefBuildsThatCommitWhateverTheCheckout(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	old := strings.Repeat("b", 40)
	m.Repo.Commits[old] = map[string]string{".press.toml": kit, "VERSION": "1.0.0\n"}
	m.Repo.Tags["v1.0.0"] = old
	m.Repo.Dirty = true
	buildable(t, j, kit)
	j.Version, j.Tag, j.Ref, j.Commit = "1.0.0", "", "v1.0.0", old
	b := &built{}

	if err := pipeline.InTree(b.build)(t.Context(), j); err != nil {
		t.Fatalf("a build of v1.0.0 error = %v", err)
	}

	state, err := j.Work.Load()
	if err != nil || state.Commit != old || state.Ref != "v1.0.0" || state.Head || b.tree["VERSION"] != "-rw-r--r-- 1.0.0\n" {
		t.Errorf("a build of v1.0.0 = state %+v, tree %q, want v1.0.0's commit and files, not HEAD's", state, b.tree)
	}
}

func TestTree_HeadMovingDuringTheBuildFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	buildable(t, j, kit)
	moved := strings.Repeat("c", 40)

	err := pipeline.InTree(func(context.Context, *job.Job) error {
		m.Repo.Head = moved
		return nil
	})(t.Context(), j)

	refusedWith(t, err, "HEAD moved from "+fakemac.Commit+", the commit this release builds, to "+moved+", so the tag would name a commit press didn't build", "release again")
}

func TestTree_TheCheckoutChangingDuringTheBuildFails(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(r *fakemac.Repo)
	}{
		{name: "a tracked file", change: func(r *fakemac.Repo) { r.Dirty = true }},
		{name: "an untracked file git doesn't ignore", change: func(r *fakemac.Repo) { r.Write("build.log", "x\n") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, kit, nil)
			buildable(t, j, kit)

			err := pipeline.InTree(func(context.Context, *job.Job) error {
				tt.change(m.Repo)
				return nil
			})(t.Context(), j)

			refusedWith(t, err, "the checkout changed during the release of aaaaaaa: the tag would hold changes press didn't build", "undo, remove or commit them, or have git ignore them, then release again")
		})
	}
}

func TestTree_AFileGitIgnoresIsNoChange(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	m.Repo.Write("notes/today.md", "x\n")
	m.Repo.Ignore("notes", "build.log")
	buildable(t, j, kit)
	b := &built{}

	err := pipeline.InTree(func(ctx context.Context, j *job.Job) error {
		m.Repo.Write("build.log", "x\n")
		return b.build(ctx, j)
	})(t.Context(), j)

	if err != nil || !b.ran {
		t.Errorf("a build beside files git ignores, before it and made during it = %v, ran %v, want it built", err, b.ran)
	}
}

func TestTree_AV1AppStoreProjectArchivesInTheCheckout(t *testing.T) {
	t.Parallel()
	v1 := "name = \"Ferry\"\n\n[appstore]\nproject = \"Ferry.xcodeproj\"\nscheme = \"Ferry\"\n"
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, v1, nil)
	buildable(t, j, v1)
	b := &built{}

	if err := pipeline.InTree(b.build)(t.Context(), j); err != nil {
		t.Fatalf("a schema 1 App Store build error = %v", err)
	}
	if exists(j.Work.Tree) || len(m.Argvs("git")) == 0 {
		t.Error("a schema 1 App Store build made a worktree")
	}
	for _, argv := range m.Argvs("git") {
		if argv[1] == "worktree" && argv[2] == "add" {
			t.Errorf("a schema 1 App Store build ran %q", argv)
		}
	}

	j.Ref = "v1.0.0"
	err := pipeline.InTree(b.build)(t.Context(), j)
	refusedWith(t, err, "an App Store project is archived from the checkout, where its gitignored settings are, so not from v1.0.0", "check out v1.0.0, then run press there")
}

func mkdir(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Mkdir(path, mode); err != nil {
		t.Fatal(err)
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func sum(text string) string {
	s := sha256.Sum256([]byte(text))
	return hex.EncodeToString(s[:])
}

func refusedWith(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}
