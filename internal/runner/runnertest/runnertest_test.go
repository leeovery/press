package runnertest_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

func TestFake_AnswersInSequence(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t,
		runnertest.Answer{Argv: []string{"xcrun", "notarytool", "wait", "ID"}, Result: runner.Result{Stdout: "In Progress"}},
		runnertest.Answer{Argv: []string{"xcrun", "notarytool", "wait", "ID"}, Result: runner.Result{Stdout: "Accepted"}},
	)
	wait := runner.Command{Name: "xcrun", Args: []string{"notarytool", "wait", "ID"}}

	first, second := fake.Run(t.Context(), wait), fake.Run(t.Context(), wait)

	if first.Stdout != "In Progress" || second.Stdout != "Accepted" {
		t.Errorf("Run twice = %q then %q, want %q then %q", first.Stdout, second.Stdout, "In Progress", "Accepted")
	}
}

func TestFake_FailsTheTestOnAnUnscriptedCommand(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		script []runnertest.Answer
		want   string
	}{
		{
			name:   "out of turn",
			script: []runnertest.Answer{{Argv: []string{"git", "rev-parse", "HEAD"}}},
			want:   "runnertest: ran git status --porcelain, want git rev-parse HEAD",
		},
		{
			name: "past the script's end",
			want: "runnertest: ran git status --porcelain, past the end of the script",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{}
			fake := runnertest.New(rec, tt.script...)

			res := fake.Run(t.Context(), runner.Command{Name: "git", Args: []string{"status", "--porcelain"}})

			if !slices.Contains(rec.errors, tt.want) {
				t.Errorf("the test failed with %q, want %q", rec.errors, tt.want)
			}
			if res.OK() {
				t.Errorf("Run(git status --porcelain) = %+v, want a failure", res)
			}
		})
	}
}

func TestFake_FailsTheTestOnAScriptedCommandNeverRun(t *testing.T) {
	t.Parallel()
	rec := &recorder{}
	runnertest.New(rec,
		runnertest.Answer{Argv: []string{"git", "worktree", "add", "--detach", "/tmp/tree", "abc1234"}},
		runnertest.Answer{Argv: []string{"git", "worktree", "remove", "/tmp/tree"}},
	)

	rec.end()

	want := []string{"runnertest: 2 scripted commands never ran, from git worktree add --detach /tmp/tree abc1234 on"}
	if !slices.Equal(rec.errors, want) {
		t.Errorf("the test failed with %q, want %q", rec.errors, want)
	}
}

func TestFake_ACommandRunOnceTheContextEndedTakesNothingFromTheScript(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"git", "status"}, Result: runner.Result{Stdout: "clean"}})
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	status := runner.Command{Name: "git", Args: []string{"status"}}

	late := fake.Run(ended, status)
	live := fake.Run(t.Context(), status)

	if want := (runner.Result{Code: -1, Stderr: "context canceled"}); late != want {
		t.Errorf("Run, the context ended, = %+v, want %+v", late, want)
	}
	if live.Stdout != "clean" {
		t.Errorf("Run, after it, = %+v, want the script's answer still there", live)
	}
	if got := fake.Ran(); len(got) != 2 {
		t.Errorf("Ran() = %+v, want both calls, the late one too", got)
	}
}

func TestFake_RecordsEveryCommandRun(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"git", "status"}})
	c := runner.Command{Name: "git", Args: []string{"status"}, Dir: "/Users/someone/Code/kit"}

	fake.Run(t.Context(), c)

	if got := fake.Ran(); len(got) != 1 || got[0].Dir != c.Dir {
		t.Errorf("Ran() = %+v, want the one command run, %+v", got, c)
	}
}

// recorder is a test that notes how it fails and runs its cleanups when told
// it has ended, so a test can watch the fake fail one.
type recorder struct {
	testing.TB
	errors   []string
	cleanups []func()
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recorder) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }

// end runs the cleanups, last first, as a test's end does.
func (r *recorder) end() {
	for _, f := range slices.Backward(r.cleanups) {
		f()
	}
}
