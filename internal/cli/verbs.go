package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/work"
)

// Call is what a verb is asked to do, read from its command line.
type Call struct {
	// Workflow is the workflow of the project's process press run runs.
	Workflow string
	// Version is the version given, "" for none: check, run, build,
	// archive, github-release, tap and testflight take one.
	Version string
	// Ref is the ref to build, given after a version: run, build and
	// archive.
	Ref string
	// Folder is the folder whose parts to sign or check: sign and verify.
	Folder string
	// Dev is --dev: no secure timestamp, ticket or Gatekeeper.
	Dev bool
	// DryRun is --dry-run: say what each publishing block would do, and
	// send nothing.
	DryRun bool
}

// Verbs does what each verb asks.
//
//nolint:interfacebloat // one method a verb, so an implementation missing one doesn't compile
type Verbs interface {
	Check(ctx context.Context, call Call) error
	Run(ctx context.Context, call Call) error
	Build(ctx context.Context, call Call) error
	Sign(ctx context.Context, call Call) error
	Notarise(ctx context.Context, call Call) error
	Staple(ctx context.Context, call Call) error
	Verify(ctx context.Context, call Call) error
	Package(ctx context.Context, call Call) error
	Sum(ctx context.Context, call Call) error
	Keep(ctx context.Context, call Call) error
	Archive(ctx context.Context, call Call) error
	GitHubRelease(ctx context.Context, call Call) error
	Tap(ctx context.Context, call Call) error
	TestFlight(ctx context.Context, call Call) error
	Agent(ctx context.Context, call Call) error
}

// verbs does each verb through the pipeline, for the process p, its run
// logged to log.
type verbs struct {
	p   Process
	log *logs.Log
}

func (v verbs) Check(ctx context.Context, call Call) error {
	if err := optionalVersion(call.Version); err != nil {
		return err
	}
	return v.do(ctx, call, v.withProcesses(pipeline.Check))
}

func (v verbs) Run(ctx context.Context, call Call) error {
	if version.Check(call.Workflow) == nil {
		return failure.Usage(call.Workflow+" is a version, and press run takes a workflow first", "name the workflow first, as press run prepare "+call.Workflow)
	}
	if err := version.Required("run "+call.Workflow, call.Version); err != nil {
		return err
	}
	return v.do(ctx, call, v.withProcesses(func(ctx context.Context, j *job.Job) error { return pipeline.Run(ctx, j, call.Workflow) }))
}

func (v verbs) Build(ctx context.Context, call Call) error {
	if err := version.Required(string(config.BlockBuild), call.Version); err != nil {
		return err
	}
	return v.alone(ctx, call, config.BlockBuild)
}

func (v verbs) Sign(ctx context.Context, call Call) error {
	return v.alone(ctx, call, config.BlockSign)
}

func (v verbs) Notarise(ctx context.Context, call Call) error {
	return v.alone(ctx, call, config.BlockNotarise)
}

func (v verbs) Staple(ctx context.Context, call Call) error {
	return v.alone(ctx, call, config.BlockStaple)
}

func (v verbs) Verify(ctx context.Context, call Call) error {
	return v.alone(ctx, call, config.BlockVerify)
}

func (v verbs) Package(ctx context.Context, call Call) error {
	return v.alone(ctx, call, config.BlockPackage)
}

func (v verbs) Sum(ctx context.Context, call Call) error {
	return v.alone(ctx, call, config.BlockSum)
}

func (v verbs) Keep(ctx context.Context, call Call) error {
	return v.alone(ctx, call, config.BlockKeep)
}

func (v verbs) Archive(ctx context.Context, call Call) error {
	if err := optionalVersion(call.Version); err != nil {
		return err
	}
	return v.alone(ctx, call, config.BlockArchive)
}

func (v verbs) GitHubRelease(ctx context.Context, call Call) error {
	return v.publish(ctx, call, config.BlockGitHubRelease)
}

func (v verbs) Tap(ctx context.Context, call Call) error {
	return v.publish(ctx, call, config.BlockTap)
}

func (v verbs) TestFlight(ctx context.Context, call Call) error {
	return v.publish(ctx, call, config.BlockTestFlight)
}

