package pipeline_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

// stitchV1 is a schema 1 project's config, which has no process.
const stitchV1 = "name = \"stitch\"\n\n[binary]\nidentifier = \"com.example.stitch\"\ntargets = [\"darwin/arm64\", \"darwin/amd64\"]\nbuild = \"go build -o {out} ./cmd/stitch\"\nversion = \"{version}\"\n\n[package]\nname = \"stitch_{version}_{os}_{arch}.tar.gz\"\n"

// prepare are the go-tool process's prepare workflow's blocks; goTool the
// blocks of all its workflows.
var (
	prepare = []config.Block{
		config.BlockBuild, config.BlockSign, config.BlockNotarise, config.BlockStaple, config.BlockVerify,
		config.BlockPackage, config.BlockSum, config.BlockKeep,
	}
	goTool = append(slices.Clone(prepare), config.BlockGitHubRelease, config.BlockTap)
)

func load(t *testing.T, text string) config.Project {
	t.Helper()
	p, err := config.LoadProject("t", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSteps_AreEveryBlockEachPublishingOneHoldingNoWorkFolder(t *testing.T) {
	t.Parallel()
	steps := pipeline.Steps(nil)

	var blocks []config.Block
	for _, s := range steps {
		blocks = append(blocks, s.Block)
		if s.Holds == process.Publishes(s.Block) {
			t.Errorf("%s holds the work folder: %v, want it held by every block but those that publish", s.Block, s.Holds)
		}
	}
	if !slices.Equal(blocks, config.Blocks()) {
		t.Errorf("Steps() are %q, want every block, %q", blocks, config.Blocks())
	}
}

func TestAlone_ABlockOffTheProjectsRouteSaysWhatDoesItsJob(t *testing.T) {
	t.Parallel()
	const signs = "Xcode signs the app as it archives it, and App Store Connect checks it once it's uploaded"
	tests := []struct {
		// name is the row's, where it isn't the block's.
		name     string
		project  string
		block    config.Block
		wantWhat string
		wantFix  string
	}{
		{project: ferry, block: config.BlockBuild, wantWhat: "press build doesn't apply to an App Store project: Xcode archives it", wantFix: "press archive archives it"},
		{project: ferry, block: config.BlockSign, wantWhat: "press sign doesn't apply to an App Store project: " + signs, wantFix: "press archive archives it and press keep keeps it; press testflight sends it"},
		{project: ferry, block: config.BlockNotarise, wantWhat: "press notarise doesn't apply to an App Store project: " + signs, wantFix: "press archive archives it and press keep keeps it; press testflight sends it"},
		{project: ferry, block: config.BlockStaple, wantWhat: "press staple doesn't apply to an App Store project: " + signs, wantFix: "press archive archives it and press keep keeps it; press testflight sends it"},
		{project: ferry, block: config.BlockVerify, wantWhat: "press verify doesn't apply to an App Store project: " + signs, wantFix: "press archive archives it and press keep keeps it; press testflight sends it"},
		{project: ferry, block: config.BlockPackage, wantWhat: "press package doesn't apply to an App Store project: " + signs, wantFix: "press archive archives it and press keep keeps it; press testflight sends it"},
		{project: ferry, block: config.BlockSum, wantWhat: "press sum doesn't apply to an App Store project: " + signs, wantFix: "press archive archives it and press keep keeps it; press testflight sends it"},
		{project: ferry, block: config.BlockGitHubRelease, wantWhat: "press github-release doesn't apply to an App Store project: it ships to TestFlight", wantFix: "press testflight sends it"},
		{project: ferry, block: config.BlockTap, wantWhat: "press tap doesn't apply to an App Store project: it ships to TestFlight", wantFix: "press testflight sends it"},
		{project: kit, block: config.BlockArchive, wantWhat: "press archive is for App Store projects", wantFix: "press build builds a Developer ID project"},
		{project: kit, block: config.BlockTestFlight, wantWhat: "press testflight is for App Store projects", wantFix: "press github-release and press tap publish kit"},
		{
			name: "testflight, no formula or cask", project: strings.TrimSuffix(kit, "[output.formula]\n"), block: config.BlockTestFlight,
			wantWhat: "press testflight is for App Store projects", wantFix: "press github-release publishes kit",
		},
	}
	for _, tt := range tests {
		t.Run(cmp.Or(tt.name, string(tt.block)), func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, tt.project, nil)
			j.Version = "1.2.3"
			r := &recorder{}

			err := r.tables(nil, nil).Alone(t.Context(), j, tt.block)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if failure.ExitCode(err) != 1 || len(r.ran) != 0 {
				t.Errorf("Alone(%s) exits %d, having run %q, want 1, nothing run", tt.block, failure.ExitCode(err), r.ran)
			}
		})
	}
}

// recorder notes each block and check run, in order: a block once it's
// done, the checks of the blocks they're for.
type recorder struct {
	mu  sync.Mutex
	ran []string
}

func (r *recorder) note(what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ran = append(r.ran, what)
}

// tables are the commands over every block noted as it's done, each first
// running its own in runs where there's one, failing where that fails; and
// a check item noting the blocks it checks for, failing with checkErr.
func (r *recorder) tables(runs map[config.Block]job.StepFunc, checkErr error) pipeline.Tables {
	return pipeline.WithTables(r.steps(runs), r.checks(checkErr))
}

func (r *recorder) steps(runs map[config.Block]job.StepFunc) func(job.StepFunc) []pipeline.Step {
	return func(rebuild job.StepFunc) []pipeline.Step {
		steps := pipeline.Steps(rebuild)
		for i, s := range steps {
			run := runs[s.Block]
			steps[i].Run = func(ctx context.Context, j *job.Job) error {
				if run != nil {
					if err := run(ctx, j); err != nil {
						return err
					}
				}
				r.note(string(s.Block))
				return nil
			}
		}
		return steps
	}
}

func (r *recorder) checks(err error) func(pipeline.Scope) []pipeline.CheckItem {
	return func(s pipeline.Scope) []pipeline.CheckItem {
		return []pipeline.CheckItem{{
			Name: "preflight", Section: pipeline.SectionMac, Applies: func(pipeline.Scope) bool { return true },
			Run: func(context.Context, *job.Job) ([]job.Finding, error) {
				r.note("checks of " + config.JoinBlocks(s.Blocks))
				return []job.Finding{{Label: "preflight", Text: "said only by press check"}}, err
			},
		}}
	}
}

// seen is the job a block was handed, as it ran.
type seen struct {
	mu   sync.Mutex
	jobs map[config.Block]job.Job
	// held notes, by block, whether the work folder was locked as it ran.
	held map[config.Block]bool
}

func newSeen() *seen { return &seen{jobs: map[config.Block]job.Job{}, held: map[config.Block]bool{}} }

// of notes the job each of blocks is handed.
func (s *seen) of(blocks ...config.Block) map[config.Block]job.StepFunc {
	runs := map[config.Block]job.StepFunc{}
	for _, b := range blocks {
		runs[b] = func(_ context.Context, j *job.Job) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.jobs[b], s.held[b] = *j, exists(j.Work.Lock)
			return nil
		}
	}
	return runs
}

func TestRun_RunsTheWorkflowsBlocksInOrderHoldingTheWorkFolder(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	r, s := &recorder{}, newSeen()

	err := r.tables(s.of(config.BlockBuild, config.BlockKeep), nil).Run(t.Context(), j, "prepare")

	if err != nil {
		t.Fatalf("Run(prepare) error = %v", err)
	}
	want := append([]string{"checks of " + config.JoinBlocks(goTool)}, blockNames(prepare)...)
	if !slices.Equal(r.ran, want) {
		t.Errorf("Run(prepare) ran %q, want %q", r.ran, want)
	}
	if j.Version != "1.2.3" || j.Tag != "v1.2.3" || j.Work != work.New(j.Machine.Cache, "kit") || j.Commit != fakemac.Commit || j.Command != "run prepare" {
		t.Errorf("Run(prepare) was of %s, tag %s, commit %s, in %s, as %q, want 1.2.3, v1.2.3, HEAD's, in kit's work folder, as run prepare", j.Version, j.Tag, j.Commit, j.Work.Home, j.Command)
	}
	if !s.held[config.BlockBuild] || !s.held[config.BlockKeep] || exists(j.Work.Lock) {
		t.Errorf("Run(prepare) held the work folder as it built: %v, as it kept: %v, after: %v; want it held throughout, then let go", s.held[config.BlockBuild], s.held[config.BlockKeep], exists(j.Work.Lock))
	}
	log := filepath.Join(j.Machine.Logs, "kit-1.2.3.log")
	if got := said.lines()[0]; !strings.HasPrefix(got, "== press run prepare, ") || !strings.HasSuffix(got, ", logged to "+log) {
		t.Errorf("Run(prepare) said first %q, want the header of %s", got, log)
	}
	if slices.Contains(said.lines(), "  preflight         said only by press check") {
		t.Error("Run(prepare) said what the check items found, which it runs quietly")
	}
}

