package runner_test

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/format"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

func TestWithLog_LogsArgvAndOutput(t *testing.T) {
	t.Parallel()
	log, read := openLog(t)
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"go", "build", "-o", "/Users/someone/a folder/kit", "./cmd/kit"},
		Result: runner.Result{Stdout: "built\n", Stderr: "go: downloading\n"},
	})

	runner.WithLog(fake, log).Run(t.Context(), runner.Command{Name: "go", Args: []string{"build", "-o", "/Users/someone/a folder/kit", "./cmd/kit"}})

	want := []string{"$ go build -o '/Users/someone/a folder/kit' ./cmd/kit", "built", "go: downloading", "(exit 0)"}
	if got := read(); !slices.Equal(got, want) {
		t.Errorf("the log holds %q, want %q", got, want)
	}
}

func TestWithLog_ASecretCommandNeverReachesTheLog(t *testing.T) {
	t.Parallel()
	log, read := openLog(t)
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"security", "unlock-keychain", "-p", "test-password", "/Users/someone/Library/Keychains/signing.keychain-db"},
		Result: runner.Result{Code: 51, Stderr: "test-password was refused\n"},
	})
	c := runner.Command{
		Name:   "security",
		Args:   []string{"unlock-keychain", "-p", "test-password", "/Users/someone/Library/Keychains/signing.keychain-db"},
		Secret: true,
	}

	runner.WithLog(fake, log).Run(t.Context(), c)

	want := []string{"$ security … (secret)", "(exit 51)"}
	if got := read(); !slices.Equal(got, want) {
		t.Errorf("the log holds %q, want %q", got, want)
	}
}

func TestWithLog_InputNeverReachesTheLog(t *testing.T) {
	t.Parallel()
	log, read := openLog(t)
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"xcrun", "notarytool", "history"}})

	runner.WithLog(fake, log).Run(t.Context(), runner.Command{Name: "xcrun", Args: []string{"notarytool", "history"}, Input: "test-input\n"})

	if got := strings.Join(read(), "\n"); strings.Contains(got, "test-input") {
		t.Errorf("the log holds %q, want the command's input nowhere in it", got)
	}
}

func TestWithLog_AStreamedCommandsLinesReachTheLogOnce(t *testing.T) {
	t.Parallel()
	log, read := openLog(t)
	c := helper(t, "lines")
	c.Stream = true

	res := runner.WithLog(runner.Exec{Env: helperEnv(t)}, log).Run(t.Context(), c)

	got := read()
	if len(got) < 2 || got[0] != "$ "+c.String() || got[len(got)-1] != "(exit 0)" {
		t.Fatalf("the log holds %q, want the command first and its code last", got)
	}
	lines := slices.Sorted(slices.Values(got[1 : len(got)-1]))
	if want := []string{"one", "three", "two"}; !slices.Equal(lines, want) {
		t.Errorf("the log holds %q between the command and its code, want the lines %q, once each", got, want)
	}
	if res.Stdout != "one\ntwo" || res.Stderr != "three\n" {
		t.Errorf("Run(lines) = %+v, want what it printed kept too", res)
	}
}

func TestWithLog_AStreamedSecretCommandsLinesNeverReachTheLog(t *testing.T) {
	t.Parallel()
	log, read := openLog(t)
	c := helper(t, "lines")
	c.Stream, c.Secret = true, true

	res := runner.WithLog(runner.Exec{Env: helperEnv(t)}, log).Run(t.Context(), c)

	want := []string{"$ " + c.Name + " … (secret)", "(exit 0)"}
	if got := read(); !slices.Equal(got, want) {
		t.Errorf("the log holds %q, want %q", got, want)
	}
	if res.Stdout != "one\ntwo" {
		t.Errorf("Run(lines) = %+v, want what it printed kept for the caller", res)
	}
}

func TestWithLog_WhyACommandDidntRunOrFinishReachesTheLog(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stream bool
	}{
		{name: "streamed", stream: true},
		{name: "kept to the end"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			missing := runner.Command{Name: "press-test-missing", Stream: tt.stream}
			type run struct {
				slow   runner.Command
				logged []string
			}

			got, timeout := untilReady(t, func(timeout time.Duration, ready string) run {
				log, read := openLog(t)
				slow := helper(t, "say-then-wait", ready)
				slow.Stream, slow.Timeout = tt.stream, timeout
				logged := runner.WithLog(runner.Exec{Env: append(helperEnv(t), "PATH="+t.TempDir())}, log)
				logged.Run(t.Context(), slow)
				logged.Run(t.Context(), missing)
				return run{slow: slow, logged: read()}
			})

			want := []string{
				"$ " + got.slow.String(), "started", got.slow.Name + " didn't finish within " + format.Seconds(timeout), "(exit 124)",
				"$ press-test-missing", "press-test-missing: command not found", "(exit 127)",
			}
			if !slices.Equal(got.logged, want) {
				t.Errorf("the log holds\n%s\nwant\n%s", strings.Join(got.logged, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// openLog opens a log in a folder of the test's own, and returns it, with a
// function reading back its lines after the header.
func openLog(t *testing.T) (*logs.Log, func() []string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "logs", "kit-1.2.3.log")
	log := logs.New(io.Discard, time.UTC)
	if err := log.Open(path, logs.AnnounceNothing, []string{"prepare", "1.2.3"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	return log, func() []string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		return lines[1:]
	}
}
