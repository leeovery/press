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
	"strings"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/work"
)

// configFile is a project's config, at the top of its repository.
const configFile = ".press.toml"

// tables are the block and check tables the commands run: the real ones,
// or a test's.
type tables struct {
	steps  func(rebuild job.StepFunc) []Step
	checks func(Scope) []CheckItem
}

func realTables() tables { return tables{steps: Steps, checks: Checks} }

// Check checks this Mac can sign and notarise, and, in a project, its
// config, its process, and what every block of its process needs, its
// checkout among it, saying what it found. It changes nothing.
func Check(ctx context.Context, j *job.Job) error { return realTables().check(ctx, j) }

// Run runs the workflow name of the project's process, its blocks in order,
// checking quietly first what they need: for the build workflow, the last
// command before the tag, what every workflow of the process needs, so what
// publishes after the tag is checked before it too; for any other, what its
// own blocks need.
func Run(ctx context.Context, j *job.Job, name string) error { return realTables().run(ctx, j, name) }

// Alone runs the block b alone: build or archive as a workflow would, any
// other on what's built or kept, or, for sign and verify given j.Folder,
// on the parts found there.
func Alone(ctx context.Context, j *job.Job, b config.Block) error {
	return realTables().alone(ctx, j, b)
}

func (t tables) check(ctx context.Context, j *job.Job) error {
	j.Command = "check"
	if err := headProjectIfAny(ctx, j); err != nil {
		return err
	}
	if !j.Project.IsZero() {
		proc, err := process.Resolve(j.Project, j.Processes)
		if err != nil {
			return err
		}
		j.Process = proc
	}
	if j.Version != "" {
		if err := tagVersion(j); err != nil {
			return err
		}
	}
	if err := openLog(j, logs.AnnounceNothing, "check"); err != nil {
		return err
	}
	return runChecks(ctx, j, t.checks(checked(j)), j.Log.Say)
}

// checked is what press check checks of j: outside a project, the Mac, as
// the Developer ID route's blocks need it; a schema 1 project by its route,
// but for the tap, which the Python press tells; a schema 2 project by the
// blocks of its process, its checkout and worktree files alone where it has
// none.
func checked(j *job.Job) Scope {
	p := j.Project
	switch {
	case p.IsZero():
		return ScopeOf(p, butTheTap(process.Chain(config.RouteDeveloperID)))
	case p.Schema == 1:
		return ScopeOf(p, butTheTap(process.Chain(p.Route())))
	case j.Process.IsZero():
		return Scope{Project: p, Builds: true}
	}
	return ScopeOf(p, j.Process.Blocks(p.Route()))
}

// butTheTap is blocks without tap.
func butTheTap(blocks []config.Block) []config.Block {
	return slices.DeleteFunc(blocks, func(b config.Block) bool { return b == config.BlockTap })
}

// headProjectIfAny reads HEAD's config, where press runs in a project, and
// has j check HEAD, as a release builds it: the template too is read from
// there. Outside a project, press check checks the Mac alone.
func headProjectIfAny(ctx context.Context, j *job.Job) error {
	if j.Repo == nil {
		return nil
	}
	p, commit, err := HeadProject(ctx, j.Repo)
	if err != nil || p.IsZero() {
		return err
	}
	j.Commit = commit
	useProject(j, p)
	return nil
}

// HeadProject is the config HEAD holds in repo, as press check reads it,
// and HEAD's commit: the zero Project where the checkout has no
// .press.toml, so it's no project's.
func HeadProject(ctx context.Context, repo *gitrepo.Repo) (config.Project, string, error) {
	if !holdsConfig(repo) {
		return config.Project{}, "", nil
	}
	commit, err := repo.Commit(ctx, "HEAD")
	if err != nil {
		return config.Project{}, "", err
	}
	p, err := projectAt(ctx, repo, commit, "HEAD")
	if err != nil {
		return config.Project{}, "", err
	}
	return p, commit, nil
}

func (t tables) run(ctx context.Context, j *job.Job, name string) error {
	j.Command = "run " + name
	w, err := runnable(ctx, j, name)
	if err != nil {
		return err
	}
	if w.Builds() {
		return t.building(ctx, j, w.Blocks, checkedBefore(j.Process, w, j.Project.Route()))
	}
	return t.notBuilding(ctx, j, w)
}

