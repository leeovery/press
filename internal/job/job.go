// Package job is what a step is handed: the project and the Mac's configs,
// the repository, the work folder, the keychain, the run's log and runner,
// and what this run was asked to do.
package job

import (
	"context"
	"net/http"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

// Job is everything a step is handed.
type Job struct {
	// Project is the project built: its .press.toml, read from the commit
	// built where there is one.
	Project config.Project
	// Account and Machine are account.toml and machine.toml.
	Account config.Account
	Machine config.Machine
	// Repo is the repository press runs in, nil outside one.
	Repo *gitrepo.Repo
	// Work is the project's work folder.
	Work work.Folder
	// Runner runs each command, logged; Finder finds a program on a PATH.
	Runner runner.Runner
	Finder runner.Finder
	// Log is the run's transcript.
	Log *logs.Log
	// Keychain is the signing keychain.
	Keychain *keychain.Keychain
	// HTTP asks App Store Connect, at ASCBase.
	HTTP    *http.Client
	ASCBase string
	// Getenv reads press's environment; Args are its arguments.
	Getenv func(string) string
	Args   []string
	// Zone is the Mac's time zone; Now its clock.
	Zone *time.Location
	Now  func() time.Time
	// Home is the home folder, Temp the temporary folder, Dir the folder
	// press runs in.
	Home, Temp, Dir string
	// PID is press's process, and Alive reports whether another is running.
	PID   int
	Alive func(pid int) bool
	// Holds are the work folders press's process holds, every copy of the
	// job sharing them.
	Holds *work.Holds
	// Memo holds what the run reads once, every copy of the job sharing it;
	// nil holds nothing.
	Memo *Memo
	// Version is the version given, "" for none, until the verb resolves
	// it; Tag is its tag, "" for none.
	Version, Tag string
	// Ref is the ref to build, "" for HEAD.
	Ref string
	// Commit is the commit to build: resolved from Ref once, as a build
	// begins, and its config read from it, so the config and what's built
	// are of one commit whatever moves meanwhile. An upload's is its tag's,
	// whose config it has, which a rebuild builds; "" where it has the
	// checkout's.
	Commit string
	// Folder is the folder whose parts to sign or verify, "" for what's
	// built.
	Folder string
	// Dev is --dev: no secure timestamp, ticket or Gatekeeper.
	Dev bool
	// DryRun is --dry-run: say what upload would do, and send nothing.
	DryRun bool
	// UnderMint is a run mint started, so with MINT_NEW_VERSION set.
	UnderMint bool
}

// Tagged reports whether j's release has a tag, and the repository has it.
func (j *Job) Tagged(ctx context.Context) (bool, error) {
	if j.Tag == "" {
		return false, nil
	}
	return j.Repo.Tagged(ctx, j.Tag)
}

// TagRelease is j's release as its tag has it, for the reuse rule: its tag,
// its version, and the bookkeeping its tag's config lists. Where j has the
// checkout's config, as the tag holds no .press.toml, the tag lists none.
func (j *Job) TagRelease() gitrepo.Release {
	r := gitrepo.Release{Tag: j.Tag, Version: j.Version}
	if j.Commit != "" {
		r.Bookkeeping = j.Project.Bookkeeping
	}
	return r
}

// StepFunc is a step: what a verb does to a project.
type StepFunc func(ctx context.Context, j *Job) error

// Finding is a line press check says of what it found: its label, then its
// text.
type Finding struct {
	Label, Text string
}
