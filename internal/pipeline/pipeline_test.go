package pipeline_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/work"
)

func load(t *testing.T, text string) config.Project {
	t.Helper()
	p, err := config.LoadProject("t", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func verbs(steps []pipeline.Step) []pipeline.Verb {
	var out []pipeline.Verb
	for _, s := range steps {
		out = append(out, s.Verb)
	}
	return out
}

func TestPlan_DeveloperIDSteps(t *testing.T) {
	t.Parallel()
	embedded := strings.Replace(kit, "[binary]", "[[app]]\npath = \"Notify.app\"\nidentifier = \"com.example.kit.notify\"\nbuild = [\"scripts/notify {dir}\"]\nembed = \"internal/notify/Notify.app.zip\"\n\n[binary]", 1)
	tests := []struct {
		name        string
		text        string
		wantPreflit bool
	}{
		{name: "a binary", text: kit},
		{name: "an embedded app, which the build signs", text: embedded, wantPreflit: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := load(t, tt.text)

			plan := pipeline.Plan(p)

			want := []pipeline.Verb{pipeline.VerbBuild, pipeline.VerbSign, pipeline.VerbNotarise, pipeline.VerbStaple, pipeline.VerbVerify, pipeline.VerbPackage, pipeline.VerbSum, pipeline.VerbKeep}
			if got := verbs(plan); !slices.Equal(got, want) {
				t.Errorf("Plan() = %q, want %q", got, want)
			}
			for _, s := range plan {
				if got := s.NeedsPreflight(p); got != (tt.wantPreflit && s.Verb == pipeline.VerbBuild) {
					t.Errorf("%s needs the check items first: %v", s.Verb, got)
				}
			}
		})
	}
}

func TestPlan_AppStoreSteps(t *testing.T) {
	t.Parallel()
	p := load(t, ferry)

	plan := pipeline.Plan(p)

	if got, want := verbs(plan), []pipeline.Verb{pipeline.VerbBuild, pipeline.VerbKeep}; !slices.Equal(got, want) {
		t.Errorf("Plan() = %q, want %q", got, want)
	}
	if !plan[0].NeedsPreflight(p) || plan[1].NeedsPreflight(p) {
		t.Error("an App Store build needs the check items first, and keeping doesn't")
	}
}

func TestAlone_AVerbThatDoesntApplySaysWhy(t *testing.T) {
	t.Parallel()
	for _, verb := range []pipeline.Verb{pipeline.VerbSign, pipeline.VerbNotarise, pipeline.VerbStaple, pipeline.VerbVerify, pipeline.VerbPackage, pipeline.VerbSum} {
		t.Run(string(verb), func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, ferry, nil)

			err := pipeline.Alone(t.Context(), j, verb)

			e, ok := errors.AsType[*failure.Error](err)
			want := "press " + string(verb) + " doesn't apply to an App Store project: Xcode signs the app as it archives it, and App Store Connect checks it once it's uploaded"
			if !ok || e.What != want || e.Fix != "press prepare archives and keeps it; press upload sends it" || failure.ExitCode(err) != 1 {
				t.Errorf("Alone(%s) = %v, want %q", verb, err, want)
			}
		})
	}
}

// recorder notes what each step and check item ran, in order.
type recorder struct{ ran []string }

func (r *recorder) step(verb pipeline.Verb, err error) job.StepFunc {
	return func(context.Context, *job.Job) error {
		r.ran = append(r.ran, string(verb))
		return err
	}
}

func (r *recorder) plan(fail pipeline.Verb, err error, build job.StepFunc) func(config.Project) []pipeline.Step {
	return func(p config.Project) []pipeline.Step {
		var steps []pipeline.Step
		for _, s := range pipeline.Plan(p) {
			var stepErr error
			if s.Verb == fail {
				stepErr = err
			}
			run := r.step(s.Verb, stepErr)
			if s.Verb == pipeline.VerbBuild && build != nil {
				record := run
				run = func(ctx context.Context, j *job.Job) error {
					if err := build(ctx, j); err != nil {
						return err
					}
					return record(ctx, j)
				}
			}
			s.Run = run
			steps = append(steps, s)
		}
		return steps
	}
}