// notBuilding runs w, a workflow that doesn't build, having checked quietly
// what its blocks need: those on what's built first, holding the work
// folder across them; then the publishing ones, on the tag's config,
// holding none.
func (t tables) notBuilding(ctx context.Context, j *job.Job, w process.Workflow) error {
	if err := runChecks(ctx, j, t.checks(ScopeOf(j.Project, w.Blocks)), quiet); err != nil {
		return err
	}
	at := slices.IndexFunc(w.Blocks, process.Publishes)
	if at < 0 {
		return t.holding(ctx, j, w.Blocks)
	}
	if at > 0 {
		if err := t.holding(ctx, j, w.Blocks[:at]); err != nil {
			return err
		}
		if err := useTagConfigFor(ctx, j, w, "the build's"); err != nil {
			return err
		}
	}
	for _, b := range w.Blocks[at:] {
		if err := t.step(ctx, j, b); err != nil {
			return err
		}
	}
	return nil
}

// holding runs blocks, which work on what's built, holding the work folder
// across them, so no other press takes it between one and the next.
func (t tables) holding(ctx context.Context, j *job.Job, blocks []config.Block) error {
	release, err := j.Work.Take(j.Holds, j.PID, j.Alive, j.Log.Say)
	if err != nil {
		return err
	}
	defer release()
	for _, b := range blocks {
		s, err := t.stepOf(b)
		if err == nil {
			err = s.Run(ctx, j)
		}
		if err != nil {
			return built(j, err)
		}
	}
	return nil
}

// checkedBefore are the blocks whose needs are checked before w, a workflow
// of proc that builds, runs: every workflow's, where w is the build
// workflow, which runs before the tag, and the release's publishing after
// it; else w's own, as a workflow that builds and keeps nothing releases
// nothing.
func checkedBefore(proc process.Process, w process.Workflow, route config.Route) []config.Block {
	if bw, ok := proc.BuildWorkflow(); ok && bw.Name == w.Name {
		return proc.Blocks(route)
	}
	return w.Blocks
}

// runnable readies j to run the workflow name of its project's process:
// the config of the commit the run starts from, HEAD's or the ref's, and
// its process; the version given and its tag; then, for a workflow that
// builds, that commit; for one of publishing blocks alone, the tag's config
// and commit; for any other, the config built, as its blocks work on
// what's built till the first that publishes, which takes the tag's; and
// the release's log open.
func runnable(ctx context.Context, j *job.Job, name string) (process.Workflow, error) {
	if err := needProject(j); err != nil {
		return process.Workflow{}, err
	}
	ref := cmp.Or(j.Ref, "HEAD")
	commit, err := j.Repo.Commit(ctx, ref)
	if err != nil {
		return process.Workflow{}, err
	}
	p, err := projectAt(ctx, j.Repo, commit, ref)
	if err != nil {
		return process.Workflow{}, err
	}
	proc, err := processOf(p, j.Processes)
	if err != nil {
		return process.Workflow{}, err
	}
	w, err := workflowOf(j, p, proc, name)
	if err != nil {
		return process.Workflow{}, err
	}
	j.Process = proc
	useProject(j, p)
	if err := tagVersion(j); err != nil {
		return process.Workflow{}, err
	}
	switch {
	case w.Builds():
		j.Commit = commit
	case w.PublishesAlone():
		err = useTagConfigFor(ctx, j, w, "HEAD's")
	default:
		err = builtVersion(j)
	}
	if err != nil {
		return process.Workflow{}, err
	}
	return w, openLog(j, logs.AnnounceHeader, "")
}

// processOf is p's process, refused where p has none for press run to run:
// schema 1, or schema 2 naming no process and writing no workflows.
func processOf(p config.Project, ps config.Processes) (process.Process, error) {
	if p.Schema == 1 {
		first := config.BlockBuild
		if p.Route() == config.RouteAppStore {
			first = config.BlockArchive
		}
		return process.Process{}, &failure.Error{
			Kind: failure.KindConfig,
			What: p.Source + " is schema 1, which has no process: press run needs schema 2",
			Fix:  fmt.Sprintf("move it to schema 2, naming a process or writing [workflows] (%s); or run its blocks alone, from press %s <version>", failure.Doc("reference/press-toml.md"), first),
		}
	}
	proc, err := process.Resolve(p, ps)
	if err != nil {
		return process.Process{}, err
	}
	if proc.IsZero() {
		return process.Process{}, &failure.Error{
			Kind: failure.KindConfig,
			What: p.Source + " has no process, so press run has nothing to run",
			Fix:  `name one in processes.toml, as process = "go-tool", or write [workflows] of its own (` + failure.Doc("reference/processes-toml.md") + ")",
		}
	}
	return proc, nil
}

