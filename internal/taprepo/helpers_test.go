package taprepo_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/taprepo"
	"github.com/leeovery/press/internal/work"
)

// kitFormula is kit's formula at 1.2.3, as a release pushes it.
const kitFormula = "class Kit < Formula\n  version \"1.2.3\"\nend\n"

// tap is the account's tap, the fake Mac m's, its files' paths the
// defaults.
func tap(m *fakemac.Mac) config.Tap {
	return config.Tap{URL: m.Tap.URL, Formula: "Formula/{token}.rb", Cask: "Casks/{token}.rb"}
}

// said is what a clone said, a line each.
type said struct {
	mu    sync.Mutex
	lines []string
}

func (s *said) say(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, line)
}

func (s *said) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.lines)
}

// newClone is press's clone of the fake Mac m's tap, in a cache of the
// test's own, held by the test's run, and what it says.
func newClone(t *testing.T, m *fakemac.Mac) (taprepo.Clone, *said) {
	t.Helper()
	s := &said{}
	c := taprepo.New(filepath.Join(m.Home, "cache"), tap(m), m, s.say)
	release, err := c.Hold(&work.Holds{}, 4242, func(int) bool { return false }, s.say)
	if err != nil {
		t.Fatalf("Hold() error = %v", err)
	}
	t.Cleanup(release)
	return c, s
}

// kitChange is kit's formula at 1.2.3, written whole.
func kitChange() taprepo.Change {
	return writes("Formula/kit.rb", kitFormula)
}

// writes is a change that writes text, whole, at path.
func writes(path, text string) taprepo.Change {
	return taprepo.Change{
		Path:    path,
		Message: "Update kit formula to 1.2.3",
		Make:    func(taprepo.Tree) (taprepo.File, error) { return taprepo.File{Text: text}, nil },
	}
}

// inherited are variables, and whether the tap's git inherits each: no git
// variable but those that shape how it reaches a remote, its credentials,
// config and tracing, not those a git hook hands on of its own repository,
// nor one git adds later; and every other.
var inherited = map[string]bool{
	"GIT_DIR": false, "GIT_WORK_TREE": false, "GIT_INDEX_FILE": false, "GIT_OBJECT_DIRECTORY": false,
	"GIT_COMMON_DIR": false, "GIT_REFERENCE_BACKEND": false, "GIT_NAMESPACE": false,
	"GIT_AUTHOR_DATE": false, "GIT_COMMITTER_NAME": false, "GIT_ADDED_LATER": false,
	"GIT_SSH_COMMAND": true, "GIT_ASKPASS": true, "GIT_TERMINAL_PROMPT": true,
	"GIT_CONFIG_GLOBAL": true, "GIT_CONFIG_PARAMETERS": true, "GIT_CONFIG_COUNT": true, "GIT_CONFIG_KEY_0": true, "GIT_CONFIG_VALUE_0": true,
	"GIT_EXEC_PATH": true, "GIT_TRACE2_EVENT": true, "GIT_CURL_VERBOSE": true, "GIT_SSL_CAINFO": true,
	"GIT_HTTP_PROXY_AUTHMETHOD": true, "GIT_PROXY_COMMAND": true, "GIT_PROXY_SSL_CERT": true,
	"GIT_ALLOW_PROTOCOL": true, "GIT_PROTOCOL_FROM_USER": true,
	"SSH_AUTH_SOCK": true, "HOME": true, "PATH": true,
}

// gitIn is each git command run in dir from the from'th command on, its
// argv. It fails the test for one that runs other than on dir's repository
// alone, in the C locale: inheriting no git variable but those that reach
// the remote, and, but for a clone, which makes it, naming dir's
// repository and work tree.
func gitIn(t *testing.T, m *fakemac.Mac, dir string, from int) [][]string {
	t.Helper()
	var argvs [][]string
	for _, c := range m.Commands()[from:] {
		if c.Name != "git" || c.Dir != dir {
			continue
		}
		env := []string{"LC_ALL=C"}
		if c.Args[0] != "clone" {
			env = append(env, "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)
		}
		if !slices.Equal(c.Env, env) {
			t.Errorf("git %s ran with %q, want %q", strings.Join(c.Args, " "), c.Env, env)
		}
		checkInherits(t, c)
		argvs = append(argvs, c.Args)
	}
	return argvs
}

// noKeyMeans and noKeyFix are what press says of a key the tap's host
// doesn't take, and how to put it right.
const (
	noKeyMeans = "the tap's host took none of the keys ssh offered: either the one it knows needs its passphrase, " +
		"which ssh can't ask for, as press gives it no terminal, or it knows none of them"
	noKeyFix = "load the key into the agent, as ssh-add --apple-use-keychain ~/.ssh/<key> does, " +
		"or add this Mac's key to the account that can push to the tap"
)

// checkInherits fails the test where c inherits other than inherited says.
func checkInherits(t *testing.T, c runner.Command) {
	t.Helper()
	for name, inherits := range inherited {
		if c.Withholds(name) == inherits {
			t.Errorf("git %s inherits %s: %v, want %v", strings.Join(c.Args, " "), name, !inherits, inherits)
		}
	}
}

// cloneArgs are git's arguments that clone m's tap into c's folder.
func cloneArgs(m *fakemac.Mac, c taprepo.Clone) []string {
	return []string{"clone", "--origin", "origin", m.Tap.URL, c.Dir}
}

// ranAny reports whether a git command's first argument among argvs is
// one of commands.
func ranAny(argvs [][]string, commands ...string) bool {
	return slices.ContainsFunc(argvs, func(argv []string) bool { return slices.Contains(commands, argv[0]) })
}

// checkFailure checks err is a failure saying what, then fix.
func checkFailure(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure: %s", err, what)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("error = %q, fix %q;\nwant %q, fix %q", e.What, e.Fix, what, fix)
	}
}

// isCanceled reports whether err is the run's context ending.
func isCanceled(err error) bool { return errors.Is(err, context.Canceled) }
