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
	"github.com/leeovery/press/internal/work"
)

// Call is what a verb is asked to do, read from its command line.
type Call struct {
	// Version is the version given, "" for mint's: check, build, prepare and
	// upload take one.
	Version string
	// Ref is the ref to build, given after a version: build and prepare.
	Ref string
	// Folder is the folder whose parts to sign or check: sign and verify.
	Folder string
	// Dev is --dev: no secure timestamp, ticket or Gatekeeper.
	Dev bool
	// DryRun is --dry-run: say what upload would do, and send nothing.
	DryRun bool
}

// Verbs does what each verb asks.
//
//nolint:interfacebloat // one method a verb, so an implementation missing one doesn't compile
type Verbs interface {
	Check(ctx context.Context, call Call) error
	Build(ctx context.Context, call Call) error
	Sign(ctx context.Context, call Call) error
	Notarise(ctx context.Context, call Call) error
	Staple(ctx context.Context, call Call) error
	Verify(ctx context.Context, call Call) error
	Package(ctx context.Context, call Call) error
	Sum(ctx context.Context, call Call) error
	Keep(ctx context.Context, call Call) error
	Prepare(ctx context.Context, call Call) error
	Upload(ctx context.Context, call Call) error
}

// verbs does each verb through the pipeline, for the process p, its run
// logged to log.
type verbs struct {
	p   Process
	log *logs.Log
}

func (v verbs) Check(ctx context.Context, call Call) error {
	return v.do(ctx, call, pipeline.Check)
}

func (v verbs) Build(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbBuild)
}

func (v verbs) Sign(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbSign)
}

func (v verbs) Notarise(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbNotarise)
}

func (v verbs) Staple(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbStaple)
}

func (v verbs) Verify(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbVerify)
}

func (v verbs) Package(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbPackage)
}

func (v verbs) Sum(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbSum)
}

func (v verbs) Keep(ctx context.Context, call Call) error {
	return v.alone(ctx, call, pipeline.VerbKeep)
}

func (v verbs) Prepare(ctx context.Context, call Call) error {
	return v.do(ctx, call, pipeline.Prepare)
}

func (v verbs) Upload(ctx context.Context, call Call) error {
	return v.do(ctx, call, pipeline.Upload)
}

func (v verbs) alone(ctx context.Context, call Call, verb pipeline.Verb) error {
	return v.do(ctx, call, func(ctx context.Context, j *job.Job) error { return pipeline.Alone(ctx, j, verb) })
}

// do runs verb on the job call asks for.
func (v verbs) do(ctx context.Context, call Call, verb job.StepFunc) error {
	j, err := v.job(ctx, call)
	if err != nil {
		return err
	}
	return verb(ctx, j)
}

// job is everything a verb hands its steps: the account and the Mac's
// configs, the repository press runs in, if any, and a runner that logs
// each command and withholds the signing keychain's password from them all.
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
	if repo != nil {
		repo.LeaveOut(p.Getenv("MINT_NOTES_FILE"), p.Dir)
	}
	return &job.Job{
		Account:   account,
		Machine:   machine,
		Repo:      repo,
		Runner:    r,
		Finder:    p.Finder,
		Log:       v.log,
		Keychain:  keychain.New(r, p.Getenv, machine, p.TrialProgram),
		HTTP:      p.HTTP,
		ASCBase:   p.ASCBase,
		Getenv:    p.Getenv,
		Args:      p.Args,
		Zone:      p.Zone,
		Now:       time.Now,
		Home:      p.Home,
		Temp:      p.Temp,
		Dir:       p.Dir,
		PID:       p.PID,
		Alive:     p.Alive,
		Holds:     &work.Holds{},
		Memo:      &job.Memo{},
		Version:   call.Version,
		Ref:       call.Ref,
		Folder:    call.Folder,
		Dev:       call.Dev,
		DryRun:    call.DryRun,
		UnderMint: p.Getenv("MINT_NEW_VERSION") != "",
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