// blockNames are blocks' names.
func blockNames(blocks []config.Block) []string {
	names := make([]string, len(blocks))
	for i, b := range blocks {
		names[i] = string(b)
	}
	return names
}

func TestRun_ChecksWhatTheWorkflowsToRunNeed(t *testing.T) {
	t.Parallel()
	project := withWorkflows(kit, "check = [\"build\", \"sign\", \"verify\"]\nprepare = [\"build\", \"sign\", \"notarise\", \"staple\", \"verify\", \"package\", \"sum\", \"keep\"]\nresign = [\"sign\", \"verify\"]\npublish = [\"github-release\", \"tap\"]\n")
	tests := []struct {
		name     string
		workflow string
		want     string
	}{
		{name: "the build workflow, before the tag: every workflow's", workflow: "prepare", want: "checks of " + config.JoinBlocks(goTool)},
		{name: "another that builds, keeping nothing: its own", workflow: "check", want: "checks of build, sign, verify"},
		{name: "one that publishes, after it: its own", workflow: "publish", want: "checks of github-release, tap"},
		{name: "any other: its own", workflow: "resign", want: "checks of sign, verify"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, project, nil)
			w := work.New(j.Machine.Cache, "kit")
			write(t, filepath.Join(w.Tree, ".press.toml"), project)
			if err := w.Save(work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
				t.Fatal(err)
			}
			m.Repo.Tags["v1.2.3"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": project})
			j.Version = "1.2.3"
			r := &recorder{}

			err := r.tables(nil, nil).Run(t.Context(), j, tt.workflow)

			if err != nil || len(r.ran) == 0 || r.ran[0] != tt.want {
				t.Errorf("Run(%s) = %v, having run %q, want %q first", tt.workflow, err, r.ran, tt.want)
			}
		})
	}
}

func TestRun_APublishingWorkflowRunsOnTheTagsConfigHoldingNoWorkFolder(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	tagged := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": strings.Replace(kit, "kit_{version}_checksums.txt", "sums_{version}.txt", 1)})
	m.Repo.Tags["v1.2.3"] = tagged
	j.Version = "1.2.3"
	r, s := &recorder{}, newSeen()

	err := r.tables(s.of(config.BlockGitHubRelease, config.BlockTap), nil).Run(t.Context(), j, "publish")

	if err != nil {
		t.Fatalf("Run(publish) error = %v", err)
	}
	if want := []string{"checks of github-release, tap", "github-release", "tap"}; !slices.Equal(r.ran, want) {
		t.Errorf("Run(publish) ran %q, want %q", r.ran, want)
	}
	for _, b := range []config.Block{config.BlockGitHubRelease, config.BlockTap} {
		got := s.jobs[b]
		if got.Project.Source != "v1.2.3:.press.toml" || got.Project.Package.Checksums != "sums_{version}.txt" || got.Commit != tagged || s.held[b] {
			t.Errorf("%s ran on %s's config, commit %s, the work folder held: %v; want v1.2.3's, of %s, the folder free", b, got.Project.Source, got.Commit, s.held[b], tagged)
		}
	}
}

func TestRun_AWorkflowThatDoesntBuildWorksOnWhatsBuilt(t *testing.T) {
	t.Parallel()
	project := withWorkflows(kit, "prepare = [\"build\", \"sign\", \"notarise\", \"staple\", \"verify\", \"package\", \"sum\", \"keep\"]\npublish = [\"verify\", \"github-release\", \"tap\"]\n")
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, project, nil)
	w := work.New(j.Machine.Cache, "kit")
	write(t, filepath.Join(w.Tree, ".press.toml"), strings.Replace(project, "kit_{version}_checksums.txt", "built_{version}.txt", 1))
	if err := w.Save(work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
		t.Fatal(err)
	}
	tagged := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": project})
	m.Repo.Tags["v1.2.3"] = tagged
	j.Version = "1.2.3"
	r, s := &recorder{}, newSeen()

	err := r.tables(s.of(config.BlockVerify, config.BlockGitHubRelease), nil).Run(t.Context(), j, "publish")

	if err != nil {
		t.Fatalf("Run(publish) error = %v", err)
	}
	if want := []string{"checks of verify, github-release, tap", "verify", "github-release", "tap"}; !slices.Equal(r.ran, want) {
		t.Errorf("Run(publish) ran %q, want %q", r.ran, want)
	}
	if got := s.jobs[config.BlockVerify]; got.Project.Package.Checksums != "built_{version}.txt" || !s.held[config.BlockVerify] {
		t.Errorf("verify ran on %s's config, the work folder held: %v; want what's built's, held", got.Project.Source, s.held[config.BlockVerify])
	}
	if got := s.jobs[config.BlockGitHubRelease]; got.Project.Source != "v1.2.3:.press.toml" || got.Commit != tagged {
		t.Errorf("github-release ran on %s's config, commit %s, want v1.2.3's, of %s", got.Project.Source, got.Commit, tagged)
	}
}

func TestRun_AnAppStoreWorkflowWithNothingArchivedSaysHowToArchive(t *testing.T) {
	t.Parallel()
	project := strings.Replace(ferry, "process = \"ios-app\"\n", "", 1) + "\n[workflows]\nprepare = [\"archive\"]\nfinish = [\"keep\"]\n"
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, project, nil)
	j.Version = "1.2.3"

	err := pipeline.Run(t.Context(), j, "finish")

	refusedWith(t, err, "nothing is built in "+work.New(j.Machine.Cache, "Ferry").Root, "press run prepare <version>, then press run finish <version>, builds it")
}

func TestRun_AWorkflowOnWhatsBuiltRefusesATagWhoseConfigTagsTheVersionOtherwise(t *testing.T) {
	t.Parallel()
	project := withWorkflows(kit, "prepare = [\"build\", \"sign\", \"notarise\", \"staple\", \"verify\", \"package\", \"sum\", \"keep\"]\npublish = [\"verify\", \"github-release\", \"tap\"]\n")
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, project, nil)
	w := work.New(j.Machine.Cache, "kit")
	write(t, filepath.Join(w.Tree, ".press.toml"), project)
	if err := w.Save(work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
		t.Fatal(err)
	}
	m.Repo.Tags["v1.2.3"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": withTag(project, "kit-{version}")})
	j.Version = "1.2.3"
	r := &recorder{}

	err := r.tables(nil, nil).Run(t.Context(), j, "publish")

	refusedWith(t, err,
		"v1.2.3's .press.toml tags 1.2.3 as kit-1.2.3, the build's as v1.2.3: the tag pattern changed since that release",
		"publish it from a checkout of kit-1.2.3, whose .press.toml is the release's")
	if want := []string{"checks of verify, github-release, tap", "verify"}; !slices.Equal(r.ran, want) {
		t.Errorf("Run(publish) ran %q, want %q, then nothing published", r.ran, want)
	}
}

