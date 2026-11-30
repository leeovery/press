package pipeline

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/release"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/work"
)

// configFile is a project's config, at the top of its repository.
const configFile = ".press.toml"

// tables are the step and check tables the verbs run: the real ones, or a
// test's.
type tables struct {
	plan   func(config.Project) []Step
	checks func(config.Project) []CheckItem
}

func realTables() tables { return tables{plan: Plan, checks: Checks} }

// Check checks this Mac can sign and notarise, and, in a project, its
// config, its checkout, the files its worktree needs and its tap, saying
// what it found. It changes nothing.
func Check(ctx context.Context, j *job.Job) error { return realTables().check(ctx, j) }

// Prepare builds the version j asks for from HEAD, or j.Ref, with that
// commit's config, and runs each later step of its pipeline, the check
// items first: mint's pre_tag.
func Prepare(ctx context.Context, j *job.Job) error { return realTables().prepare(ctx, j) }

// Alone runs one step, verb: build as prepare would, any other on what's
// built, or, for sign and verify given j.Folder, on the parts found there.
func Alone(ctx context.Context, j *job.Job, verb Verb) error { return realTables().alone(ctx, j, verb) }

// Upload uploads the kept release of the version j asks for, building its
// tag again where what's kept doesn't fit it: mint's post_release.
func Upload(ctx context.Context, j *job.Job) error { return realTables().upload(ctx, j) }

func (t tables) check(ctx context.Context, j *job.Job) error {
	if err := headProjectIfAny(ctx, j); err != nil {
		return err
	}
	if j.Version != "" {
		if err := tagVersion(j, "check"); err != nil {
			return err
		}
	}
	if err := openLog(j, logs.AnnounceNothing, "check"); err != nil {
		return err
	}
	return runChecks(ctx, j, t.checks(j.Project), j.Log.Say)
}

// headProjectIfAny reads HEAD's config, where press runs in a project, and
// has j check HEAD, as a release builds it: the template too is read from
// there. Outside a project, press check checks the Mac alone.
func headProjectIfAny(ctx context.Context, j *job.Job) error {
	if j.Repo == nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(j.Repo.Root, configFile)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	commit, err := j.Repo.Commit(ctx, "HEAD")
	if err != nil {
		return err
	}
	p, err := projectAt(ctx, j, commit, "HEAD")
	if err != nil {
		return err
	}
	j.Commit = commit
	useProject(j, p)
	return nil
}

func (t tables) prepare(ctx context.Context, j *job.Job) error {
	if err := t.buildable(ctx, j, "prepare"); err != nil {
		return err
	}
	return t.run(ctx, j)
}

// buildable readies j, for verb, to build the version it asks for from its
// ref: the commit the ref names, that commit's config, the version resolved
// and the release's log open.
func (t tables) buildable(ctx context.Context, j *job.Job, verb string) error {
	if err := needProject(j); err != nil {
		return err
	}
	ref := cmp.Or(j.Ref, "HEAD")
	commit, err := j.Repo.Commit(ctx, ref)
	if err != nil {
		return err
	}
	j.Commit = commit
	p, err := projectAt(ctx, j, commit, ref)
	if err != nil {
		return err
	}
	useProject(j, p)
	if err := resolveVersion(ctx, j, verb); err != nil {
		return err
	}
	return openLog(j, logs.AnnounceHeader, "")
}