func (r *recorder) checks(err error) func(config.Project) []pipeline.CheckItem {
	return func(config.Project) []pipeline.CheckItem {
		return []pipeline.CheckItem{{
			Name: "preflight", Block: pipeline.BlockMac, Applies: func(config.Project) bool { return true },
			Run: func(context.Context, *job.Job) ([]job.Finding, error) {
				r.ran = append(r.ran, "preflight")
				return []job.Finding{{Label: "preflight", Text: "said only by press check"}}, err
			},
		}}
	}
}

func TestPrepare_RunsEachStepInOrder(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	r := &recorder{}

	err := pipeline.WithTables(r.plan("", nil, nil), r.checks(nil)).Prepare(t.Context(), j)

	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	want := []string{"preflight", "build", "sign", "notarise", "staple", "verify", "package", "sum", "keep"}
	if !slices.Equal(r.ran, want) {
		t.Errorf("Prepare() ran %q, want %q", r.ran, want)
	}
	if j.Version != "1.2.3" || j.Tag != "v1.2.3" || j.Work != work.New(j.Machine.Cache, "kit") {
		t.Errorf("Prepare() was of %s, tag %s, in %s, want 1.2.3, v1.2.3, in kit's work folder", j.Version, j.Tag, j.Work.Home)
	}
	log := filepath.Join(j.Machine.Logs, "kit-1.2.3.log")
	if got := said.lines()[0]; !strings.HasPrefix(got, "== press prepare, ") || !strings.HasSuffix(got, ", logged to "+log) {
		t.Errorf("Prepare() said first %q, want the header of %s", got, log)
	}
	if exists(j.Work.Lock) {
		t.Error("Prepare() left the work folder locked")
	}
	if slices.Contains(said.lines(), "  preflight         said only by press check") {
		t.Error("Prepare() said what the check items found, which it runs quietly")
	}
}

func TestPrepare_AFailureAfterBuildingDropsWhatItBuilt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	r := &recorder{}
	refused := errors.New("notarytool refused it")
	build := func(_ context.Context, j *job.Job) error {
		write(t, filepath.Join(j.Work.Apps, "kit.app", "Contents", "Info.plist"), "{}")
		write(t, filepath.Join(j.Work.Tree, "main.go"), "package main\n")
		return j.Work.Save(work.State{Version: j.Version, Commit: fakemac.Commit, Ref: "HEAD", Head: true})
	}

	err := pipeline.WithTables(r.plan(pipeline.VerbNotarise, refused, build), r.checks(nil)).Prepare(t.Context(), j)

	if !errors.Is(err, refused) {
		t.Fatalf("Prepare() error = %v, want the failed step's", err)
	}
	if exists(j.Work.Apps) || exists(j.Work.Tree) {
		t.Error("after a failed notarise, what this run built is there")
	}
	if !exists(j.Work.StateFile) {
		t.Error("after a failed notarise, the state is gone")
	}
	if want := "Removed what this run built and its worktree, " + j.Work.Tree + "."; !slices.Contains(said.lines(), want) {
		t.Errorf("Prepare() said %q, want %q among it", said.lines(), want)
	}
	if exists(j.Work.Lock) {
		t.Error("a failed Prepare() left the work folder locked")
	}
}

func TestPrepare_AFailureBeforeBuildingLeavesAnEarlierBuild(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	earlier := filepath.Join(work.New(j.Machine.Cache, "kit").Apps, "kit.app", "Contents", "Info.plist")
	write(t, earlier, "{}")
	r := &recorder{}
	locked := errors.New("the signing keychain doesn't open")

	err := pipeline.WithTables(r.plan("", nil, nil), r.checks(locked)).Prepare(t.Context(), j)

	if !errors.Is(err, locked) || !slices.Equal(r.ran, []string{"preflight"}) {
		t.Fatalf("Prepare() = %v, having run %q, want the check's failure, and no step run", err, r.ran)
	}
	if !exists(earlier) {
		t.Error("a failure before building removed an earlier build's app")
	}
}

