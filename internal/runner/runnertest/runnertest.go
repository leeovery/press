// Package runnertest is a scripted runner for unit tests: each command a
// test expects, in order, with what it answers, and a failed test for any
// other.
package runnertest

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// Answer is a command a test expects, by its argv, the program's name first,
// and what it comes to.
type Answer struct {
	Argv   []string
	Result runner.Result
}

// Fake is a runner that expects the commands it was scripted with, in order,
// and answers each with its Result. A command out of turn, or past the
// script's end, fails the test and comes to a failure of its own; one
// scripted and never run fails it as the test ends.
type Fake struct {
	t testing.TB

	mu     sync.Mutex // guards script and ran
	script []Answer
	ran    []runner.Command
}

// New is a fake running script for tb.
func New(tb testing.TB, script ...Answer) *Fake {
	tb.Helper()
	f := &Fake{t: tb, script: slices.Clone(script)}
	tb.Cleanup(f.finish)
	return f
}

// Run answers c with the script's next answer, where c is the command it
// expects. Called once ctx has ended, it's recorded but takes nothing from the
// script, and comes to what a real run killed at once does: -1, saying ctx's
// error.
func (f *Fake) Run(ctx context.Context, c runner.Command) runner.Result {
	argv := append([]string{c.Name}, c.Args...)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran = append(f.ran, c)
	if err := ctx.Err(); err != nil {
		return runner.Result{Code: -1, Stderr: err.Error()}
	}
	if len(f.script) == 0 {
		f.t.Errorf("runnertest: ran %s, past the end of the script", shell.Join(argv))
		return unscripted
	}
	next := f.script[0]
	if !slices.Equal(argv, next.Argv) {
		f.t.Errorf("runnertest: ran %s, want %s", shell.Join(argv), shell.Join(next.Argv))
		return unscripted
	}
	f.script = f.script[1:]
	return next.Result
}

// unscripted is what a command the script doesn't expect comes to.
var unscripted = runner.Result{Code: 1, Stderr: "runnertest: unscripted command"}

// Ran is every command run, in order, those out of turn included.
func (f *Fake) Ran() []runner.Command {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ran)
}

func (f *Fake) finish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch n := len(f.script); n {
	case 0:
	case 1:
		f.t.Errorf("runnertest: %s never ran", shell.Join(f.script[0].Argv))
	default:
		f.t.Errorf("runnertest: %d scripted commands never ran, from %s on", n, shell.Join(f.script[0].Argv))
	}
}