// run holds the work folder, checks quietly, then runs each step of the
// plan. A failure once the build has set the work folder up drops what this
// run built: one before leaves it, as an earlier build's.
func (t tables) run(ctx context.Context, j *job.Job) error {
	release, err := j.Work.Take(j.Holds, j.PID, j.Alive, j.Log.Say)
	if err != nil {
		return err
	}
	defer release()
	if err := runChecks(ctx, j, t.checks(j.Project), quiet); err != nil {
		return err
	}
	for _, step := range t.plan(j.Project) {
		err := step.Run(ctx, j)
		if _, before := errors.AsType[beforeSetUpError](err); err != nil && !before {
			drop(ctx, j)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// drop removes what a failed run built, saying so, or saying why it
// couldn't: the run's own failure is what it fails with.
func drop(ctx context.Context, j *job.Job) {
	ctx = context.WithoutCancel(ctx)
	if j.Project.Route() == config.RouteAppStore {
		if err := j.Work.Clear(ctx, j.Repo); err != nil {
			j.Log.Sayf("Couldn't remove what this run built, in %s: %v", j.Work.Root, err)
			return
		}
		j.Log.Sayf("Removed what this run built, in %s.", j.Work.Root)
		return
	}
	if err := j.Work.DropBuilt(ctx, j.Repo); err != nil {
		j.Log.Sayf("Couldn't remove what this run built and its worktree, %s: %v", j.Work.Tree, err)
		return
	}
	j.Log.Sayf("Removed what this run built and its worktree, %s.", j.Work.Tree)
}

func (t tables) alone(ctx context.Context, j *job.Job, verb Verb) error {
	if verb == VerbBuild {
		if err := t.buildable(ctx, j, string(verb)); err != nil {
			return err
		}
		return t.step(ctx, j, verb)
	}
	if err := needProject(j); err != nil {
		return err
	}
	p, err := checkoutProject(j)
	if err != nil {
		return err
	}
	useProject(j, p)
	if _, found := stepOf(t.plan(p), verb); !found {
		return failure.Fail(
			fmt.Sprintf("press %s doesn't apply to an App Store project: Xcode signs the app as it archives it, and App Store Connect checks it once it's uploaded", verb),
			"press prepare archives and keeps it; press upload sends it",
		)
	}
	if j.Folder != "" {
		return inFolder(ctx, j, verb)
	}
	if err := builtProject(j); err != nil {
		return err
	}
	state, err := j.Work.Load()
	if err != nil {
		return err
	}
	j.Version = state.Version
	if err := openLog(j, logs.AnnounceHeader, ""); err != nil {
		return err
	}
	return t.step(ctx, j, verb)
}

// step holds the work folder and runs the step verb of j's plan, the check
// items quietly first where it needs them.
func (t tables) step(ctx context.Context, j *job.Job, verb Verb) error {
	s, found := stepOf(t.plan(j.Project), verb)
	if !found {
		return failure.Failf("%s's pipeline has no step %s", j.Project.Name, verb)
	}
	release, err := j.Work.Take(j.Holds, j.PID, j.Alive, j.Log.Say)
	if err != nil {
		return err
	}
	defer release()
	if s.NeedsPreflight(j.Project) {
		if err := runChecks(ctx, j, t.checks(j.Project), quiet); err != nil {
			return err
		}
	}
	return s.Run(ctx, j)
}

// inFolder runs verb on the parts .press.toml lists found in j.Folder, with
// a log of its own and the work folder left alone.
func inFolder(ctx context.Context, j *job.Job, verb Verb) error {
	run, found := folderSteps()[verb]
	if !found {
		return failure.Failf("press %s takes no folder", verb)
	}
	folder := j.Folder
	if !filepath.IsAbs(folder) {
		folder = filepath.Join(j.Dir, folder)
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return failure.Fail(folder+" isn't a folder", "")
	}
	j.Folder = folder
	if err := openLog(j, logs.AnnounceHeader, string(verb)); err != nil {
		return err
	}
	return run(ctx, j)
}

// builtProject has j use the config of what's built, in its worktree, so a
// step runs with the config of the commit built. An App Store project keeps
// the checkout's, its state saying what's built.
func builtProject(j *job.Job) error {
	if j.Project.Route() == config.RouteAppStore {
		return nil
	}
	path := filepath.Join(j.Work.Tree, configFile)
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return failure.Fail("nothing is built in "+j.Work.Root, "press build <version> builds it")
	}
	if err != nil {
		return fmt.Errorf("read what's built: %w", err)
	}
	p, err := config.LoadProject(path, text)
	if err != nil {
		return err
	}
	useProject(j, p)
	return nil
}

func (t tables) upload(ctx context.Context, j *job.Job) error {
	if err := uploadable(ctx, j); err != nil {
		return err
	}
	if j.Project.Route() == config.RouteAppStore {
		return appstore.Upload(ctx, j, t.rebuild)
	}
	return release.Upload(ctx, j, release.Tell, t.rebuild)
}

// uploadable readies j to upload the release it asks for: its version and
// tag, resolved as its route has them, by the checkout's config; then that
// tag's config and commit, so the tag, the config and the commit agree; and
// the release's log open.
func uploadable(ctx context.Context, j *job.Job) error {
	if err := needProject(j); err != nil {
		return err
	}
	p, err := checkoutProject(j)
	if err != nil {
		return err
	}
	useProject(j, p)
	if err := resolveVersion(ctx, j, "upload"); err != nil {
		return err
	}
	if err := useTagConfig(ctx, j); err != nil {
		return err
	}
	return openLog(j, logs.AnnounceHeader, "")
}

// useTagConfig has j use the config of j.Tag, and its commit, where it
// names one holding a .press.toml; else the checkout's config, and no
// commit, as the Python press had it. A tag whose config ships by another
// route than the checkout's, or tags the version otherwise, is refused: its
// version and tag were resolved the checkout's way.
func useTagConfig(ctx context.Context, j *job.Job) error {
	commit, text, err := tagConfig(ctx, j)
	if err != nil || commit == "" {
		return err
	}
	p, err := config.LoadProject(j.Tag+":"+configFile, []byte(text))
	if err != nil {
		return err
	}
	if p.Route() != j.Project.Route() {
		return failure.Fail(
			fmt.Sprintf("%s's .press.toml ships by the %s route, the checkout's by the %s route: the route changed since that release, so press can't tell its version and tag the checkout's way", j.Tag, p.Route(), j.Project.Route()),
			"upload it from a checkout of "+j.Tag+", whose .press.toml is the release's",
		)
	}
	if theirs := version.Tag(p.Tag, j.Version); theirs != j.Tag {
		return failure.Fail(
			fmt.Sprintf("%s's .press.toml tags %s as %s, the checkout's as %s: the tag pattern changed since that release", j.Tag, j.Version, theirs, j.Tag),
			"upload it from a checkout of "+theirs+", whose .press.toml is the release's",
		)
	}
	useProject(j, p)
	j.Commit = commit
	return nil
}

// tagConfig is the commit j.Tag names, resolved once, and the .press.toml
// it holds: no commit where there's no tag, or it holds none.
func tagConfig(ctx context.Context, j *job.Job) (commit, text string, err error) {
	tagged, err := j.Tagged(ctx)
	if err != nil || !tagged {
		return "", "", err
	}
	if commit, err = j.Repo.Commit(ctx, j.Tag); err != nil {
		return "", "", err
	}
	text, found, err := j.Repo.Show(ctx, commit, configFile)
	if err != nil || !found {
		return "", "", err
	}
	return commit, text, nil
}

// rebuild builds j's tag again, from j.Commit, the tag's commit whose config
// j has. With no commit it's refused, saying why: the release has no tag,
// the tag isn't made, or it holds no .press.toml, as the Python press
// refused it, as the checkout's config isn't the one the release was built
// with.
func (t tables) rebuild(ctx context.Context, j *job.Job) error {
	if j.Commit == "" {
		return cantRebuild(ctx, j)
	}
	again := *j
	again.Ref, again.Tag = j.Tag, ""
	return t.run(ctx, &again)
}

// cantRebuild says why j's release, with no tag's commit, can't be built
// again.
func cantRebuild(ctx context.Context, j *job.Job) error {
	tagged, err := j.Tagged(ctx)
	switch {
	case err != nil:
		return err
	case j.Tag == "":
		return failure.Fail("the release has no tag, so press can't build it again", "name the release, as press upload <version>, so press knows its tag")
	case !tagged:
		return failure.Fail("there's no tag "+j.Tag+", so press can't build the release again", "name a version that's tagged; a release tagged before .press.toml's tag pattern changed uploads from a checkout of its tag")
	}
	return failure.Fail(j.Tag+" has no .press.toml, so press can't build it again: the checkout's isn't the config it was released with", "")
}

// needProject refuses a run outside a project's repository.
func needProject(j *job.Job) error {
	if j.Repo == nil {
		return failure.Fail("press runs in a project's git repository", "cd into one")
	}
	if _, err := os.Stat(filepath.Join(j.Repo.Root, configFile)); err != nil {
		return &failure.Error{Kind: failure.KindConfig, What: j.Repo.Root + " has no .press.toml saying what press builds and ships"}
	}
	return nil
}

// checkoutProject is the config in the checkout.
func checkoutProject(j *job.Job) (config.Project, error) {
	path := filepath.Join(j.Repo.Root, configFile)
	text, err := os.ReadFile(path)
	if err != nil {
		return config.Project{}, &failure.Error{Kind: failure.KindConfig, What: "can't read " + path, Err: err}
	}
	return config.LoadProject(path, text)
}

// projectAt is the config of commit, the commit ref names, said as ref's.
func projectAt(ctx context.Context, j *job.Job, commit, ref string) (config.Project, error) {
	text, found, err := j.Repo.Show(ctx, commit, configFile)
	if err != nil {
		return config.Project{}, err
	}
	if !found {
		return config.Project{}, &failure.Error{Kind: failure.KindConfig, What: ref + " has no .press.toml, so press can't build it"}
	}
	return config.LoadProject(ref+":"+configFile, []byte(text))
}

// useProject has j work on p, in p's work folder, its repository leaving
// p's bookkeeping out of the clean check.
func useProject(j *job.Job, p config.Project) {
	j.Project = p
	j.Work = work.New(j.Machine.Cache, p.Name)
	j.Repo.LeaveOut(p.Bookkeeping)
}

// resolveVersion resolves the version and tag j is of, given to verb: the
// version given, tagged by the project's tag pattern; for an App Store
// project given none, the project's own, with no tag.
func resolveVersion(ctx context.Context, j *job.Job, verb string) error {
	if j.Project.Route() == config.RouteAppStore {
		v, tag, err := appstore.ReleaseVersion(ctx, j, verb, j.Version)
		if err != nil {
			return err
		}
		j.Version, j.Tag = v, tag
		return nil
	}
	return tagVersion(j, verb)
}

// tagVersion refuses j's version where it isn't one press releases, given
// to verb, and tags it by the project's tag pattern.
func tagVersion(j *job.Job, verb string) error {
	if err := version.Required(verb, j.Version); err != nil {
		return err
	}
	j.Tag = version.Tag(j.Project.Tag, j.Version)
	return nil
}

// openLog has the run log to its file: the release's, where j is of a
// version, else one of its own for verb. Old logs of the project are pruned,
// and a failure to is said, the run carrying on.
func openLog(j *job.Job, announce logs.Announce, verb string) error {
	name := "press"
	if !j.Project.IsZero() {
		name = j.Project.Name
	}
	now := j.Now()
	path := logs.RunPath(j.Machine.Logs, name, verb, now.In(j.Zone))
	if j.Version != "" {
		path = logs.ReleasePath(j.Machine.Logs, name, j.Version)
	}
	if err := j.Log.Open(path, announce, j.Args); err != nil {
		return fmt.Errorf("open the log: %w", err)
	}
	if err := logs.Prune(j.Machine.Logs, name, path, now); err != nil {
		j.Log.Sayf("Couldn't prune old logs: %v", err)
	}
	return nil
}

// stepOf is the step verb of plan.
func stepOf(plan []Step, verb Verb) (Step, bool) {
	i := slices.IndexFunc(plan, func(s Step) bool { return s.Verb == verb })
	if i < 0 {
		return Step{}, false
	}
	return plan[i], true
}

// quiet says nothing, for the check items run before a build.
func quiet(string) {}

// runChecks runs items in order, saying each finding through say under its
// block's header, which is said before its first.
func runChecks(ctx context.Context, j *job.Job, items []CheckItem, say func(string)) error {
	headed := map[Block]bool{}
	for _, item := range items {
		found, err := item.Run(ctx, j)
		if err != nil {
			return err
		}
		for _, f := range found {
			if !headed[item.Block] {
				say(header(j, item.Block))
				headed[item.Block] = true
			}
			say(fmt.Sprintf("  %-18s%s", f.Label, f.Text))
		}
	}
	return nil
}

// header heads block's lines.
func header(j *job.Job, b Block) string {
	if b == BlockProject {
		return j.Project.Name
	}
	return "the Mac"
}
