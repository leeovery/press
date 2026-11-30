// Package taprepo is press's own clone of a Homebrew tap, in its cache and
// never the user's checkout: readied from the tap's default branch before
// each use, cloned again where it's damaged, and held by one release at a
// time; and a file written whole into it, committed and pushed, redone from
// the tap's fresh tip a bounded number of times where the tap moved on
// meanwhile, never merged or rebased. Git runs as this Mac's git does, with
// the user's identity, signing settings and credentials, and no terminal,
// so a credential that would ask fails at once.
package taprepo

import (
	"context"
	"path/filepath"
	"regexp"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

// tapsFolder is the cache's folder of the taps' clones.
const tapsFolder = "taps"

// Clone is press's own clone of the tap at URL, at Dir.
type Clone struct {
	// URL is the tap's, as git clones it; Dir the clone,
	// <cache>/taps/<tap>.
	URL, Dir string
	r        runner.Runner
	say      func(string)
}

// New is the clone of t in the cache folder cache, its git run by r, saying
// through say where it's cloned again.
func New(cache string, t config.Tap, r runner.Runner, say func(string)) Clone {
	return Clone{URL: t.URL, Dir: filepath.Join(cache, tapsFolder, t.Name()), r: r, say: say}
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

// git is git run with args in the clone.
func (c Clone) git(args ...string) runner.Command { return gitrepo.Command(c.Dir, args...) }

// Reach asks the tap at url for its default branch, as git, run by r, finds
// it there, reading and changing nothing.
func Reach(ctx context.Context, r runner.Runner, url string) (branch string, err error) {
	return branchOf(ctx, r, gitrepo.Command("", "ls-remote", "--symref", url, "HEAD"), url)
}

// headRef is git ls-remote --symref's line naming the branch a remote's HEAD
// is.
var headRef = regexp.MustCompile(`(?m)^ref: refs/heads/(\S+)\tHEAD$`)

// branchOf is the default branch of the tap at url, as c, a git ls-remote
// --symref of its HEAD, lists it.
func branchOf(ctx context.Context, r runner.Runner, c runner.Command, url string) (string, error) {
	res, err := runner.Must(ctx, r, c, "git can't reach the tap, "+url)
	if err != nil {
		return "", err
	}
	m := headRef.FindStringSubmatch(res.Stdout)
	if m == nil {
		return "", failure.Fail(
			"the tap, "+url+", names no default branch: its HEAD is no branch, as an empty repository's isn't",
			"push its first commit",
		)
	}
	return m[1], nil
}