func TestRun_AWorkflowOnWhatsBuiltHoldsTheWorkFolderAcrossItsBlocks(t *testing.T) {
	t.Parallel()
	project := withWorkflows(kit, "prepare = [\"build\", \"sign\", \"notarise\", \"staple\", \"verify\", \"package\", \"sum\", \"keep\"]\nfinish = [\"sign\", \"verify\", \"github-release\"]\npublish = [\"tap\"]\n")
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, project, nil)
	w := work.New(j.Machine.Cache, "kit")
	write(t, filepath.Join(w.Tree, ".press.toml"), project)
	if err := w.Save(work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
		t.Fatal(err)
	}
	m.Repo.Tags["v1.2.3"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": project})
	j.Version = "1.2.3"
	// lock is the work folder's lock file as each block ran, nil where none
	// was held.
	lock := map[config.Block]os.FileInfo{}
	var mu sync.Mutex
	noting := func(b config.Block) job.StepFunc {
		return func(_ context.Context, j *job.Job) error {
			info, _ := os.Stat(j.Work.Lock)
			mu.Lock()
			defer mu.Unlock()
			lock[b] = info
			return nil
		}
	}
	r := &recorder{}
	runs := map[config.Block]job.StepFunc{config.BlockSign: noting(config.BlockSign), config.BlockVerify: noting(config.BlockVerify), config.BlockGitHubRelease: noting(config.BlockGitHubRelease)}

	if err := r.tables(runs, nil).Run(t.Context(), j, "finish"); err != nil {
		t.Fatalf("Run(finish) error = %v", err)
	}

	signed, verified := lock[config.BlockSign], lock[config.BlockVerify]
	if signed == nil || verified == nil || !os.SameFile(signed, verified) {
		t.Errorf("Run(finish) held the work folder's lock as it signed: %v, as it verified: %v; want one lock held across both, never let go between", signed, verified)
	}
	if lock[config.BlockGitHubRelease] != nil || exists(j.Work.Lock) {
		t.Errorf("Run(finish) held the work folder as github-release ran: %v, or after: %v; want it let go before publishing", lock[config.BlockGitHubRelease] != nil, exists(j.Work.Lock))
	}
}

func TestRun_APublishingWorkflowTheTagsConfigDoesntTakeIsRefusedPublishingNothing(t *testing.T) {
	t.Parallel()
	unformulaed := func(text string) string { return strings.Replace(text, "[output.formula]\n", "", 1) }
	mixed := withWorkflows(kit, "prepare = [\"build\", \"sign\", \"notarise\", \"staple\", \"verify\", \"package\", \"sum\", \"keep\"]\npublish = [\"verify\", \"github-release\", \"tap\"]\n")
	tests := []struct {
		name     string
		project  string
		wantWhat func(m *fakemac.Mac) string
		wantRan  []string
	}{
		{
			name: "of publishing blocks alone, on HEAD's process", project: kit,
			wantWhat: func(m *fakemac.Mac) string {
				return filepath.Join(m.Home, ".config", "press", "processes.toml") + ": go-tool.publish holds tap, and kit has no formula or cask for it to push"
			},
		},
		{
			name: "working on what's built first", project: mixed,
			wantWhat: func(*fakemac.Mac) string {
				return "HEAD:.press.toml: workflows.publish holds tap, and kit has no formula or cask for it to push"
			},
			wantRan: []string{"checks of verify, github-release, tap", "verify"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, tt.project, nil)
			w := work.New(j.Machine.Cache, "kit")
			write(t, filepath.Join(w.Tree, ".press.toml"), tt.project)
			if err := w.Save(work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
				t.Fatal(err)
			}
			m.Repo.Tags["v1.2.3"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": unformulaed(tt.project)})
			j.Version = "1.2.3"
			r := &recorder{}

			err := r.tables(nil, nil).Run(t.Context(), j, "publish")

			refusedWith(t, err,
				"press can't publish v1.2.3 with publish, as v1.2.3's .press.toml doesn't take it: "+tt.wantWhat(m),
				"press github-release 1.2.3 publishes it")
			if !slices.Equal(r.ran, tt.wantRan) {
				t.Errorf("Run(publish) ran %q, want %q, then nothing published", r.ran, tt.wantRan)
			}
		})
	}
}

func TestRun_WhatsBuiltOfAnotherVersionIsRefused(t *testing.T) {
	t.Parallel()
	project := withWorkflows(strings.TrimSuffix(kit, "[output.formula]\n"), "prepare = [\"build\", \"sign\"]\nfinish = [\"notarise\", \"staple\", \"verify\", \"package\", \"sum\", \"keep\"]\n")
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, project, nil)
	w := work.New(j.Machine.Cache, "kit")
	write(t, filepath.Join(w.Tree, ".press.toml"), project)
	if err := w.Save(work.State{Version: "1.2.2", Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
		t.Fatal(err)
	}
	j.Version = "1.2.3"
	r := &recorder{}

	err := r.tables(nil, nil).Run(t.Context(), j, "finish")

	refusedWith(t, err, "what's built in "+w.Root+" is 1.2.2, not 1.2.3", "press run prepare 1.2.3, then press run finish 1.2.3, builds it")
	if len(r.ran) != 0 {
		t.Errorf("Run(finish) of another version ran %q, want nothing", r.ran)
	}
}

func TestRun_Refusals(t *testing.T) {
	t.Parallel()
	mints := map[string]string{"MINT_NEW_VERSION": "1.2.3", "MINT_VERSION_TAG": "v1.2.3"}
	tests := []struct {
		name     string
		project  string
		env      map[string]string
		workflow string
		version  string
		ref      string
		dryRun   bool
		wantCode int
		wantWhat string
		wantFix  string
	}{
		{
			name: "schema 1", project: stitchV1, workflow: "prepare", version: "1.2.3", wantCode: 3,
			wantWhat: "HEAD:.press.toml is schema 1, which has no process: press run needs schema 2",
			wantFix:  "move it to schema 2, naming a process or writing [workflows] (https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md); or run its blocks alone, from press build <version>",
		},
		{
			name: "no process", project: processless(kit), workflow: "prepare", version: "1.2.3", wantCode: 3,
			wantWhat: "HEAD:.press.toml has no process, so press run has nothing to run",
			wantFix:  `name one in processes.toml, as process = "go-tool", or write [workflows] of its own (https://github.com/leeovery/press/blob/main/docs/reference/processes-toml.md)`,
		},
		{
			name: "a workflow the process lacks", project: kit, workflow: "ship", version: "1.2.3", wantCode: 2,
			wantWhat: "kit's process has no workflow ship", wantFix: "name one it has: prepare, publish",
		},
		{
			name: "a ref for a workflow that doesn't build", project: kit, workflow: "publish", version: "1.2.3", ref: "v1.2.3", wantCode: 2,
			wantWhat: "a ref is for a workflow that builds, and publish doesn't",
		},
		{
			name: "--dry-run for a workflow that doesn't only publish", project: kit, workflow: "prepare", version: "1.2.3", dryRun: true, wantCode: 2,
			wantWhat: "--dry-run is for a workflow of publishing blocks alone, and prepare holds build",
		},
		{name: "no version", project: kit, workflow: "prepare", wantCode: 2, wantWhat: "no version", wantFix: "give it, as press run prepare 1.2.3"},
		{name: "no version, mint's given", project: kit, env: mints, workflow: "publish", wantCode: 2, wantWhat: "no version", wantFix: "give it, as press run publish 1.2.3"},
		{name: "not a version", project: kit, workflow: "prepare", version: "latest", wantCode: 2, wantWhat: "latest isn't a version, as 1.2.3 or 1.2.3-check"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Repo.Tags["v1.2.3"] = fakemac.Commit
			j, _ := newJob(t, m, tt.project, tt.env)
			j.Version, j.Ref, j.DryRun = tt.version, tt.ref, tt.dryRun
			r := &recorder{}

			err := r.tables(nil, nil).Run(t.Context(), j, tt.workflow)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if code := failure.ExitCode(err); code != tt.wantCode || len(r.ran) != 0 {
				t.Errorf("Run(%s) exits %d, having run %q, want %d, nothing run", tt.workflow, code, r.ran, tt.wantCode)
			}
		})
	}
}

func TestRun_AFailureAfterTheBuildDropsWhatItBuilt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	refused := errors.New("notarytool refused it")
	r := &recorder{}
	runs := map[config.Block]job.StepFunc{
		config.BlockBuild: func(_ context.Context, j *job.Job) error {
			write(t, filepath.Join(j.Work.Apps, "kit.app", "Contents", "Info.plist"), "{}")
			write(t, filepath.Join(j.Work.Tree, "main.go"), "package main\n")
			return j.Work.Save(work.State{Version: j.Version, Commit: fakemac.Commit, Ref: "HEAD", Head: true})
		},
		config.BlockNotarise: func(context.Context, *job.Job) error { return refused },
	}

	err := r.tables(runs, nil).Run(t.Context(), j, "prepare")

	if !errors.Is(err, refused) {
		t.Fatalf("Run(prepare) error = %v, want the failed block's", err)
	}
	if exists(j.Work.Apps) || exists(j.Work.Tree) {
		t.Error("after a failed notarise, what this run built is there")
	}
	if !exists(j.Work.StateFile) {
		t.Error("after a failed notarise, the state is gone")
	}
	if want := "Removed what this run built and its worktree, " + j.Work.Tree + "."; !slices.Contains(said.lines(), want) {
		t.Errorf("Run(prepare) said %q, want %q among it", said.lines(), want)
	}
	if exists(j.Work.Lock) {
		t.Error("a failed Run(prepare) left the work folder locked")
	}
}