// workflowOf is proc's workflow name, refused as a usage error where proc
// lacks it, or j asks what it can't do: a ref is for a workflow that
// builds, and --dry-run for one of publishing blocks alone.
func workflowOf(j *job.Job, p config.Project, proc process.Process, name string) (process.Workflow, error) {
	w, found := proc.Find(name)
	switch {
	case !found:
		return w, &failure.Error{
			Kind: failure.KindUsage,
			What: fmt.Sprintf("%s's process has no workflow %s", p.Name, name),
			Fix:  "name one it has: " + strings.Join(proc.Names(), ", "),
		}
	case j.Ref != "" && !w.Builds():
		return w, failure.Usagef("a ref is for a workflow that builds, and %s doesn't", name)
	case j.DryRun && !w.PublishesAlone():
		i := slices.IndexFunc(w.Blocks, func(b config.Block) bool { return !process.Publishes(b) })
		return w, failure.Usagef("--dry-run is for a workflow of publishing blocks alone, and %s holds %s", name, w.Blocks[i])
	}
	return w, nil
}

// hold takes the work folder for blocks, which build, and checks quietly
// what they need, returning what lets the folder go.
func (t tables) hold(ctx context.Context, j *job.Job, blocks []config.Block) (func(), error) {
	release, err := j.Work.Take(j.Holds, j.PID, j.Alive, j.Log.Say)
	if err != nil {
		return nil, err
	}
	if err := runChecks(ctx, j, t.checks(ScopeOf(j.Project, blocks)), quiet); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// building runs blocks, a workflow that builds, holding the work folder,
// having checked quietly what checked, the blocks it's run for, need. A
// failure once the build has set the work folder up drops what this run
// built: one before leaves it, as an earlier build's.
func (t tables) building(ctx context.Context, j *job.Job, blocks, checked []config.Block) error {
	release, err := t.hold(ctx, j, checked)
	if err != nil {
		return err
	}
	defer release()
	for _, b := range blocks {
		s, err := t.stepOf(b)
		if err == nil {
			err = s.Run(ctx, j)
		}
		if _, before := errors.AsType[beforeSetUpError](err); err != nil && !before {
			drop(ctx, j)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// buildAlone runs b, a block that builds, alone, holding the work folder.
// A failure leaves what it built.
func (t tables) buildAlone(ctx context.Context, j *job.Job, b config.Block) error {
	s, err := t.stepOf(b)
	if err != nil {
		return err
	}
	release, err := t.hold(ctx, j, []config.Block{b})
	if err != nil {
		return err
	}
	defer release()
	return s.Run(ctx, j)
}

// step runs the block b, holding the work folder where it holds it.
func (t tables) step(ctx context.Context, j *job.Job, b config.Block) error {
	s, err := t.stepOf(b)
	if err != nil {
		return err
	}
	if !s.Holds {
		return built(j, s.Run(ctx, j))
	}
	release, err := j.Work.Take(j.Holds, j.PID, j.Alive, j.Log.Say)
	if err != nil {
		return err
	}
	defer release()
	return built(j, s.Run(ctx, j))
}

// stepOf is the block b as t runs it, its rebuild t's.
func (t tables) stepOf(b config.Block) (Step, error) {
	steps := t.steps(t.rebuild)
	i := slices.IndexFunc(steps, func(s Step) bool { return s.Block == b })
	if i < 0 {
		return Step{}, failure.Failf("press has no block %s", b)
	}
	return steps[i], nil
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

func (t tables) alone(ctx context.Context, j *job.Job, b config.Block) error {
	j.Command = string(b)
	switch {
	case process.Builds(b):
		if err := buildable(ctx, j, b); err != nil {
			return err
		}
		return t.buildAlone(ctx, j, b)
	case process.Publishes(b):
		if err := publishable(ctx, j, b); err != nil {
			return err
		}
		return t.step(ctx, j, b)
	}
	if err := needProject(j); err != nil {
		return err
	}
	p, err := checkoutProject(j)
	if err != nil {
		return err
	}
	if err := ensureOnRoute(p, b); err != nil {
		return err
	}
	useProject(j, p)
	if j.Folder != "" {
		return inFolder(ctx, j, b)
	}
	if err := builtProject(j); err != nil {
		return err
	}
	state, err := j.Work.Load()
	if err != nil {
		return built(j, err)
	}
	j.Version = state.Version
	if err := openLog(j, logs.AnnounceHeader, ""); err != nil {
		return err
	}
	return t.step(ctx, j, b)
}

// ensureOnRoute refuses b on p where p's route doesn't run it, saying what
// does.
func ensureOnRoute(p config.Project, b config.Block) error {
	route := p.Route()
	if process.OnRoute(b, route) {
		return nil
	}
	if route == config.RouteAppStore {
		return notOnAppStore(b)
	}
	isFor := fmt.Sprintf("press %s is for App Store projects", b)
	if b == config.BlockArchive {
		return failure.Fail(isFor, "press build builds a Developer ID project")
	}
	said := commands(publishedBy(p))
	if len(said) == 1 {
		return failure.Fail(isFor, said[0]+" publishes "+p.Name)
	}
	return failure.Fail(isFor, strings.Join(said, " and ")+" publish "+p.Name)
}

// notOnAppStore is the refusal of b on an App Store project, saying the App
// Store block that does its job: none for a block of its own.
func notOnAppStore(b config.Block) error {
	doesnt := fmt.Sprintf("press %s doesn't apply to an App Store project", b)
	switch b {
	case config.BlockBuild:
		return failure.Fail(doesnt+": Xcode archives it", "press archive archives it")
	case config.BlockGitHubRelease, config.BlockTap:
		return failure.Fail(doesnt+": it ships to TestFlight", "press testflight sends it")
	case config.BlockSign, config.BlockNotarise, config.BlockStaple, config.BlockVerify, config.BlockPackage, config.BlockSum:
		return failure.Fail(
			doesnt+": Xcode signs the app as it archives it, and App Store Connect checks it once it's uploaded",
			"press archive archives it and press keep keeps it; press testflight sends it",
		)
	case config.BlockKeep, config.BlockArchive, config.BlockTestFlight:
	}
	return nil
}

// inFolder runs b on the parts .press.toml lists found in j.Folder, with a
// log of its own and the work folder left alone.
func inFolder(ctx context.Context, j *job.Job, b config.Block) error {
	run, found := folderSteps()[b]
	if !found {
		return failure.Failf("press %s takes no folder", b)
	}
	folder := j.Folder
	if !filepath.IsAbs(folder) {
		folder = filepath.Join(j.Dir, folder)
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return failure.Fail(folder+" isn't a folder", "")
	}
	j.Folder = folder
	if err := openLog(j, logs.AnnounceHeader, string(b)); err != nil {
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
		return nothingBuilt(j)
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

// nothingBuilt refuses j's block, with nothing built in the work folder,
// saying how j's process, else its route's blocks, build it.
func nothingBuilt(j *job.Job) error {
	return failure.Fail("nothing is built in "+j.Work.Root, j.Builds("<version>")+" builds it")
}

// built is err, met running a block of j, with nothing built said as
// nothingBuilt says it.
func built(j *job.Job, err error) error {
	if errors.Is(err, work.ErrNothingBuilt) {
		return nothingBuilt(j)
	}
	return err
}

// buildable readies j to run b, a block that builds, alone: the commit
// its ref names, HEAD where there's none, and that commit's config, b on
// its route; the version given, an App Store project's own where there's
// none; and the release's log open.
func buildable(ctx context.Context, j *job.Job, b config.Block) error {
	if err := needProject(j); err != nil {
		return err
	}
	ref := cmp.Or(j.Ref, "HEAD")
	commit, err := j.Repo.Commit(ctx, ref)
	if err != nil {
		return err
	}
	p, err := projectAt(ctx, j.Repo, commit, ref)
	if err != nil {
		return err
	}
	if err := ensureOnRoute(p, b); err != nil {
		return err
	}
	j.Commit = commit
	useProject(j, p)
	if err := resolveVersion(ctx, j); err != nil {
		return err
	}
	return openLog(j, logs.AnnounceHeader, "")
}

// publishable readies j to run b, a block that publishes, alone: HEAD's
// config, b on its route, and its process, whose build workflow builds the
// tag again; the version given and its tag; then that tag's config and
// commit, so the tag, the config and the commit agree; and the release's
// log open.
func publishable(ctx context.Context, j *job.Job, b config.Block) error {
	if err := needProject(j); err != nil {
		return err
	}
	commit, err := j.Repo.Commit(ctx, "HEAD")
	if err != nil {
		return err
	}
	p, err := projectAt(ctx, j.Repo, commit, "HEAD")
	if err != nil {
		return err
	}
	if err := ensureOnRoute(p, b); err != nil {
		return err
	}
	proc, err := process.Resolve(p, j.Processes)
	if err != nil {
		return err
	}
	j.Process = proc
	useProject(j, p)
	if err := tagVersion(j); err != nil {
		return err
	}
	if err := useTagConfig(ctx, j, "HEAD's"); err != nil {
		return err
	}
	return openLog(j, logs.AnnounceHeader, "")
}

// builtVersion has j, to run blocks on what's built, use the config built,
// refusing where what's built isn't the version given.
func builtVersion(j *job.Job) error {
	if err := builtProject(j); err != nil {
		return err
	}
	state, err := j.Work.Load()
	if err != nil {
		return built(j, err)
	}
	if state.Version != j.Version {
		return failure.Fail(
			fmt.Sprintf("what's built in %s is %s, not %s", j.Work.Root, state.Version, j.Version),
			j.Builds(j.Version)+" builds it",
		)
	}
	return nil
}

// useTagConfig has j use the config of j.Tag, and its commit, where it
// names one holding a .press.toml; else the config j has, and no commit, as
// the Python press had it. A tag whose config ships by another route than
// the config j has, which whose names, as HEAD's, or tags the version
// otherwise, is refused: its version and tag were resolved that config's
// way.
func useTagConfig(ctx context.Context, j *job.Job, whose string) error {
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
			fmt.Sprintf("%s's .press.toml ships by the %s route, %s by the %s route: the route changed since that release, so press can't tell its version and tag %s way", j.Tag, p.Route(), whose, j.Project.Route(), whose),
			"publish it from a checkout of "+j.Tag+", whose .press.toml is the release's",
		)
	}
	if theirs := version.Tag(p.Tag, j.Version); theirs != j.Tag {
		return failure.Fail(
			fmt.Sprintf("%s's .press.toml tags %s as %s, %s as %s: the tag pattern changed since that release", j.Tag, j.Version, theirs, whose, j.Tag),
			"publish it from a checkout of "+theirs+", whose .press.toml is the release's",
		)
	}
	useProject(j, p)
	j.Commit = commit
	return nil
}

// useTagConfigFor has j use the config of j.Tag, as useTagConfig does,
// to run w's publishing blocks, refused where that config doesn't take w as
// the one whose names did: as a tag's that ships no formula or cask, where w
// holds tap. Nothing is published then: the publishing blocks its outputs
// use, alone, publish it.
func useTagConfigFor(ctx context.Context, j *job.Job, w process.Workflow, whose string) error {
	if err := useTagConfig(ctx, j, whose); err != nil {
		return err
	}
	if err := j.Process.Check(w, j.Project); err != nil {
		return failure.Fail(
			fmt.Sprintf("press can't publish %s with %s, as %s's .press.toml doesn't take it: %s", j.Tag, w.Name, j.Tag, err),
			publishesAlone(j.Project, j.Version),
		)
	}
	return nil
}

// publishedBy are the publishing blocks p's outputs use, in their order:
// testflight, for an App Store project; github-release, then tap where it
// ships a formula or cask, for any other.
func publishedBy(p config.Project) []config.Block {
	switch {
	case p.Route() == config.RouteAppStore:
		return []config.Block{config.BlockTestFlight}
	case p.Outputs.Tap() == nil:
		return []config.Block{config.BlockGitHubRelease}
	}
	return []config.Block{config.BlockGitHubRelease, config.BlockTap}
}

// commands are blocks, each as press runs it, given args.
func commands(blocks []config.Block, args ...string) []string {
	said := make([]string, len(blocks))
	for i, b := range blocks {
		said[i] = strings.Join(append([]string{"press", string(b)}, args...), " ")
	}
	return said
}

// publishesAlone is the fix that publishes p's release of v with the
// publishing blocks its outputs use, each alone, in turn.
func publishesAlone(p config.Project, v string) string {
	said := commands(publishedBy(p), v)
	if len(said) == 1 {
		return said[0] + " publishes it"
	}
	return strings.Join(said, ", then ") + ", publish it"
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

// rebuild builds j's tag again, from j.Commit, the tag's commit whose
// config j has, with the build workflow of j's process: the process says
// how this Mac releases now, the tag what the release is. With no commit
// it's refused, saying why: the tag isn't made, or it holds no .press.toml,
// as the Python press refused it, as HEAD's config isn't the one the
// release was built with. A project with no build workflow is refused too.
func (t tables) rebuild(ctx context.Context, j *job.Job) error {
	if j.Commit == "" {
		return cantRebuild(ctx, j)
	}
	w, err := j.BuildWorkflow()
	if err != nil {
		return err
	}
	again := *j
	again.Ref, again.Tag = j.Tag, ""
	return t.building(ctx, &again, w.Blocks, w.Blocks)
}

// cantRebuild says why j's release, with no tag's commit, can't be built
// again.
func cantRebuild(ctx context.Context, j *job.Job) error {
	tagged, err := j.Tagged(ctx)
	switch {
	case err != nil:
		return err
	case !tagged:
		return j.Untagged()
	}
	return failure.Fail(j.Tag+" has no .press.toml, so press can't build it again: HEAD's isn't the config it was released with", "")
}

// needProject refuses a run outside a project's repository.
func needProject(j *job.Job) error {
	if j.Repo == nil {
		return failure.Fail("press runs in a project's git repository", "cd into one")
	}
	if !holdsConfig(j.Repo) {
		return &failure.Error{Kind: failure.KindConfig, What: j.Repo.Root + " has no .press.toml saying what press builds and ships"}
	}
	return nil
}

// holdsConfig reports whether repo's checkout holds .press.toml, committed
// or not.
func holdsConfig(repo *gitrepo.Repo) bool {
	return files.Exists(filepath.Join(repo.Root, configFile))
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

// projectAt is the config of commit in repo, the commit ref names, said as
// ref's: refused where the commit holds none, saying to commit it where
// that's HEAD and the checkout holds one.
func projectAt(ctx context.Context, repo *gitrepo.Repo, commit, ref string) (config.Project, error) {
	text, found, err := repo.Show(ctx, commit, configFile)
	if err != nil {
		return config.Project{}, err
	}
	if !found {
		refusal := &failure.Error{Kind: failure.KindConfig, What: ref + " has no .press.toml, so press can't build it"}
		if ref == "HEAD" && holdsConfig(repo) {
			refusal.Fix = "commit .press.toml: press reads it from the commit it builds"
		}
		return config.Project{}, refusal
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

// resolveVersion resolves the version and tag of a build alone: the
// version given, tagged by the project's tag pattern; for an App Store
// project given none, the project's own, with no tag.
func resolveVersion(ctx context.Context, j *job.Job) error {
	if j.Project.Route() == config.RouteAppStore {
		v, tag, err := appstore.ReleaseVersion(ctx, j, j.Command, j.Version)
		if err != nil {
			return err
		}
		j.Version, j.Tag = v, tag
		return nil
	}
	return tagVersion(j)
}

// tagVersion refuses j's version where it isn't one press releases, given
// to j's command, and tags it by the project's tag pattern.
func tagVersion(j *job.Job) error {
	if err := version.Required(j.Command, j.Version); err != nil {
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

// quiet says nothing, for the check items run before a build.
func quiet(string) {}

// runChecks runs items in order, saying each finding through say under its
// section's header, which is said before its first.
func runChecks(ctx context.Context, j *job.Job, items []CheckItem, say func(string)) error {
	headed := map[Section]bool{}
	for _, item := range items {
		found, err := item.Run(ctx, j)
		if err != nil {
			return err
		}
		for _, f := range found {
			if !headed[item.Section] {
				say(header(j, item.Section))
				headed[item.Section] = true
			}
			say(f.Lines(0)[0])
		}
	}
	return nil
}

// header heads section's lines.
func header(j *job.Job, section Section) string {
	if section == SectionProject {
		return j.Project.Name
	}
	return "the Mac"
}
