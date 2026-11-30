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

// gitIn is each git command run in dir from the from'th command on, its
// argv; it fails the test for one run in the C locale's absence.
func gitIn(t *testing.T, m *fakemac.Mac, dir string, from int) [][]string {
	t.Helper()
	var argvs [][]string
	for _, c := range m.Commands()[from:] {
		if c.Name != "git" || c.Dir != dir {
			continue
		}
		if !slices.Equal(c.Env, []string{"LC_ALL=C"}) {
			t.Errorf("git %s ran with %q, want LC_ALL=C alone", strings.Join(c.Args, " "), c.Env)
		}
		argvs = append(argvs, c.Args)
	}
	return argvs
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