func TestRun_AFailureBeforeBuildingLeavesAnEarlierBuild(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	earlier := filepath.Join(work.New(j.Machine.Cache, "kit").Apps, "kit.app", "Contents", "Info.plist")
	write(t, earlier, "{}")
	r := &recorder{}
	locked := errors.New("the signing keychain doesn't open")

	err := r.tables(nil, locked).Run(t.Context(), j, "prepare")

	if want := []string{"checks of " + config.JoinBlocks(goTool)}; !errors.Is(err, locked) || !slices.Equal(r.ran, want) {
		t.Fatalf("Run(prepare) = %v, having run %q, want the check's failure, and no block run", err, r.ran)
	}
	if !exists(earlier) {
		t.Error("a failure before building removed an earlier build's app")
	}
}

func TestRun_ABuildRefusedBeforeItSetsUpLeavesAnEarlierBuild(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	w := work.New(j.Machine.Cache, "kit")
	earlier := filepath.Join(w.Apps, "kit.app", "Contents", "Info.plist")
	write(t, earlier, "{}")
	write(t, filepath.Join(w.Tree, "main.go"), "package main\n")
	m.Repo.Dirty = true
	r := &recorder{}
	refuse := pipeline.InTree(func(context.Context, *job.Job) error {
		t.Error("a refused checkout ran the build")
		return nil
	})

	err := r.tables(map[config.Block]job.StepFunc{config.BlockBuild: refuse}, nil).Run(t.Context(), j, "prepare")

	if e, ok := errors.AsType[*failure.Error](err); !ok || e.What != "the checkout has changes" {
		t.Fatalf("Run(prepare) of a checkout with changes = %v, want the refusal", err)
	}
	if !exists(earlier) || !exists(w.Tree) {
		t.Error("a build refused before it set the work folder up removed an earlier build")
	}
	if slices.ContainsFunc(said.lines(), func(line string) bool { return strings.HasPrefix(line, "Removed what this run built") }) {
		t.Errorf("Run(prepare) said %q, want nothing removed", said.lines())
	}
}

func TestRun_TagsTheVersionGivenByThePatternAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, withTag(kit, "kit-{version}"), map[string]string{"MINT_NEW_VERSION": "9.9.9", "MINT_VERSION_TAG": "release-9.9.9"})
	j.Version = "1.2.3"
	r := &recorder{}

	if err := r.tables(nil, nil).Run(t.Context(), j, "prepare"); err != nil {
		t.Fatalf("Run(prepare) error = %v", err)
	}

	if j.Version != "1.2.3" || j.Tag != "kit-1.2.3" {
		t.Errorf("Run(prepare 1.2.3) under kit-{version}, mint's variables set, was of %s, tag %s, want 1.2.3, kit-1.2.3", j.Version, j.Tag)
	}
}

func TestRun_BuildsARefWithItsConfigAndProcess(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, processless(kit), nil)
	old := strings.Repeat("b", 40)
	m.Repo.Commits[old] = map[string]string{".press.toml": strings.Replace(kit, `name = "kit"`, `name = "oldkit"`, 1)}
	m.Repo.Tags["v1.0.0"] = old
	j.Version, j.Ref = "1.0.0", "v1.0.0"
	r := &recorder{}

	if err := r.tables(nil, nil).Run(t.Context(), j, "prepare"); err != nil {
		t.Fatalf("Run(prepare 1.0.0 v1.0.0) error = %v", err)
	}

	if j.Project.Name != "oldkit" || j.Project.Source != "v1.0.0:.press.toml" || j.Commit != old || j.Process.Name != "go-tool" {
		t.Errorf("Run(prepare 1.0.0 v1.0.0) built %s from %s, commit %s, process %q, want oldkit, from v1.0.0's config and its process, go-tool, of %s", j.Project.Name, j.Project.Source, j.Commit, j.Process.Name, old)
	}
}

func TestRun_BuildsTheCommitWhoseConfigItRead(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	newKit := strings.Replace(kit, `name = "kit"`, `name = "newkit"`, 1)
	moved := m.Repo.Child(fakemac.Commit, strings.Repeat("c", 40), map[string]string{".press.toml": newKit})
	r := &recorder{}
	moveHead := func(pipeline.Scope) []pipeline.CheckItem {
		return []pipeline.CheckItem{{
			Name: "moves HEAD", Section: pipeline.SectionMac, Applies: func(pipeline.Scope) bool { return true },
			Run: func(context.Context, *job.Job) ([]job.Finding, error) {
				m.Repo.Head = moved
				m.Repo.Track(".press.toml", newKit)
				return nil, nil
			},
		}}
	}
	inTree := func(rebuild job.StepFunc) []pipeline.Step {
		steps := r.steps(nil)(rebuild)
		steps[0].Run = pipeline.InTree(steps[0].Run)
		return steps
	}

	err := pipeline.WithTables(inTree, moveHead).Run(t.Context(), j, "prepare")

	refusedWith(t, err, "HEAD moved from "+fakemac.Commit+", the commit this release builds, to "+moved+", so the tag would name a commit press didn't build", "release again")
	if j.Commit != fakemac.Commit || j.Project.Name != "kit" || len(r.ran) != 0 {
		t.Errorf("Run(prepare) with HEAD moved = commit %s, config %s, ran %q, want the commit whose config it read, %s, refused unbuilt", j.Commit, j.Project.Name, r.ran, fakemac.Commit)
	}
	if want := []string{"git", "show", fakemac.Commit + ":.press.toml"}; !slices.ContainsFunc(m.Argvs("git"), func(argv []string) bool { return slices.Equal(argv, want) }) {
		t.Errorf("Run(prepare) ran %q, want the config read from the commit itself, %q", m.Argvs("git"), want)
	}
}

// oldKitV1 is kit's config at an old tag, in schema 1.
const oldKitV1 = "name = \"oldkit\"\n\n[binary]\nidentifier = \"com.example.kit.cli\"\ntargets = [\"darwin/arm64\", \"darwin/amd64\"]\nbuild = \"go build -o {out} ./cmd/kit\"\nversion = \"{version}\"\n\n[package]\nname = \"kit_{version}_{os}_{arch}.tar.gz\"\n"

func TestRebuild_RunsHEADsBuildWorkflowOnTheTagsConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		tagged string
	}{
		{name: "a schema 2 tag", tagged: strings.Replace(processless(kit), `name = "kit"`, `name = "oldkit"`, 1)},
		{name: "a schema 1 tag", tagged: oldKitV1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, kit, nil)
			old := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": tt.tagged})
			m.Repo.Tags["v1.0.0"] = old
			j.Version, j.Command = "1.0.0", "github-release"
			r, s := &recorder{}, newSeen()
			tables := r.tables(s.of(config.BlockBuild), nil)

			if err := pipeline.Publishable(t.Context(), j, config.BlockGitHubRelease); err != nil {
				t.Fatalf("Publishable(1.0.0) error = %v", err)
			}
			if err := tables.Rebuild(t.Context(), j); err != nil {
				t.Fatalf("Rebuild() error = %v", err)
			}

			want := append([]string{"checks of " + config.JoinBlocks(prepare)}, blockNames(prepare)...)
			if !slices.Equal(r.ran, want) {
				t.Errorf("Rebuild() ran %q, want HEAD's process's build workflow, checking what it needs, %q", r.ran, want)
			}
			built := s.jobs[config.BlockBuild]
			if built.Project.Name != "oldkit" || built.Commit != old || built.Ref != "v1.0.0" || built.Tag != "" || !s.held[config.BlockBuild] {
				t.Errorf("the rebuild built %s of %s, ref %q, tag %q, the work folder held: %v; want oldkit of %s, ref v1.0.0, untagged, held", built.Project.Name, built.Commit, built.Ref, built.Tag, s.held[config.BlockBuild], old)
			}
		})
	}
}

