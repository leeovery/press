// Package job is what a step is handed: the project and the Mac's configs,
// the repository, the work folder, the keychain, the run's log and runner,
// and what this run was asked to do.
package job

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/format"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

// Job is everything a step is handed.
type Job struct {
	// Project is the project built: its .press.toml, read from the commit
	// built where there is one.
	Project config.Project
	// Account and Machine are account.toml and machine.toml; Processes,
	// processes.toml's.
	Account   config.Account
	Machine   config.Machine
	Processes config.Processes
	// Process is the project's process, resolved from the config of the
	// commit the run starts from where the command reads one: the zero
	// Process where it has none. A rebuild runs its build workflow.
	Process process.Process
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
	// DryRun is --dry-run: say what each publishing block would do, and
	// send nothing.
	DryRun bool
	// Command is the press command the run is, as its help names it, run
	// publish or tap: a fix that says to run it again names it.
	Command string
	// Published is the release github-release put on GitHub, which tap
	// fills the formula or cask with; nil till it has.
	Published *Published
}

// Published is a release as GitHub serves it, for the tap: the commit its
// tap file is made from, and the sum of each of its archives, by name.
type Published struct {
	Commit string
	Sum    func(archive string) (string, error)
}

// Said is j's command given args, as a fix says to run it: press run
// publish 1.2.3.
func (j *Job) Said(args ...string) string { return line([]string{j.Command}, args) }

// Builds is how a fix says to build and keep j's release, given args after
// the command: its process's workflows that do, press run prepare 1.2.3,
// each after the first given the version alone; else its route's blocks
// alone. More than one command is said as a clause of its own.
func (j *Job) Builds(args ...string) string {
	run := j.Process.Building(j.Project.Route())
	if len(run) == 0 {
		return j.buildsAlone(args...)
	}
	said := make([]string, len(run))
	for i, w := range run {
		said[i] = line([]string{"run", w.Name}, args)
		args = args[:min(len(args), 1)]
	}
	if len(said) == 1 {
		return said[0]
	}
	return strings.Join(said, ", then ") + ","
}

// buildsAlone is how a fix says to build and keep j's release with its
// route's blocks alone, given args after the first, as a clause of its
// own.
func (j *Job) buildsAlone(args ...string) string {
	if j.Project.Route() == config.RouteAppStore {
		return line([]string{"archive"}, args) + ", then press keep,"
	}
	return line([]string{"build"}, args) + ", then each block on to press keep,"
}

// BuildWorkflow is the workflow that builds j's tag again: its process's
// build workflow, which the tag's config, the one j has, must take by the
// order rules too. Press holds none of its own, so a project with no
// process, or none that builds and keeps, is refused, saying how to build
// the tag by hand.
func (j *Job) BuildWorkflow() (process.Workflow, error) {
	w, ok := j.Process.BuildWorkflow()
	if !ok {
		lacks := "has no process with a workflow that builds and keeps"
		if j.Process.Schema == 1 {
			lacks = "is schema 1, which has no process"
		}
		return process.Workflow{}, failure.Fail(
			j.Project.Name+"'s .press.toml at HEAD "+lacks+", so press can't build "+j.Tag+" again",
			j.Builds(j.Version, j.Tag)+" builds the tag; then "+j.Said(j.Version)+" publishes it",
		)
	}
	if err := j.Process.Check(w, j.Project); err != nil {
		return process.Workflow{}, failure.Fail(
			"press can't build "+j.Tag+" again with HEAD's build workflow, "+w.Name+", as "+j.Tag+"'s .press.toml asks more of it: "+err.Error(),
			j.buildsAlone(j.Version, j.Tag)+" builds the tag; then "+j.Said(j.Version)+" publishes it",
		)
	}
	return w, nil
}

// Untagged is the refusal of j's release where its tag isn't made: one
// wording wherever a publishing block meets it.
func (j *Job) Untagged() error {
	return failure.Fail(
		"no tag "+j.Tag+": press publishes a tagged release",
		"fetch the tags (git fetch --tags), or name a version that's tagged; a release tagged before .press.toml's tag pattern changed publishes from a checkout of its tag",
	)
}

// TagMoved is the fix where j's tag, built again from the commit it named,
// doesn't fit what was built: the tag may have moved as it was built.
func (j *Job) TagMoved() string {
	return "check " + j.Tag + " still names the commit to release (git show -s " + j.Tag + "), as it may have moved while press built it; " +
		"then " + j.Said(j.Version) + ", run again, builds it again"
}

// line is press's command line of words.
func line(words ...[]string) string { return "press " + strings.Join(slices.Concat(words...), " ") }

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

// Finding is a line press check says of what it found, as press agent says
// a fact: its label, indented as deep as it sits under another, then its
// text, "" for a label alone.
type Finding struct {
	Label, Text string
}

// findingColumn is where a finding's text starts.
const findingColumn = 20

// Lines are f as press check and press agent lay it out: its label two
// spaces in, then its text at findingColumn, or two spaces after a label
// that leaves no space before it; wrapped within width under its first
// line, or with width 0, one line, as press check says it.
func (f Finding) Lines(width int) []string {
	lead := "  " + f.Label
	if f.Text == "" {
		return []string{lead}
	}
	if n := utf8.RuneCountInString(lead); n < findingColumn {
		lead += strings.Repeat(" ", findingColumn-n)
	} else {
		lead += "  "
	}
	if width == 0 {
		return []string{lead + f.Text}
	}
	room := utf8.RuneCountInString(lead)
	wrapped := format.Wrap(f.Text, max(width-room, 20))
	for i := range wrapped {
		if i == 0 {
			wrapped[i] = lead + wrapped[i]
			continue
		}
		wrapped[i] = strings.Repeat(" ", room) + wrapped[i]
	}
	return wrapped
}