func TestPrepare_ABuildRefusedBeforeItSetsUpLeavesAnEarlierBuild(t *testing.T) {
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

	err := pipeline.WithTables(r.plan("", nil, refuse), r.checks(nil)).Prepare(t.Context(), j)

	if e, ok := errors.AsType[*failure.Error](err); !ok || e.What != "the checkout has changes" {
		t.Fatalf("Prepare() of a checkout with changes = %v, want the refusal", err)
	}
	if !exists(earlier) || !exists(w.Tree) {
		t.Error("a build refused before it set the work folder up removed an earlier build")
	}
	if slices.ContainsFunc(said.lines(), func(line string) bool { return strings.HasPrefix(line, "Removed what this run built") }) {
		t.Errorf("Prepare() said %q, want nothing removed", said.lines())
	}
}

func TestPrepare_RefusesAVersionThatIsntOne(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	j.Version = "latest"
	r := &recorder{}

	err := pipeline.WithTables(r.plan("", nil, nil), r.checks(nil)).Prepare(t.Context(), j)

	if err == nil || err.Error() != "latest isn't a version, as 1.2.3 or 1.2.3-check" || len(r.ran) != 0 {
		t.Errorf("Prepare(latest) = %v, having run %q", err, r.ran)
	}
}

func TestPrepare_ReadsNoMintVariable(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, map[string]string{"MINT_NEW_VERSION": "1.2.3", "MINT_VERSION_TAG": "v1.2.3"})
	r := &recorder{}

	err := pipeline.WithTables(r.plan("", nil, nil), r.checks(nil)).Prepare(t.Context(), j)

	refusedWith(t, err, "no version", "give it, as press prepare 1.2.3")
	if len(r.ran) != 0 {
		t.Errorf("Prepare() with no version given ran %q, want nothing run", r.ran)
	}
}

func TestPrepare_TagsTheVersionGivenByThePatternAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, withTag(kit, "kit-{version}"), map[string]string{"MINT_NEW_VERSION": "9.9.9", "MINT_VERSION_TAG": "release-9.9.9"})
	j.Version = "1.2.3"
	r := &recorder{}

	if err := pipeline.WithTables(r.plan("", nil, nil), r.checks(nil)).Prepare(t.Context(), j); err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}

	if j.Version != "1.2.3" || j.Tag != "kit-1.2.3" {
		t.Errorf("Prepare(1.2.3) under kit-{version}, mint's variables set, was of %s, tag %s, want 1.2.3, kit-1.2.3", j.Version, j.Tag)
	}
}

func TestPrepare_BuildsARefWithItsConfig(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	old := strings.Repeat("b", 40)
	m.Repo.Commits[old] = map[string]string{".press.toml": strings.Replace(kit, `name = "kit"`, `name = "oldkit"`, 1)}
	m.Repo.Tags["v1.0.0"] = old
	j.Version, j.Ref = "1.0.0", "v1.0.0"
	r := &recorder{}

	if err := pipeline.WithTables(r.plan("", nil, nil), r.checks(nil)).Prepare(t.Context(), j); err != nil {
		t.Fatalf("Prepare(1.0.0, v1.0.0) error = %v", err)
	}

	if j.Project.Name != "oldkit" || j.Project.Source != "v1.0.0:.press.toml" {
		t.Errorf("Prepare(1.0.0, v1.0.0) built %s from %s, want oldkit, from v1.0.0's config", j.Project.Name, j.Project.Source)
	}
}