func TestRebuild_WithNoTagsCommitSaysWhy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		tag      string
		wantWhat string
		wantFix  string
	}{
		{
			name:     "a tag that isn't made",
			tag:      "v9.9.9",
			wantWhat: "no tag v9.9.9: press publishes a tagged release",
			wantFix:  "fetch the tags (git fetch --tags), or name a version that's tagged; a release tagged before .press.toml's tag pattern changed publishes from a checkout of its tag",
		},
		{name: "a tag holding no config", tag: "v1.0.0", wantWhat: "v1.0.0 has no .press.toml, so press can't build it again: HEAD's isn't the config it was released with"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, kit, nil)
			m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{"VERSION": "1.0.0\n"})
			j.Project, j.Work, j.Tag, j.Command = load(t, kit), work.New(j.Machine.Cache, "kit"), tt.tag, "github-release"
			r := &recorder{}

			err := r.tables(nil, nil).Rebuild(t.Context(), j)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if len(r.ran) != 0 {
				t.Errorf("a refused rebuild ran %q", r.ran)
			}
		})
	}
}

func TestRebuild_WithNoBuildWorkflowIsRefused(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, processless(kit), nil)
	j.Version, j.Command = "1.0.0", "github-release"
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": processless(kit)})
	if err := pipeline.Publishable(t.Context(), j, config.BlockGitHubRelease); err != nil {
		t.Fatalf("Publishable(1.0.0) error = %v", err)
	}
	r := &recorder{}

	err := r.tables(nil, nil).Rebuild(t.Context(), j)

	refusedWith(t, err,
		"kit's .press.toml at HEAD has no process with a workflow that builds and keeps, so press can't build v1.0.0 again",
		"press build 1.0.0 v1.0.0, then each block on to press keep, builds the tag; then press github-release 1.0.0 publishes it")
	if len(r.ran) != 0 {
		t.Errorf("a refused rebuild ran %q", r.ran)
	}
}

func TestRebuild_ATagsConfigAskingMoreOfTheBuildWorkflowIsRefused(t *testing.T) {
	t.Parallel()
	// HEAD ships no app, so its prepare staples nothing; the tag's config
	// ships one, which verify needs stapled first.
	head := withWorkflows(kit, "prepare = [\"build\", \"sign\", \"notarise\", \"verify\", \"package\", \"sum\", \"keep\"]\npublish = [\"github-release\", \"tap\"]\n")
	const app = "schema = 2\nname = \"kit\"\n\n[[app]]\npath = \"Kit.app\"\nidentifier = \"com.example.kit\"\nbuild = [\"make app\"]\n\n[package]\nname = \"Kit-{version}.zip\"\n"
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, head, nil)
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": app})
	j.Version, j.Command = "1.0.0", "github-release"
	if err := pipeline.Publishable(t.Context(), j, config.BlockGitHubRelease); err != nil {
		t.Fatalf("Publishable(1.0.0) error = %v", err)
	}
	r := &recorder{}

	err := r.tables(nil, nil).Rebuild(t.Context(), j)

	refusedWith(t, err,
		"press can't build v1.0.0 again with HEAD's build workflow, prepare, as v1.0.0's .press.toml asks more of it: "+
			"HEAD:.press.toml: workflows.prepare builds, so verify needs staple before it, as kit ships an app",
		"press build 1.0.0 v1.0.0, then each block on to press keep, builds the tag; then press github-release 1.0.0 publishes it")
	if len(r.ran) != 0 {
		t.Errorf("a refused rebuild ran %q", r.ran)
	}
}

func TestPublishable_TheConfigIsTheTagsByHEADsPattern(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	released := withTag(kit, "release-{version}")
	j, _ := newJob(t, m, released, nil)
	j.Version = "1.0.0"
	plain := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": strings.Replace(kit, `name = "kit"`, `name = "plainkit"`, 1)})
	patterned := m.Repo.Child(fakemac.Commit, strings.Repeat("c", 40), map[string]string{".press.toml": strings.Replace(released, `name = "kit"`, `name = "releasekit"`, 1)})
	m.Repo.Tags["v1.0.0"], m.Repo.Tags["release-1.0.0"] = plain, patterned

	if err := pipeline.Publishable(t.Context(), j, config.BlockGitHubRelease); err != nil {
		t.Fatalf("Publishable() error = %v", err)
	}

	if j.Tag != "release-1.0.0" || j.Commit != patterned || j.Project.Name != "releasekit" || j.Version != "1.0.0" || j.Process.Name != "go-tool" {
		t.Errorf("publishing 1.0.0, tagged release-{version}, = tag %s, commit %s, config %s, version %s, process %q, want release-1.0.0's, %s, releasekit, 1.0.0, HEAD's go-tool", j.Tag, j.Commit, j.Project.Name, j.Version, j.Process.Name, patterned)
	}
}

func TestPublishable_ReadsNoMintVariable(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, map[string]string{"MINT_NEW_VERSION": "1.0.0", "MINT_VERSION_TAG": "v1.0.0"})
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit})
	j.Command = "tap"

	err := pipeline.Publishable(t.Context(), j, config.BlockTap)

	refusedWith(t, err, "no version", "give it, as press tap 1.2.3")
}

func TestPublishable_RefusesATagWhoseConfigTagsTheVersionOtherwise(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, withTag(kit, "kit-{version}"), nil)
	j.Version = "1.0.0"
	m.Repo.Tags["kit-1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit})

	err := pipeline.Publishable(t.Context(), j, config.BlockGitHubRelease)

	refusedWith(t, err,
		"kit-1.0.0's .press.toml tags 1.0.0 as v1.0.0, HEAD's as kit-1.0.0: the tag pattern changed since that release",
		"publish it from a checkout of v1.0.0, whose .press.toml is the release's",
	)
	if j.Commit != "" || j.Project.Tag != "kit-{version}" {
		t.Errorf("a refused publish has commit %q and tag pattern %s, want neither the tag's", j.Commit, j.Project.Tag)
	}
}

func TestPublishable_RefusesATagWhoseConfigShipsByAnotherRoute(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": ferry})
	j.Version = "1.0.0"

	err := pipeline.Publishable(t.Context(), j, config.BlockGitHubRelease)

	refusedWith(t, err,
		"v1.0.0's .press.toml ships by the App Store route, HEAD's by the Developer ID route: the route changed since that release, so press can't tell its version and tag HEAD's way",
		"publish it from a checkout of v1.0.0, whose .press.toml is the release's")
	if j.Commit != "" || j.Project.Name != "kit" {
		t.Errorf("a refused publish has commit %q and config %s, want neither the tag's", j.Commit, j.Project.Name)
	}
}

func TestPublishable_ATagHoldingNoConfigHasHEADsAndNoCommit(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{"VERSION": "1.0.0\n"})
	write(t, filepath.Join(m.Repo.Root, ".press.toml"), strings.Replace(kit, `name = "kit"`, `name = "editedkit"`, 1))
	j.Version = "1.0.0"

	if err := pipeline.Publishable(t.Context(), j, config.BlockGitHubRelease); err != nil {
		t.Fatalf("Publishable(1.0.0) error = %v", err)
	}

	if j.Project.Source != "HEAD:.press.toml" || j.Project.Name != "kit" || j.Commit != "" || j.Tag != "v1.0.0" {
		t.Errorf("publishing a tag without a config has %s's config, %s, commit %q, tag %s, want HEAD's, kit, not the checkout's edit, no commit, v1.0.0", j.Project.Source, j.Project.Name, j.Commit, j.Tag)
	}
}

func TestAlone_ABuildRunsItsOwnCheckItemsAndLeavesWhatItBuiltOnFailure(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	r := &recorder{}
	broke := errors.New("the build broke")
	runs := map[config.Block]job.StepFunc{config.BlockBuild: func(_ context.Context, j *job.Job) error {
		write(t, filepath.Join(j.Work.Apps, "kit.app", "Contents", "Info.plist"), "{}")
		return broke
	}}

	err := r.tables(runs, nil).Alone(t.Context(), j, config.BlockBuild)

	if !errors.Is(err, broke) || !slices.Equal(r.ran, []string{"checks of build"}) {
		t.Fatalf("Alone(build) = %v, having run %q, want the build's failure, its own checks run first", err, r.ran)
	}
	if !exists(j.Work.Apps) || slices.ContainsFunc(said.lines(), func(line string) bool { return strings.HasPrefix(line, "Removed what this run built") }) {
		t.Errorf("a failed build alone removed what it built, saying %q; want it left", said.lines())
	}
	if j.Command != "build" || j.Tag != "v1.2.3" || exists(j.Work.Lock) {
		t.Errorf("Alone(build) ran as %q, tag %s, leaving the folder locked: %v; want build, v1.2.3, the folder let go", j.Command, j.Tag, exists(j.Work.Lock))
	}
}

