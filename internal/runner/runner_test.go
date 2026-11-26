package runner_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"testing"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

func TestMust_FailsWithWhyAndTheCommandsWords(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"git", "rev-parse", "HEAD"},
		Result: runner.Result{Code: 128, Stderr: "fatal: not a git repository\n"},
	})

	_, err := runner.Must(t.Context(), fake, runner.Command{Name: "git", Args: []string{"rev-parse", "HEAD"}}, "can't read the checkout's commit")

	if _, ok := errors.AsType[*failure.Error](err); !ok || failure.ExitCode(err) != 1 {
		t.Fatalf("Must(git rev-parse HEAD) = %v, exit %d, want a failure, exit 1", err, failure.ExitCode(err))
	}
	if want := "can't read the checkout's commit: fatal: not a git repository"; err.Error() != want {
		t.Errorf("Must(git rev-parse HEAD) = %q, want %q", err.Error(), want)
	}
}

func TestMust_ACommandThatSaysNothingFailsWithWhyAlone(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"git", "diff", "--quiet"}, Result: runner.Result{Code: 1}})

	_, err := runner.Must(t.Context(), fake, runner.Command{Name: "git", Args: []string{"diff", "--quiet"}}, "the checkout has changes")

	if want := "the checkout has changes"; err == nil || err.Error() != want {
		t.Errorf("Must(git diff --quiet) = %v, want %q", err, want)
	}
}

func TestMust_ASecretCommandsWordsStayOut(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"zsh", "-fc", "read it"},
		Result: runner.Result{Code: 1, Stdout: "test-password"},
	})
	c := runner.Command{Name: "zsh", Args: []string{"-fc", "read it"}, Secret: true}

	_, err := runner.Must(t.Context(), fake, c, "can't read the password file")

	if want := "can't read the password file"; err == nil || err.Error() != want {
		t.Errorf("Must(a secret command) = %v, want %q", err, want)
	}
}

func TestMust_ACancelledRunIsAnInterrupt(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	fake := runnertest.New(t)

	_, err := runner.Must(ctx, fake, runner.Command{Name: "xcodebuild", Args: []string{"archive"}}, "can't archive the app")

	if !errors.Is(err, context.Canceled) || failure.ExitCode(err) != 130 {
		t.Errorf("Must(xcodebuild archive), cancelled, = %v, exit %d, want context.Canceled, exit 130", err, failure.ExitCode(err))
	}
}

func TestMust_ReturnsWhatASuccessSaid(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"git", "rev-parse", "HEAD"}, Result: runner.Result{Stdout: "abc1234\n"}})

	res, err := runner.Must(t.Context(), fake, runner.Command{Name: "git", Args: []string{"rev-parse", "HEAD"}}, "can't read the checkout's commit")

	if err != nil || res.Stdout != "abc1234\n" {
		t.Errorf("Must(git rev-parse HEAD) = %+v, %v, want its output and no error", res, err)
	}
}

func TestTry_LeavesHowACommandExitedToTheCaller(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"git", "diff", "--quiet"}, Result: runner.Result{Code: 1, Stdout: "a change\n"}})

	res, err := runner.Try(t.Context(), fake, runner.Command{Name: "git", Args: []string{"diff", "--quiet"}}, "can't diff the checkout")

	if err != nil || res.Code != 1 || res.Stdout != "a change\n" {
		t.Errorf("Try(git diff --quiet) = %+v, %v, want its exit 1 and output, and no error", res, err)
	}
}

func TestTry_ACancelledRunIsAnInterrupt(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	fake := runnertest.New(t)

	_, err := runner.Try(ctx, fake, runner.Command{Name: "xcodebuild", Args: []string{"archive"}}, "archive the app")

	if !errors.Is(err, context.Canceled) || failure.ExitCode(err) != 130 || err.Error() != "archive the app: context canceled" {
		t.Errorf("Try(xcodebuild archive), cancelled, = %v, exit %d, want context.Canceled wrapped in why, exit 130", err, failure.ExitCode(err))
	}
}

func TestCommand_PrintsAsTheLogWritesIt(t *testing.T) {
	t.Parallel()
	plain := runner.Command{Name: "codesign", Args: []string{"--sign", "1111111111111111111111111111111111111111", "/Users/someone/a folder/kit.app"}, Input: "test-input", Env: []string{"APPLE_SIGNING_PASSWORD=test-password"}}
	secret := runner.Command{Name: "security", Args: []string{"unlock-keychain", "-p", "test-password"}, Secret: true}
	tests := []struct {
		name string
		c    runner.Command
		want string
	}{
		{name: "a command", c: plain, want: "codesign --sign 1111111111111111111111111111111111111111 '/Users/someone/a folder/kit.app'"},
		{name: "a secret command", c: secret, want: "security … (secret)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var logged bytes.Buffer
			slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{ReplaceAttr: dropTime})).Info("ran", "command", tt.c)

			printed := []string{fmt.Sprint(tt.c), fmt.Sprintf("%v", tt.c), fmt.Sprintf("%+v", tt.c), fmt.Sprintf("%#v", tt.c)}

			for _, got := range printed {
				if got != tt.want {
					t.Errorf("printed, the command is %q, want %q", got, tt.want)
				}
			}
			if want := "level=INFO msg=ran command=" + strconv.Quote(tt.want) + "\n"; logged.String() != want {
				t.Errorf("logged, the command is %q, want %q", logged.String(), want)
			}
			marshalled, err := json.Marshal(struct {
				Command runner.Command `json:"command"`
			}{tt.c})
			if want := `{"command":` + strconv.Quote(tt.want) + `}`; err != nil || string(marshalled) != want {
				t.Errorf("as JSON, the command is %s (%v), want %s", marshalled, err, want)
			}
		})
	}
}

// dropTime leaves the time out of a log line, so a test can pin the line.
func dropTime(_ []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}

func TestResult_BothIsEachStreamTrimmedBlankOnesLeftOut(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		res  runner.Result
		want string
	}{
		{name: "both", res: runner.Result{Stdout: "out\n", Stderr: "  err\n"}, want: "out\nerr"},
		{name: "stdout alone", res: runner.Result{Stdout: "out\n", Stderr: "\n"}, want: "out"},
		{name: "stderr alone", res: runner.Result{Stderr: "err"}, want: "err"},
		{name: "neither", res: runner.Result{Stdout: " \n"}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.res.Both(); got != tt.want {
				t.Errorf("%+v.Both() = %q, want %q", tt.res, got, tt.want)
			}
		})
	}
}