func TestPrepare_BuildsTheCommitWhoseConfigItRead(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	j.Version = "1.2.3"
	newKit := strings.Replace(kit, `name = "kit"`, `name = "newkit"`, 1)
	moved := m.Repo.Child(fakemac.Commit, strings.Repeat("c", 40), map[string]string{".press.toml": newKit})
	r := &recorder{}
	moveHead := func(config.Project) []pipeline.CheckItem {
		return []pipeline.CheckItem{{
			Name: "moves HEAD", Block: pipeline.BlockMac, Applies: func(config.Project) bool { return true },
			Run: func(context.Context, *job.Job) ([]job.Finding, error) {
				m.Repo.Head = moved
				m.Repo.Track(".press.toml", newKit)
				return nil, nil
			},
		}}
	}
	inTree := func(p config.Project) []pipeline.Step {
		steps := r.plan("", nil, nil)(p)
		steps[0].Run = pipeline.InTree(steps[0].Run)
		return steps
	}

	err := pipeline.WithTables(inTree, moveHead).Prepare(t.Context(), j)

	refusedWith(t, err, "HEAD moved from "+fakemac.Commit+", the commit this release builds, to "+moved+", so the tag would name a commit press didn't build", "release again")
	if j.Commit != fakemac.Commit || j.Project.Name != "kit" || len(r.ran) != 0 {
		t.Errorf("Prepare() with HEAD moved = commit %s, config %s, ran %q, want the commit whose config it read, %s, refused unbuilt", j.Commit, j.Project.Name, r.ran, fakemac.Commit)
	}
	if want := []string{"git", "show", fakemac.Commit + ":.press.toml"}; !slices.ContainsFunc(m.Argvs("git"), func(argv []string) bool { return slices.Equal(argv, want) }) {
		t.Errorf("Prepare() ran %q, want the config read from the commit itself, %q", m.Argvs("git"), want)
	}
}

func TestUpload_ARebuildBuildsTheTagsCommitWithItsConfig(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	old := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": strings.Replace(kit, `name = "kit"`, `name = "oldkit"`, 1)})
	m.Repo.Tags["v1.0.0"] = old
	j.Version = "1.0.0"
	r := &recorder{}
	var built job.Job
	build := func(_ context.Context, j *job.Job) error {
		built = *j
		return nil
	}
	tables := pipeline.WithTables(r.plan("", nil, build), r.checks(nil))

	if err := pipeline.Uploadable(t.Context(), j); err != nil {
		t.Fatalf("Uploadable(1.0.0) error = %v", err)
	}
	if err := tables.Rebuild(t.Context(), j); err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}

	if j.Project.Source != "v1.0.0:.press.toml" || j.Commit != old {
		t.Errorf("an upload of v1.0.0 has the config of %s, commit %s, want v1.0.0's, from %s", j.Project.Source, j.Commit, old)
	}
	if built.Project.Name != "oldkit" || built.Commit != old || built.Ref != "v1.0.0" || built.Tag != "" {
		t.Errorf("the rebuild built %s of %s, ref %q, tag %q, want oldkit of %s, ref v1.0.0, untagged", built.Project.Name, built.Commit, built.Ref, built.Tag, old)
	}
}

func TestUpload_TheConfigIsTheTagsByTheCheckoutsPattern(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	released := withTag(kit, "release-{version}")
	j, _ := newJob(t, m, released, nil)
	j.Version = "1.0.0"
	plain := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": strings.Replace(kit, `name = "kit"`, `name = "plainkit"`, 1)})
	patterned := m.Repo.Child(fakemac.Commit, strings.Repeat("c", 40), map[string]string{".press.toml": strings.Replace(released, `name = "kit"`, `name = "releasekit"`, 1)})
	m.Repo.Tags["v1.0.0"], m.Repo.Tags["release-1.0.0"] = plain, patterned

	if err := pipeline.Uploadable(t.Context(), j); err != nil {
		t.Fatalf("Uploadable() error = %v", err)
	}

	if j.Tag != "release-1.0.0" || j.Commit != patterned || j.Project.Name != "releasekit" || j.Version != "1.0.0" {
		t.Errorf("an upload of 1.0.0, tagged release-{version}, = tag %s, commit %s, config %s, version %s, want release-1.0.0's, %s, releasekit, 1.0.0", j.Tag, j.Commit, j.Project.Name, j.Version, patterned)
	}
}