func TestAlone_APublishingBlockRunsOnTheTagsConfigWithNoCheckItems(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	tagged := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit})
	m.Repo.Tags["v1.0.0"] = tagged
	j.Version = "1.0.0"
	r, s := &recorder{}, newSeen()

	if err := r.tables(s.of(config.BlockTap), nil).Alone(t.Context(), j, config.BlockTap); err != nil {
		t.Fatalf("Alone(tap) error = %v", err)
	}

	if !slices.Equal(r.ran, []string{"tap"}) {
		t.Errorf("Alone(tap) ran %q, want tap alone", r.ran)
	}
	if got := s.jobs[config.BlockTap]; got.Project.Source != "v1.0.0:.press.toml" || got.Commit != tagged || got.Command != "tap" || got.Process.Name != "go-tool" || s.held[config.BlockTap] {
		t.Errorf("tap ran on %s's config, commit %s, as %q, process %q, the work folder held: %v; want v1.0.0's, %s, as tap, go-tool, the folder free", got.Project.Source, got.Commit, got.Command, got.Process.Name, s.held[config.BlockTap], tagged)
	}
}

func TestAlone_AStepRunsWithTheConfigOfWhatsBuilt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	w := work.New(j.Machine.Cache, "kit")
	write(t, filepath.Join(w.Tree, ".press.toml"), strings.Replace(kit, `checksums = "kit_{version}_checksums.txt"`, `checksums = "built_{version}.txt"`, 1))
	if err := w.Save(work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
		t.Fatal(err)
	}
	r := &recorder{}

	if err := r.tables(nil, nil).Alone(t.Context(), j, config.BlockSum); err != nil {
		t.Fatalf("Alone(sum) error = %v", err)
	}

	if !slices.Equal(r.ran, []string{"sum"}) || j.Project.Package.Checksums != "built_{version}.txt" || j.Version != "1.2.3" {
		t.Errorf("Alone(sum) ran %q with sums %q of %s, want sum alone, with the worktree's config, of 1.2.3", r.ran, j.Project.Package.Checksums, j.Version)
	}
	if want := filepath.Join(j.Machine.Logs, "kit-1.2.3.log"); !strings.HasSuffix(said.lines()[0], "logged to "+want) {
		t.Errorf("Alone(sum) said %q, want the release's log, %s", said.lines()[0], want)
	}
}

func TestAlone_NothingBuiltSaysHowToBuild(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)

	err := pipeline.Alone(t.Context(), j, config.BlockSign)

	refusedWith(t, err, "nothing is built in "+work.New(j.Machine.Cache, "kit").Root, "press build <version>, then each block on to press keep, builds it")
}

func TestAlone_NothingArchivedSaysHowToArchive(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, ferry, nil)

	err := pipeline.Alone(t.Context(), j, config.BlockKeep)

	refusedWith(t, err, "nothing is built in "+work.New(j.Machine.Cache, "Ferry").Root, "press archive <version>, then press keep, builds it")
}

