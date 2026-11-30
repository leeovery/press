// Package taprepo is press's own clone of a Homebrew tap, in its cache and
// never the user's checkout: readied from the tap's default branch before
// each use, cloned again where it's damaged, and held by one release at a
// time; and a file written whole into it, committed and pushed, redone from
// the tap's fresh tip a bounded number of times where the tap moved on
// meanwhile, never merged or rebased. Git runs as this Mac's git does, with
// the user's identity, signing settings and credentials, on the clone
// alone, and with no terminal, so a credential that would ask fails at
// once, saying so.
package taprepo

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

// Clone is press's own clone of the tap at URL, at Dir.
type Clone struct {
	// URL is the tap's, as git clones it; Dir the clone,
	// <cache>/taps/<tap>.
	URL, Dir string
	// shown is URL as press says it.
	shown string
	r     runner.Runner
	say   func(string)
}

// New is the clone of t in the cache folder cache, its git run by r, saying
// through say where it's cloned again.
func New(cache string, t config.Tap, r runner.Runner, say func(string)) Clone {
	return Clone{URL: t.URL, Dir: filepath.Join(cache, config.TapsFolder, t.Name()), shown: t.Shown(), r: r, say: say}
}

// Hold takes the clone for the run whose process is pid, which holds what h
// notes, as a work folder is taken, until release is called: two releases
// on one Mac never use it at once.
func (c Clone) Hold(h *work.Holds, pid int, alive func(int) bool, say func(string)) (release func(), err error) {
	return c.lock().Take(h, pid, alive, say)
}

// lock is the clone's lock. Its file is beside the clone, never in it, as
// git clean, and a clone made again, would take it.
func (c Clone) lock() work.Folder { return work.Folder{Home: c.Dir, Lock: c.Dir + ".lock"} }

// elsewhere are the variables that lead git to another repository than the
// clone, as a git hook that runs press hands them on: those git clears
// itself to run in another repository (its local_repo_env), and the
// namespace.
var elsewhere = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_GRAFT_FILE", "GIT_SHALLOW_FILE",
	"GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_NAMESPACE",
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
}

// apart is the git command g, inheriting none of what leads git elsewhere.
func apart(g runner.Command) runner.Command {
	g.Withhold = elsewhere
	return g
}

// git is git run with args on the clone alone: its own repository and work
// tree, whatever press inherited.
func (c Clone) git(args ...string) runner.Command {
	g := apart(gitrepo.Command(c.Dir, args...))
	g.Env = append(g.Env, "GIT_DIR="+filepath.Join(c.Dir, ".git"), "GIT_WORK_TREE="+c.Dir)
	return g
}

// Reach asks the tap t for its default branch, as git, run by r, finds it
// there, reading and changing nothing.
func Reach(ctx context.Context, r runner.Runner, t config.Tap) (branch string, err error) {
	return branchOf(ctx, r, apart(gitrepo.Command("", "ls-remote", "--symref", t.URL, "HEAD")), t.Shown())
}

// headRef is git ls-remote --symref's line naming the branch a remote's HEAD
// is.
var headRef = regexp.MustCompile(`(?m)^ref: refs/heads/(\S+)\tHEAD$`)

// branchOf is the default branch of the tap, shown as shown, as g, a git
// ls-remote --symref of its HEAD, lists it.
func branchOf(ctx context.Context, r runner.Runner, g runner.Command, shown string) (string, error) {
	res, err := must(ctx, r, g, "git can't reach the tap, "+shown, "")
	if err != nil {
		return "", err
	}
	m := headRef.FindStringSubmatch(res.Stdout)
	if m == nil {
		return "", failure.Fail(
			"the tap, "+shown+", names no default branch: its HEAD is no branch, as an empty repository's isn't",
			"push its first commit",
		)
	}
	return m[1], nil
}

// asked is git's words for a credential it would have asked for on a
// terminal, which press gives it none of, and how to give git the
// credential without one.
var asked = []struct {
	said *regexp.Regexp
	fix  string
}{
	{
		said: regexp.MustCompile(`Permission denied \(publickey`),
		fix:  "load the tap's SSH key into the agent, as ssh-add --apple-use-keychain ~/.ssh/<key> does",
	},
	{
		said: regexp.MustCompile(`could not read (Username|Password)`),
		fix:  "set a credential helper that answers for the tap's host, as gh auth setup-git does",
	},
}

// must runs the git command g by r, failing with why where it fails, in
// git's words: or, where git wanted a credential it can't ask for, saying
// so and how to give it one. fix is the fix for any other failure.
func must(ctx context.Context, r runner.Runner, g runner.Command, why, fix string) (runner.Result, error) {
	res, err := runner.Try(ctx, r, g, why)
	if err != nil || res.OK() {
		return res, err
	}
	return res, gitFailed(why, fix, res)
}

// gitFailed is a git command's failure, res, said after why, with fix: or,
// where git wanted a credential it can't ask for, saying so and how to give
// it one.
func gitFailed(why, fix string, res runner.Result) error {
	said := res.Both()
	for _, a := range asked {
		if a.said.MatchString(said) {
			return failure.Fail(fmt.Sprintf("%s: git wants a credential, and can't ask for one, as press gives it no terminal: %s", why, said), a.fix)
		}
	}
	if said == "" {
		return failure.Fail(why, fix)
	}
	return failure.Fail(why+": "+said, fix)
}