func TestUpload_ReadsNoMintVariable(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, map[string]string{"MINT_NEW_VERSION": "1.0.0", "MINT_VERSION_TAG": "v1.0.0"})
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit})

	err := pipeline.Uploadable(t.Context(), j)

	refusedWith(t, err, "no version", "give it, as press upload 1.2.3")
}

func TestUpload_RefusesATagWhoseConfigTagsTheVersionOtherwise(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, withTag(kit, "kit-{version}"), nil)
	j.Version = "1.0.0"
	m.Repo.Tags["kit-1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit})

	err := pipeline.Uploadable(t.Context(), j)

	refusedWith(t, err,
		"kit-1.0.0's .press.toml tags 1.0.0 as v1.0.0, the checkout's as kit-1.0.0: the tag pattern changed since that release",
		"upload it from a checkout of v1.0.0, whose .press.toml is the release's",
	)
	if j.Commit != "" || j.Project.Tag != "kit-{version}" {
		t.Errorf("a refused upload has commit %q and tag pattern %s, want neither the tag's", j.Commit, j.Project.Tag)
	}
}

func TestUpload_RefusesATagWhoseConfigShipsByAnotherRoute(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": ferry})
	j.Version = "1.0.0"

	err := pipeline.Uploadable(t.Context(), j)

	refusedWith(t, err,
		"v1.0.0's .press.toml ships by the App Store route, the checkout's by the Developer ID route: the route changed since that release, so press can't tell its version and tag the checkout's way",
		"upload it from a checkout of v1.0.0, whose .press.toml is the release's")
	if j.Commit != "" || j.Project.Name != "kit" {
		t.Errorf("a refused upload has commit %q and config %s, want neither the tag's", j.Commit, j.Project.Name)
	}
}

func TestUpload_ARebuildWithNoTagsCommitSaysWhy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		tag      string
		wantWhat string
		wantFix  string
	}{
		{
			name:     "no tag",
			wantWhat: "the release has no tag, so press can't build it again",
			wantFix:  "name the release, as press upload <version>, so press knows its tag",
		},
		{
			name:     "a tag that isn't made",
			tag:      "v9.9.9",
			wantWhat: "there's no tag v9.9.9, so press can't build the release again",
			wantFix:  "name a version that's tagged; a release tagged before .press.toml's tag pattern changed uploads from a checkout of its tag",
		},
		{name: "a tag holding no config", tag: "v1.0.0", wantWhat: "v1.0.0 has no .press.toml, so press can't build it again: the checkout's isn't the config it was released with"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newJob(t, m, kit, nil)
			m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{"VERSION": "1.0.0\n"})
			j.Project, j.Work, j.Tag = load(t, kit), work.New(j.Machine.Cache, "kit"), tt.tag
			r := &recorder{}

			err := pipeline.WithTables(r.plan("", nil, nil), r.checks(nil)).Rebuild(t.Context(), j)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if len(r.ran) != 0 {
				t.Errorf("a refused rebuild ran %q", r.ran)
			}
		})
	}
}