func TestAlone_AFolderIsSignedInPlaceWithALogOfItsOwn(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	if err := os.Mkdir(filepath.Join(m.Repo.Root, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	j.Folder, j.Dev = "build", true

	err := pipeline.Alone(t.Context(), j, config.BlockSign)

	folder := filepath.Join(m.Repo.Root, "build")
	if err == nil || err.Error() != "nothing .press.toml signs is in "+folder || j.Folder != folder {
		t.Errorf("Alone(sign --dev build) = %v, on %s, want devid.SignFolder on the folder's path", err, j.Folder)
	}
	if want := filepath.Join(j.Machine.Logs, "kit-sign-20261126-093000.log"); !strings.HasSuffix(said.lines()[0], "logged to "+want) {
		t.Errorf("Alone(sign --dev build) said %q, want a log of its own, %s", said.lines()[0], want)
	}
	if exists(work.New(j.Machine.Cache, "kit").Lock) || exists(j.Machine.Cache) {
		t.Error("signing a folder touched the work folder")
	}
}

func TestAlone_OutsideAProjectSaysWhereToRun(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, "", nil)
	j.Repo = nil

	err := pipeline.Alone(t.Context(), j, config.BlockKeep)

	refusedWith(t, err, "press runs in a project's git repository", "cd into one")
}

// fakes are the check items of slices not built yet, as a Mac that passes
// them says.
func fakes() map[string]func() ([]job.Finding, error) {
	none := func() ([]job.Finding, error) { return nil, nil }
	return map[string]func() ([]job.Finding, error){
		"notary": func() ([]job.Finding, error) {
			return []job.Finding{{Label: "notarytool", Text: "signs in with App Store Connect key KEY1234567"}}, nil
		},
		"GOFLAGS": none,
		"tap": func() ([]job.Finding, error) {
			return []job.Finding{{Label: "tap", Text: "example/homebrew-tools, packaging/homebrew/kit.rb fills"}}, nil
		},
	}
}

// checking is the commands over the check items, each named in fakes run
// by its fake.
func checking(fakes map[string]func() ([]job.Finding, error)) pipeline.Tables {
	return pipeline.WithTables(pipeline.Steps, replacing(fakes))
}

func TestCheck_SaysHowTheMacAndTheProjectStand(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	signsATrialCopy(m)
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"

	if err := checking(fakes()).Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	want := []string{
		"the Mac",
		"  signing keychain  opens, first on the search list",
		"  Developer ID      Example Ltd (ABCDE12345)",
		"  codesign          signs with it, asking nothing",
		"  notarytool        signs in with App Store Connect key KEY1234567",
		"kit",
		"  config            schema 2 from HEAD, aaaaaaa: kit for darwin/arm64, darwin/amd64; formula",
		"  process           go-tool, from ~/.config/press/processes.toml",
		"    prepare         build, sign, notarise, staple, verify, package, sum, keep",
		"    publish         github-release, tap",
		"  tag               v1.2.3",
		"  checkout          clean at aaaaaaa; v1.2.3 is free",
		"  github            example/example, from origin",
		"  tap               example/homebrew-tools, packaging/homebrew/kit.rb fills",
	}
	if got := said.lines(); !slices.Equal(got, want) {
		t.Errorf("Check() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if log := read(t, filepath.Join(j.Machine.Logs, "kit-1.2.3.log")); !strings.HasPrefix(log, "== press run prepare, ") {
		t.Errorf("Check()'s log begins %q, want its header, which it doesn't say", log)
	}
}

func TestCheck_SaysAProcessOfTheProjectsOwnAndItsBookkeeping(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	signsATrialCopy(m)
	j, said := newJob(t, m, withWorkflows(withVersionLine(kit), "prepare = [\"build\", \"sign\", \"notarise\", \"staple\", \"verify\", \"package\", \"sum\", \"keep\"]\npublish-release = [\"github-release\", \"tap\"]\ntap-alone-and-again = [\"tap\"]\n"), nil)

	if err := checking(fakes()).Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	want := []string{
		"kit",
		"  config            schema 2 from HEAD, aaaaaaa: kit for darwin/arm64, darwin/amd64; formula",
		"  process           its own, from .press.toml",
		"    prepare         build, sign, notarise, staple, verify, package, sum, keep",
		"    publish-release github-release, tap",
		"    tap-alone-and-again  tap",
		"  tag               v{version}",
		"  bookkeeping       VERSION",
		"  checkout          clean at aaaaaaa, but for the bookkeeping",
	}
	if got := said.lines(); !slices.Equal(got[5:14], want) {
		t.Errorf("Check() said\n%s\nwant the project's lines to begin\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCheck_AProjectWithNoProcessGetsItsConfigAndCheckoutAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, processless(kitWithIncludes), nil)
	m.Repo.Write("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
	m.Repo.Write("secrets/key.txt", "made-up\n")
	m.Repo.Ignore("Config/Local.xcconfig", "secrets")
	j.Version = "1.2.3"

	if err := checking(fakes()).Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	want := []string{
		"kit",
		"  config            schema 2 from HEAD, aaaaaaa: kit for darwin/arm64, darwin/amd64; formula",
		"  process           none: press run has nothing to run",
		"  tag               v1.2.3",
		"  checkout          clean at aaaaaaa; v1.2.3 is free",
		"  worktree files    Config/Local.xcconfig, secrets, untracked and ignored",
	}
	if got := said.lines(); !slices.Equal(got, want) {
		t.Errorf("Check() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestChecks_FollowTheBlocks(t *testing.T) {
	t.Parallel()
	tool, app := load(t, kit), load(t, ferry)
	embedded := load(t, strings.Replace(kit, "[binary]", "[[app]]\npath = \"Notify.app\"\nidentifier = \"com.example.kit.notify\"\nbuild = [\"scripts/notify {dir}\"]\nembed = \"internal/notify/Notify.app.zip\"\n\n[binary]", 1))
	outside := slices.DeleteFunc(process.Chain(config.RouteDeveloperID), func(b config.Block) bool { return b == config.BlockTap })
	signing := []string{"keychain", "Developer ID", "trial signing"}
	tests := []struct {
		name  string
		scope pipeline.Scope
		want  []string
	}{
		{
			name:  "a go tool's build workflow",
			scope: pipeline.ScopeOf(tool, prepare),
			want:  slices.Concat([]string{"tools"}, signing, []string{"notary", "GOFLAGS", "config", "checkout"}),
		},
		{
			name:  "a go tool's publishing workflow",
			scope: pipeline.ScopeOf(tool, []config.Block{config.BlockGitHubRelease, config.BlockTap}),
			want:  []string{"tools", "config", "github", "tap"},
		},
		{name: "a build alone", scope: pipeline.ScopeOf(tool, []config.Block{config.BlockBuild}), want: []string{"tools", "GOFLAGS", "config", "checkout"}},
		{
			name:  "a build alone, an app embedded, which it signs",
			scope: pipeline.ScopeOf(embedded, []config.Block{config.BlockBuild}),
			want:  slices.Concat([]string{"tools"}, signing, []string{"GOFLAGS", "config", "checkout"}),
		},
		{name: "notarise alone", scope: pipeline.ScopeOf(tool, []config.Block{config.BlockNotarise}), want: []string{"tools", "notary", "config"}},
		{
			name:  "an App Store app's build workflow, given files",
			scope: pipeline.ScopeOf(app, []config.Block{config.BlockArchive, config.BlockKeep}),
			want:  []string{"tools", "worktree files there", "App Store Mac", "config", "App Store app", "checkout", "worktree files"},
		},
		{name: "testflight alone", scope: pipeline.ScopeOf(app, []config.Block{config.BlockTestFlight}), want: []string{"tools", "config", "App Store app"}},
		{name: "tap alone, which reads what GitHub serves", scope: pipeline.ScopeOf(tool, []config.Block{config.BlockTap}), want: []string{"tools", "config", "github", "tap"}},
		{name: "a project with no process", scope: pipeline.Scope{Project: app, Builds: true}, want: []string{"tools", "worktree files there", "config", "checkout", "worktree files"}},
		{name: "outside a project", scope: pipeline.ScopeOf(config.Project{}, outside), want: slices.Concat([]string{"tools"}, signing, []string{"notary"})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, item := range pipeline.Checks(tt.scope) {
				got = append(got, item.Name)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Checks() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestChecks_APrereleaseAsksTapAloneNothingOfGitHub(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		blocks  []config.Block
		wantErr string
	}{
		{name: "tap alone, which isn't told", blocks: []config.Block{config.BlockTap}},
		{name: "github-release, which uploads it", blocks: []config.Block{config.BlockGitHubRelease, config.BlockTap}, wantErr: " has no remote origin, so press can't tell which GitHub repository the release is in"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Repo.Origin = ""
			j, _ := newJob(t, m, kit, nil)
			j.Project, j.Version = load(t, kit), "1.2.3-rc.1"
			var err error
			for _, item := range pipeline.Checks(pipeline.ScopeOf(j.Project, tt.blocks)) {
				if item.Name == "github" {
					_, err = item.Run(t.Context(), j)
				}
			}

			want := ""
			if tt.wantErr != "" {
				want = m.Repo.Root + tt.wantErr
			}
			if got := fmt.Sprint(err); (err == nil) != (want == "") || (err != nil && got != want) {
				t.Errorf("the github check of 1.2.3-rc.1 for %s = %v, want %q", config.JoinBlocks(tt.blocks), err, want)
			}
		})
	}
}

func TestCheck_TakesTheVersionGivenAlone(t *testing.T) {
	t.Parallel()
	mints := map[string]string{"MINT_NEW_VERSION": "9.9.9", "MINT_VERSION_TAG": "release-9.9.9"}
	none := func() ([]job.Finding, error) { return nil, nil }
	appStore := map[string]func() ([]job.Finding, error){"App Store Mac": none, "App Store app": none}
	tests := []struct {
		name             string
		project          string
		fakes            map[string]func() ([]job.Finding, error)
		given            string
		wantVersion, tag string
	}{
		{name: "none", project: kit, fakes: fakes()},
		{name: "given", project: kit, fakes: fakes(), given: "1.2.3", wantVersion: "1.2.3", tag: "v1.2.3"},
		{name: "given, by the project's tag pattern", project: withTag(kit, "kit-{version}"), fakes: fakes(), given: "1.2.3", wantVersion: "1.2.3", tag: "kit-1.2.3"},
		{name: "an App Store project's, given", project: withTag(ferry, "ferry-{version}"), fakes: appStore, given: "1.2.3", wantVersion: "1.2.3", tag: "ferry-1.2.3"},
		{name: "an App Store project's, none", project: ferry, fakes: appStore},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			signsATrialCopy(m)
			j, _ := newJob(t, m, tt.project, mints)
			m.Repo.Write("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
			m.Repo.Ignore("Config/Local.xcconfig")
			j.Version = tt.given

			if err := checking(tt.fakes).Check(t.Context(), j); err != nil {
				t.Fatalf("Check() error = %v", err)
			}

			if j.Version != tt.wantVersion || j.Tag != tt.tag {
				t.Errorf("Check(%q) with mint's variables set was of %q, tag %q, want %q, tag %q", tt.given, j.Version, j.Tag, tt.wantVersion, tt.tag)
			}
		})
	}
}

func TestCheck_ChangesNothing(t *testing.T) {
	t.Parallel()
	none := func() ([]job.Finding, error) { return nil, nil }
	tests := []struct {
		name    string
		project string
		fakes   map[string]func() ([]job.Finding, error)
		// wantSaid are lines the check items run for real say.
		wantSaid []string
	}{
		{
			name:    "a Developer ID project",
			project: kitWithIncludes,
			fakes:   fakes(),
			wantSaid: []string{
				"  signing keychain  opens, first on the search list",
				"  Developer ID      Example Ltd (ABCDE12345)",
				"  codesign          signs with it, asking nothing",
				"  worktree files    Config/Local.xcconfig, secrets, untracked and ignored",
			},
		},
		{
			name:     "an App Store project",
			project:  ferry,
			fakes:    map[string]func() ([]job.Finding, error){"App Store Mac": none, "App Store app": none},
			wantSaid: []string{"  worktree files    Config/Local.xcconfig, untracked and ignored"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			signsATrialCopy(m)
			j, said := newJob(t, m, tt.project, nil)
			m.Repo.Write("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
			m.Repo.Write("secrets/key.txt", "made-up\n")
			m.Repo.Ignore("Config/Local.xcconfig", "secrets")
			write(t, filepath.Join(j.Machine.Logs, "kit-1.0.0.log"), "an earlier release's log\n")
			chmod(t, j.Machine.Logs, 0o700)
			chmod(t, filepath.Join(j.Machine.Logs, "kit-1.0.0.log"), 0o600)
			// Written as the run begins, so the pruning every run does, check's
			// too, of logs over 30 days old spares it, whatever the real clock.
			if err := os.Chtimes(filepath.Join(j.Machine.Logs, "kit-1.0.0.log"), now, now); err != nil {
				t.Fatal(err)
			}
			home, before, held := entry(t, m.Home), snapshot(t, m.Home, j.Machine.Logs), m.State()
			logsMode, logsBefore := mode(t, j.Machine.Logs), snapshot(t, j.Machine.Logs, "")

			if err := checking(tt.fakes).Check(t.Context(), j); err != nil {
				t.Fatalf("Check() error = %v", err)
			}

			for _, line := range tt.wantSaid {
				if !slices.Contains(said.lines(), line) {
					t.Errorf("Check() said\n%s\nwant %q among it", strings.Join(said.lines(), "\n"), line)
				}
			}
			if after := snapshot(t, m.Home, j.Machine.Logs); !slices.Equal(after, before) {
				t.Errorf("Check() changed the Mac's files:\n%q\nwant\n%q", after, before)
			}
			if after := entry(t, m.Home); after != home {
				t.Errorf("Check() changed the home folder itself: %s, want %s", after, home)
			}
			if after := mode(t, j.Machine.Logs); after != logsMode {
				t.Errorf("Check() changed the logs folder's mode to %v, want %v", after, logsMode)
			}
			ownLog := logs.RunPath(j.Machine.Logs, j.Project.Name, "check", now)
			if added := onlyAdded(t, logsBefore, snapshot(t, j.Machine.Logs, "")); len(added) != 1 || !strings.HasPrefix(added[0], ownLog+" ") {
				t.Errorf("Check() added %q to the logs folder, and kept the logs there as they were, want its own log alone added, %s", added, ownLog)
			}
			if after := m.State(); after != held {
				t.Errorf("Check() changed what the Mac holds:\n%s\nwant\n%s", after, held)
			}
			if left := snapshot(t, j.Temp, ""); len(left) != 0 {
				t.Errorf("Check() left %q in the temporary folder", left)
			}
			for _, argv := range m.Argvs("git") {
				if !slices.Contains([]string{"rev-parse", "status", "ls-files", "check-ignore", "show", "remote"}, argv[1]) {
					t.Errorf("Check() ran %q, which changes the repository", argv)
				}
			}
		})
	}
}

func TestCheck_ReadsTheProjectFromHEADAsAReleaseBuildsIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	signsATrialCopy(m)
	j, said := newJob(t, m, kit, nil)
	edited := strings.Replace(kit, `targets = ["darwin/arm64", "darwin/amd64"]`, `targets = ["darwin/arm64"]`, 1)
	if edited == kit {
		t.Fatal("the edit changed nothing")
	}
	if err := os.WriteFile(filepath.Join(m.Repo.Root, ".press.toml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	m.Repo.Dirty = true

	err := checking(fakes()).Check(t.Context(), j)

	if want := "  config            schema 2 from HEAD, aaaaaaa: kit for darwin/arm64, darwin/amd64; formula"; !slices.Contains(said.lines(), want) {
		t.Errorf("Check() with .press.toml changed said\n%s\nwant HEAD's config, %q", strings.Join(said.lines(), "\n"), want)
	}
	if j.Commit != m.Repo.Head {
		t.Errorf("Check() checks commit %q, want HEAD's, %q, which the tap's template is read from too", j.Commit, m.Repo.Head)
	}
	if e, ok := errors.AsType[*failure.Error](err); !ok || !strings.HasPrefix(e.What, "the checkout has changes") {
		t.Errorf("Check() with .press.toml changed = %v, want the checkout refused", err)
	}
}

func TestCheck_OutsideAProjectChecksTheMacAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	signsATrialCopy(m)
	j, said := newJob(t, m, "", nil)
	j.Repo = nil

	if err := checking(fakes()).Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	want := []string{
		"the Mac",
		"  signing keychain  opens, first on the search list",
		"  Developer ID      Example Ltd (ABCDE12345)",
		"  codesign          signs with it, asking nothing",
		"  notarytool        signs in with App Store Connect key KEY1234567",
	}
	if got := said.lines(); !slices.Equal(got, want) {
		t.Errorf("Check() outside a project said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !exists(filepath.Join(j.Machine.Logs, "press-check-20261126-093000.log")) {
		t.Error("Check() outside a project didn't log to press's own check log")
	}
}

func TestCheck_ASchema1ConfigIsCheckedByItsRouteButTheTap(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	signsATrialCopy(m)
	j, said := newJob(t, m, stitchV1, nil)

	if err := checking(fakes()).Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	for _, want := range []string{
		"  config            schema 1 from HEAD, aaaaaaa: stitch for darwin/arm64, darwin/amd64",
		"  config            schema 1: its blocks run alone, as before; press run needs schema 2 (https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md)",
		"  checkout          clean at aaaaaaa",
		"  github            example/example, from origin",
		"  notarytool        signs in with App Store Connect key KEY1234567",
	} {
		if !slices.Contains(said.lines(), want) {
			t.Errorf("Check() said\n%s\nwant %q among it", strings.Join(said.lines(), "\n"), want)
		}
	}
	if slices.ContainsFunc(said.lines(), func(line string) bool {
		return strings.HasPrefix(line, "  tap ") || strings.HasPrefix(line, "  process ")
	}) {
		t.Errorf("Check() of schema 1 said\n%s\nwant no process, and no tap, which the Python press tells", strings.Join(said.lines(), "\n"))
	}
}

func TestCheck_ToolsMissingFromThePath(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Missing = []string{"gh", "go"}
	j, _ := newJob(t, m, kit, nil)

	err := checking(fakes()).Check(t.Context(), j)

	if err == nil || err.Error() != "press needs go, gh, which aren't on the PATH" {
		t.Errorf("Check() with gh and go missing = %v", err)
	}
}

// snapshot is each file, folder and link below root, but skip and what's in
// it, as entry says it, with what it holds, a link's target.
func snapshot(t *testing.T, root, skip string) []string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case path == skip:
			return filepath.SkipDir
		case path == root:
			return nil
		}
		held := ""
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			held, err = os.Readlink(path)
		case !d.IsDir():
			held = read(t, path)
		}
		entries = append(entries, entry(t, path)+" "+held)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// entry is path, its mode and when it was last changed.
func entry(t *testing.T, path string) string {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return path + " " + info.Mode().String() + " " + info.ModTime().Format(time.RFC3339Nano)
}

func mode(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()
}

// onlyAdded are the entries after holds that before doesn't, each of
// before's held as it was.
func onlyAdded(t *testing.T, before, after []string) []string {
	t.Helper()
	for _, e := range before {
		if !slices.Contains(after, e) {
			t.Errorf("%q changed or went", e)
		}
	}
	return slices.DeleteFunc(slices.Clone(after), func(e string) bool { return slices.Contains(before, e) })
}

// A checkout holding .press.toml that HEAD doesn't, or with no commit yet,
// is refused by press check and press run alike, saying to commit; a ref
// whose commit holds no .press.toml is refused with no such fix.
func TestCheckAndRun_AConfigNotCommittedSaysToCommitIt(t *testing.T) {
	t.Parallel()
	const commitIt = "commit .press.toml: press reads it from the commit it builds"
	const firstCommit = "make the repository's first commit: press builds a commit, never the checkout as it stands"
	old := strings.Repeat("b", 40)
	tests := []struct {
		name string
		// tracked is HEAD's .press.toml, "" for none, beside the checkout's.
		tracked  string
		noCommit bool
		ref      string
		run      func(context.Context, *job.Job) error
		what     string
		fix      string
	}{
		{name: "press check", run: runCheck, what: "HEAD has no .press.toml, so press can't build it", fix: commitIt},
		{name: "press run prepare", run: runPrepare, what: "HEAD has no .press.toml, so press can't build it", fix: commitIt},
		{name: "press check, no commit yet", noCommit: true, run: runCheck, what: "HEAD names no commit to build", fix: firstCommit},
		{name: "press run prepare, no commit yet", noCommit: true, run: runPrepare, what: "HEAD names no commit to build", fix: firstCommit},
		{name: "press run prepare of a ref", tracked: kit, ref: "v0.9.0", run: runPrepare, what: "v0.9.0 has no .press.toml, so press can't build it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, tt.tracked, nil)
			m.Repo.Write(".press.toml", kit)
			m.Repo.Commits[old] = map[string]string{"README.md": "# kit\n"}
			m.Repo.Tags["v0.9.0"] = old
			if tt.noCommit {
				m.On(fakemac.Argv("git", "rev-parse", "-q", "--verify", "HEAD^{commit}"), fakemac.Gives(runner.Result{Code: 1}))
			}
			j.Version, j.Ref = "0.9.0", tt.ref

			err := tt.run(t.Context(), j)

			refusedWith(t, err, tt.what, tt.fix)
		})
	}
}

func runCheck(ctx context.Context, j *job.Job) error { return checking(fakes()).Check(ctx, j) }

func runPrepare(ctx context.Context, j *job.Job) error {
	return (&recorder{}).tables(nil, nil).Run(ctx, j, "prepare")
}