func (v verbs) alone(ctx context.Context, call Call, b config.Block) error {
	return v.do(ctx, call, func(ctx context.Context, j *job.Job) error { return pipeline.Alone(ctx, j, b) })
}

// publish runs b, a publishing block, alone: its fixes name the process's
// workflows, and it builds the tag again with its build workflow.
func (v verbs) publish(ctx context.Context, call Call, b config.Block) error {
	if err := version.Required(string(b), call.Version); err != nil {
		return err
	}
	return v.do(ctx, call, v.withProcesses(func(ctx context.Context, j *job.Job) error { return pipeline.Alone(ctx, j, b) }))
}

// optionalVersion refuses a version given that press can't release, as
// version.Required refuses a missing one: on the command line, before any
// config is read, so it's a usage error whatever the config.
func optionalVersion(v string) error {
	if v == "" {
		return nil
	}
	return version.Check(v)
}

// withProcesses is verb, run with processes.toml read into the job: the
// verbs that run, check or publish by a process read it, and no other, so
// a broken one fails none of them.
func (v verbs) withProcesses(verb job.StepFunc) job.StepFunc {
	return func(ctx context.Context, j *job.Job) error {
		ps, err := config.LoadProcesses(config.Dir(v.p.Getenv, v.p.Home))
		if err != nil {
			return err
		}
		j.Processes = ps
		return verb(ctx, j)
	}
}

// do runs verb on the job call asks for.
func (v verbs) do(ctx context.Context, call Call, verb job.StepFunc) error {
	j, err := v.job(ctx, call)
	if err != nil {
		return err
	}
	return verb(ctx, j)
}

// job is everything a verb hands its steps: the account's and the Mac's
// configs, the repository press runs in, if any, and a runner that logs
// each command and withholds the signing keychain's password from them
// all.
func (v verbs) job(ctx context.Context, call Call) (*job.Job, error) {
	p := v.p
	dir := config.Dir(p.Getenv, p.Home)
	account, err := config.LoadAccount(dir, p.Home)
	if err != nil {
		return nil, err
	}
	machine, err := config.LoadMachine(dir, p.Home)
	if err != nil {
		return nil, err
	}
	quiet, err := withheld(p.Runner, machine.PasswordVariable)
	if err != nil {
		return nil, err
	}
	r := runner.WithLog(quiet, v.log)
	repo, _, err := gitrepo.Find(ctx, r, p.Dir)
	if err != nil {
		return nil, err
	}
	return &job.Job{
		Account:  account,
		Machine:  machine,
		Repo:     repo,
		Runner:   r,
		Finder:   p.Finder,
		Log:      v.log,
		Keychain: keychain.New(r, p.Getenv, machine, p.TrialProgram),
		HTTP:     p.HTTP,
		ASCBase:  p.ASCBase,
		Getenv:   p.Getenv,
		Args:     p.Args,
		Zone:     p.Zone,
		Now:      time.Now,
		Home:     p.Home,
		Temp:     p.Temp,
		Dir:      p.Dir,
		PID:      p.PID,
		Alive:    p.Alive,
		Holds:    &work.Holds{},
		Memo:     &job.Memo{},
		Version:  call.Version,
		Ref:      call.Ref,
		Folder:   call.Folder,
		Dev:      call.Dev,
		DryRun:   call.DryRun,
	}, nil
}

// errCantWithhold is a runner that can't keep the signing keychain's
// password from the commands it runs, which press refuses before it runs
// any.
var errCantWithhold = errors.New("a runner that can't withhold the signing keychain's password")

// withheld is r with the variable named left out of every command's
// environment, refusing a runner that can't leave it out: press wired
// wrong, as only a press not built from cmd/press can be.
func withheld(r runner.Runner, name string) (runner.Runner, error) {
	w, ok := r.(runner.Withholder)
	if !ok {
		return nil, &failure.Error{
			Kind: failure.KindFailed,
			What: fmt.Sprintf("press's runner, %T, can't withhold %s from the commands it runs", r, name),
			Fix:  "run press as built from cmd/press, whose runner withholds it",
			Err:  errCantWithhold,
		}
	}
	return w.Withhold(name), nil
}
