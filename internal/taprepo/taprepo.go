// Package taprepo is press's own clone of a Homebrew tap, in its cache and
// never the user's checkout: readied from the tap's default branch before
// each use, cloned again where it's damaged, and held by one release at a
// time; and a file written whole into it, committed and pushed, redone from
// the tap's fresh tip a bounded number of times where the tap moved on
// meanwhile, never merged or rebased. Git runs as this Mac's git does, with
// the user's identity, signing settings and credentials, on the clone
// alone, and with no terminal, so what would ask, for a credential or
// whether to trust a host, fails at once, saying so.
package taprepo

import (
	"cmp"
	"context"
	"fmt"
	neturl "net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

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

// reaching are the only git variables the tap's git inherits: those that
// shape no more than how git reaches a remote, its credentials, its config
// and its tracing. Every other, as the GIT_DIR, GIT_INDEX_FILE,
// GIT_REFERENCE_BACKEND and commit dates a git hook that runs press hands
// on of its own repository, is withheld, as is any git adds later.
var reaching = []string{
	"GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT", "GIT_ASKPASS", "GIT_TERMINAL_PROMPT",
	"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_PARAMETERS",
	"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_*", "GIT_CONFIG_VALUE_*", "GIT_EXEC_PATH",
	"GIT_TRACE*", "GIT_CURL_VERBOSE", "GIT_SSL_*", "GIT_HTTP_*", "GIT_PROXY_COMMAND", "GIT_PROXY_SSL_*",
	"GIT_REDACT_COOKIES", "GIT_ALLOW_PROTOCOL", "GIT_PROTOCOL_FROM_USER",
}

// apart is the git command g, inheriting no git variable but those that
// reach the remote.
func apart(g runner.Command) runner.Command {
	g.Withhold, g.Inherit = []string{"GIT_*"}, reaching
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
	return remote{url: t.URL, r: r}.branchOf(ctx, apart(gitrepo.Command("", "ls-remote", "--symref", t.URL, "HEAD")))
}

// remote is the tap at url, as git, run by r, reaches it.
type remote struct {
	url string
	r   runner.Runner
}

// remote is the tap the clone is of.
func (c Clone) remote() remote { return remote{url: c.URL, r: c.r} }

// headRef is git ls-remote --symref's line naming the branch a remote's HEAD
// is.
var headRef = regexp.MustCompile(`(?m)^ref: refs/heads/(\S+)\tHEAD$`)

// branchOf is the tap's default branch, as g, a git ls-remote --symref of
// its HEAD, lists it.
func (t remote) branchOf(ctx context.Context, g runner.Command) (string, error) {
	shown := config.ShownURL(t.url)
	res, err := t.must(ctx, g, "git can't reach the tap, "+shown, "")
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

// asked are git's and ssh's words for what they'd have asked on a
// terminal, which press gives them none of: what the words mean, and how to
// answer it without one, given ssh's arguments to reach the tap's host.
var asked = []struct {
	said  *regexp.Regexp
	means string
	fix   func(ssh string) string
}{
	{
		said:  regexp.MustCompile(`Host key verification failed`),
		means: "ssh doesn't know the tap's host, and can't ask whether to trust it, as press gives it no terminal",
		fix: func(ssh string) string {
			return "run ssh -T " + cmp.Or(ssh, "<the tap's host>") + " once in a terminal, and accept the host's key"
		},
	},
	{
		said: regexp.MustCompile(`Permission denied \(publickey`),
		means: "the tap's host took none of the keys ssh offered: either the one it knows needs its passphrase, " +
			"which ssh can't ask for, as press gives it no terminal, or it knows none of them",
		fix: func(string) string {
			return "load the key into the agent, as ssh-add --apple-use-keychain ~/.ssh/<key> does, " +
				"or add this Mac's key to the account that can push to the tap"
		},
	},
	{
		said:  regexp.MustCompile(`could not read (Username|Password)`),
		means: "git wants a credential, and can't ask for one, as press gives it no terminal",
		fix: func(string) string {
			return "set a credential helper that answers for the tap's host, as gh auth setup-git does"
		},
	},
}

// must runs the git command g on the tap, failing with why where it fails,
// as failed says it.
func (t remote) must(ctx context.Context, g runner.Command, why, fix string) (runner.Result, error) {
	res, err := runner.Try(ctx, t.r, g, why)
	if err != nil || res.OK() {
		return res, err
	}
	return res, t.failed(why, fix, res)
}

// failed is a git command's failure on the tap, res, said after why in
// git's words, with fix: or, where git or ssh would have asked on a
// terminal, saying what and how to answer it without one.
func (t remote) failed(why, fix string, res runner.Result) error {
	said := res.Both()
	for _, a := range asked {
		if a.said.MatchString(said) {
			return failure.Fail(fmt.Sprintf("%s: %s: %s", why, a.means, said), a.fix(sshTo(t.url)))
		}
	}
	if said == "" {
		return failure.Fail(why, fix)
	}
	return failure.Fail(why+": "+said, fix)
}

// sshTo is ssh's arguments to reach the host of the git URL u, read as git
// reads it: git@github.com for git@github.com:owner/tap.git and
// ssh://git@github.com/owner/tap.git, after -p and its port where it names
// one; "" for a URL ssh doesn't reach.
func sshTo(u string) string {
	if !strings.Contains(u, "://") {
		login, _, scp := strings.Cut(u, ":")
		if !scp || strings.Contains(login, "/") {
			return ""
		}
		return login
	}
	parsed, err := neturl.Parse(u)
	if err != nil || !slices.Contains(sshSchemes, parsed.Scheme) {
		return ""
	}
	login := parsed.Hostname()
	if parsed.User != nil {
		login = parsed.User.Username() + "@" + login
	}
	if port := parsed.Port(); port != "" {
		return "-p " + port + " " + login
	}
	return login
}

// sshSchemes are the URL schemes git reaches over ssh.
var sshSchemes = []string{"ssh", "git+ssh", "ssh+git"}
