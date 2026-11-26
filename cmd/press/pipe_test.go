package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/leeovery/press/internal/runner"
)

func TestCatchBrokenPipe_AStderrWhoseReaderHasGoneDoesntEndPress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// catch is whether the helper catches SIGPIPE as press does.
		catch    bool
		wantCode int
		// wantOut is what the helper prints first, before the test binary's
		// own PASS.
		wantOut string
	}{
		{name: "caught, as press does", catch: true, wantOut: "the write failed with EPIPE: true\n"},
		{name: "uncaught, as Go leaves it", wantCode: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			c := runner.Command{Name: self, Args: []string{"-test.run=^TestHelperProcess$", "-test.timeout=5m", "--", fmt.Sprint(tt.catch)}}

			res := runner.Exec{Env: []string{"TMPDIR=" + t.TempDir(), "GORACE=atexit_sleep_ms=0"}}.Run(t.Context(), c)

			if res.Code != tt.wantCode || !strings.HasPrefix(res.Stdout, tt.wantOut) {
				t.Errorf("a write to a stderr whose reader has gone, %s = %+v, want code %d, printing %q", tt.name, res, tt.wantCode, tt.wantOut)
			}
		})
	}
}

// TestHelperProcess is the program the pipe test runs: it catches SIGPIPE
// as press does where its argument is true, makes its stderr a pipe whose
// reader has gone, writes to it, and says on stdout how the write went.
func TestHelperProcess(t *testing.T) {
	args := flag.Args()
	if len(args) == 0 {
		t.Skip("the program the pipe test runs, not a test")
	}
	if args[0] == "true" {
		catchBrokenPipe()
	}
	var ends [2]int
	if err := syscall.Pipe(ends[:]); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Close(ends[0]); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Dup2(ends[1], 2); err != nil {
		t.Fatal(err)
	}
	_, err := io.WriteString(os.Stderr, "a line\n") //nolint:forbidigo // the helper writes its own stderr, made a broken pipe, which is what the test is of
	//nolint:forbidigo // the helper says how the write went on its own stdout, which the test reads
	if _, err := fmt.Fprintf(os.Stdout, "the write failed with EPIPE: %v\n", errors.Is(err, syscall.EPIPE)); err != nil {
		t.Fatal(err)
	}
}