func TestUpload_ATagHoldingNoConfigHasTheCheckoutsAndNoCommit(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newJob(t, m, kit, nil)
	m.Repo.Tags["v1.0.0"] = m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{"VERSION": "1.0.0\n"})
	j.Version = "1.0.0"

	if err := pipeline.Uploadable(t.Context(), j); err != nil {
		t.Fatalf("Uploadable(1.0.0) error = %v", err)
	}

	if j.Project.Source != filepath.Join(m.Repo.Root, ".press.toml") || j.Commit != "" || j.Tag != "v1.0.0" {
		t.Errorf("an upload of a tag without a config has %s's config, commit %q, tag %s, want the checkout's, no commit, v1.0.0", j.Project.Source, j.Commit, j.Tag)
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

	if err := pipeline.WithTables(r.plan("", nil, nil), r.checks(nil)).Alone(t.Context(), j, pipeline.VerbSum); err != nil {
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

	err := pipeline.Alone(t.Context(), j, pipeline.VerbSign)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "nothing is built in "+work.New(j.Machine.Cache, "kit").Root || e.Fix != "press build <version> builds it" {
		t.Errorf("Alone(sign) with nothing built = %v", err)
	}
}

func TestAlone_AFolderIsSignedInPlaceWithALogOfItsOwn(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newJob(t, m, kit, nil)
	if err := os.Mkdir(filepath.Join(m.Repo.Root, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	j.Folder, j.Dev = "build", true

	err := pipeline.Alone(t.Context(), j, pipeline.VerbSign)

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

	err := pipeline.Alone(t.Context(), j, pipeline.VerbKeep)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "press runs in a project's git repository" || e.Fix != "cd into one" {
		t.Errorf("Alone(keep) outside a repository = %v", err)
	}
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

func TestCheck_SaysHowTheMacAndTheProjectStand(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	signsATrialCopy(m)
	j, said := newJob(t, m, kit, nil)
	j.Version = "1.2.3"

	if err := pipeline.WithTables(pipeline.Plan, replacing(fakes())).Check(t.Context(), j); err != nil {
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
		"  checkout          clean at aaaaaaa; v1.2.3 is free",
		"  tap               example/homebrew-tools, packaging/homebrew/kit.rb fills",
	}
	if got := said.lines(); !slices.Equal(got, want) {
		t.Errorf("Check() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if log := read(t, filepath.Join(j.Machine.Logs, "kit-1.2.3.log")); !strings.HasPrefix(log, "== press prepare, ") {
		t.Errorf("Check()'s log begins %q, want its header, which it doesn't say", log)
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
			m.Repo.Untracked("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
			m.Repo.Ignore("Config/Local.xcconfig")
			j.Version = tt.given

			if err := pipeline.WithTables(pipeline.Plan, replacing(tt.fakes)).Check(t.Context(), j); err != nil {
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
			m.Repo.Untracked("Config/Local.xcconfig", "TEAM = ABCDE12345\n")
			m.Repo.Untracked("secrets/key.txt", "made-up\n")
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

			if err := pipeline.WithTables(pipeline.Plan, replacing(tt.fakes)).Check(t.Context(), j); err != nil {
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
				if !slices.Contains([]string{"rev-parse", "status", "ls-files", "check-ignore", "show"}, argv[1]) {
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

	err := pipeline.WithTables(pipeline.Plan, replacing(fakes())).Check(t.Context(), j)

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

	if err := pipeline.WithTables(pipeline.Plan, replacing(fakes())).Check(t.Context(), j); err != nil {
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

func TestCheck_ASchema1ConfigSaysSchema2IsPlanned(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	signsATrialCopy(m)
	v1 := "name = \"stitch\"\n\n[binary]\nidentifier = \"com.example.stitch\"\ntargets = [\"darwin/arm64\", \"darwin/amd64\"]\nbuild = \"go build -o {out} ./cmd/stitch\"\nversion = \"{version}\"\n\n[package]\nname = \"stitch_{version}_{os}_{arch}.tar.gz\"\n"
	j, said := newJob(t, m, v1, nil)

	if err := pipeline.WithTables(pipeline.Plan, replacing(fakes())).Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	for _, want := range []string{
		"  config            schema 1 from HEAD, aaaaaaa: stitch for darwin/arm64, darwin/amd64",
		"  config            schema 1: press reads it as before; schema 2 is in docs/phase-2-plan.md §2.4",
		"  checkout          clean at aaaaaaa",
	} {
		if !slices.Contains(said.lines(), want) {
			t.Errorf("Check() said\n%s\nwant %q among it", strings.Join(said.lines(), "\n"), want)
		}
	}
}

func TestCheck_ToolsMissingFromThePath(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Missing = []string{"gh", "go"}
	j, _ := newJob(t, m, kit, nil)

	err := pipeline.WithTables(pipeline.Plan, replacing(fakes())).Check(t.Context(), j)

	if err == nil || err.Error() != "press needs gh, go, which aren't on the PATH" {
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
