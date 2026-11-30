package runner_test

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/press/internal/format"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/runner"
)

// Exec's tests run real processes, so they wait on the real clock: a
// process's end can't be waited on in a synctest bubble. Each wait is a
// handshake over a unix socket the helper's child holds until it ends,
// bounded by a deadline only a broken runner reaches. The program they run
// is this test binary again, as TestHelperProcess, so no outside program
// ever runs.

func TestExec_RunsWithTheEnvironmentGivenAndInputOnStdin(t *testing.T) {
	t.Parallel()
	e := runner.Exec{Env: append(helperEnv(t), "RUNNER_TEST_A=from-exec", "RUNNER_TEST_B=from-exec")}
	c := helper(t, "report", "RUNNER_TEST_A", "RUNNER_TEST_B", "RUNNER_TEST_C")
	c.Env = []string{"RUNNER_TEST_B=from-the-command", "RUNNER_TEST_C=from-the-command"}
	c.Input = "the input\n"

	res := e.Run(t.Context(), c)

	want := "RUNNER_TEST_A=from-exec\nRUNNER_TEST_B=from-the-command\nRUNNER_TEST_C=from-the-command\nthe input\n"
	if got := res.Stdout; res.Code != 0 || got != want {
		t.Errorf("Run(report) = %d, %q (stderr %q), want 0, %q", res.Code, got, res.Stderr, want)
	}
}

func TestExec_CleanEnvGivesOnlyTheCommandsEnv(t *testing.T) {
	t.Parallel()
	e := runner.Exec{Env: []string{"RUNNER_TEST_A=from-exec"}}
	c := helper(t, "report", "RUNNER_TEST_A", "RUNNER_TEST_B")
	c.CleanEnv = true
	c.Env = append(helperEnv(t), "RUNNER_TEST_B=from-the-command")

	res := e.Run(t.Context(), c)

	want := "RUNNER_TEST_A unset\nRUNNER_TEST_B=from-the-command\n"
	if got := res.Stdout; res.Code != 0 || got != want {
		t.Errorf("Run(report) = %d, %q (stderr %q), want 0, %q", res.Code, got, res.Stderr, want)
	}
}

func TestExec_ACommandWithholdsWhatItNamesOfTheRunnersEnvironment(t *testing.T) {
	t.Parallel()
	e := runner.Exec{Env: append(helperEnv(t), "RUNNER_TEST_A=from-exec", "RUNNER_TEST_B=from-exec", "RUNNER_TEST_C=from-exec")}
	c := helper(t, "report", "RUNNER_TEST_A", "RUNNER_TEST_B", "RUNNER_TEST_C")
	c.Withhold = []string{"RUNNER_TEST_A", "RUNNER_TEST_B"}
	c.Env = []string{"RUNNER_TEST_B=from-the-command"}

	res := e.Run(t.Context(), c)

	want := "RUNNER_TEST_A unset\nRUNNER_TEST_B=from-the-command\nRUNNER_TEST_C=from-exec\n"
	if got := res.Stdout; res.Code != 0 || got != want {
		t.Errorf("Run(report), withholding A and B, setting B = %d, %q (stderr %q), want 0, %q", res.Code, got, res.Stderr, want)
	}
}

func TestExec_ACommandWithholdsAPrefixButWhatItInherits(t *testing.T) {
	t.Parallel()
	e := runner.Exec{Env: append(helperEnv(t), "RUNNER_TEST_A=from-exec", "RUNNER_TEST_B1=from-exec", "RUNNER_TEST_B2=from-exec", "RUNNER_TEST_C=from-exec")}
	c := helper(t, "report", "RUNNER_TEST_A", "RUNNER_TEST_B1", "RUNNER_TEST_B2", "RUNNER_TEST_C")
	c.Withhold = []string{"RUNNER_TEST_*"}
	c.Inherit = []string{"RUNNER_TEST_B*", "RUNNER_TEST_C"}

	res := e.Run(t.Context(), c)

	want := "RUNNER_TEST_A unset\nRUNNER_TEST_B1=from-exec\nRUNNER_TEST_B2=from-exec\nRUNNER_TEST_C=from-exec\n"
	if got := res.Stdout; res.Code != 0 || got != want {
		t.Errorf("Run(report), withholding RUNNER_TEST_* but B* and C = %d, %q (stderr %q), want 0, %q", res.Code, got, res.Stderr, want)
	}
}

func TestExec_WithoutInputStdinIsEmpty(t *testing.T) {
	t.Parallel()

	res := runner.Exec{Env: helperEnv(t)}.Run(t.Context(), helper(t, "report"))

	if got := res.Stdout; res.Code != 0 || got != "" {
		t.Errorf("Run(report) = %d, %q (stderr %q), want 0 and nothing read", res.Code, got, res.Stderr)
	}
}

func TestExec_AMissingProgramIsCode127(t *testing.T) {
	t.Parallel()
	// A folder holding the program, but named relatively, finds nothing.
	dir := t.TempDir()
	writeProgram(t, filepath.Join(dir, "press-test-missing"))
	tests := []struct {
		name string
		path string
		prog string
	}{
		{name: "a name on no folder of PATH", path: t.TempDir(), prog: "press-test-missing"},
		{name: "a name in a relative folder", path: "relative" + string(os.PathListSeparator) + t.TempDir(), prog: "press-test-missing"},
		{name: "a path to nothing", path: dir, prog: filepath.Join(t.TempDir(), "press-test-missing")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			res := runner.Exec{Env: []string{"PATH=" + tt.path}}.Run(t.Context(), runner.Command{Name: tt.prog})

			want := runner.Result{Code: runner.CodeNotFound, Stderr: tt.prog + ": command not found"}
			if res != want {
				t.Errorf("Run(%s) = %+v, want %+v", tt.prog, res, want)
			}
		})
	}
}

func TestExec_FindsTheFirstExecutableOnThePath(t *testing.T) {
	t.Parallel()
	first, second := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(first, "press-test-prog"), []byte("not executable\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeProgram(t, filepath.Join(second, "press-test-prog"))
	path := strings.Join([]string{first, second}, string(os.PathListSeparator))

	got, ok := runner.Exec{}.Find("press-test-prog", path)

	if want := filepath.Join(second, "press-test-prog"); !ok || got != want {
		t.Errorf("Find(press-test-prog, %q) = %q, %v, want %q, true", path, got, ok, want)
	}
}

func TestExec_ATimeoutIsCode124AndEndsTheGroup(t *testing.T) {
	t.Parallel()
	type run struct {
		c   runner.Command
		res runner.Result
		ln  *net.UnixListener
	}

	got, timeout := untilReady(t, func(timeout time.Duration, ready string) run {
		socket, ln := listen(t)
		c := helper(t, "group", socket, ready)
		c.Timeout = timeout
		return run{c: c, res: runner.Exec{Env: helperEnv(t)}.Run(t.Context(), c), ln: ln}
	})

	want := runner.Result{Code: runner.CodeTimedOut, Stderr: got.c.Name + " didn't finish within " + format.Seconds(timeout)}
	if got.res != want {
		t.Errorf("Run(group) = %+v, want %+v", got.res, want)
	}
	held := accept(t, got.ln)
	if said := readToTheEnd(t, held); said != "holding\n" {
		t.Errorf("the group's child said %q before its end, want %q", said, "holding\n")
	}
}

func TestExec_CancellingEndsTheGroup(t *testing.T) {
	t.Parallel()
	socket, ln := listen(t)
	e, c := runner.Exec{Env: helperEnv(t)}, helper(t, "group", socket)
	ctx, cancel := context.WithCancel(t.Context())
	var res runner.Result
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	wg.Go(func() { res = e.Run(ctx, c) })

	held := accept(t, ln)
	if line, err := readLine(held); err != nil || line != "holding\n" {
		t.Fatalf("the group's child said %q (%v), want %q", line, err, "holding\n")
	}
	cancel()
	wg.Wait()

	if want := (runner.Result{Code: -1, Stderr: "context canceled"}); res != want {
		t.Errorf("Run(group), cancelled, = %+v, want %+v", res, want)
	}
	if rest := readToTheEnd(t, held); rest != "" {
		t.Errorf("the group's child said %q after it was cancelled, want nothing", rest)
	}
}

func TestExec_WhatACommandLeftHoldingItsOutputEndsWithIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		code  string
		timed bool
		want  runner.Result
	}{
		{name: "exited 0", code: "0", want: runner.Result{Stdout: "hi\n"}},
		{name: "exited 3", code: "3", want: runner.Result{Code: 3, Stdout: "hi\n"}},
		// The deadline passes while the child holds the output, after the
		// program has exited: no timeout of its.
		{name: "exited 0 within its timeout", code: "0", timed: true, want: runner.Result{Stdout: "hi\n"}},
		{name: "exited 3 within its timeout", code: "3", timed: true, want: runner.Result{Code: 3, Stdout: "hi\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			type run struct {
				res  runner.Result
				ln   *net.UnixListener
				took time.Duration
			}

			got, timeout := untilReady(t, func(timeout time.Duration, ready string) run {
				socket, ln := listen(t)
				c := helper(t, "orphan", socket, tt.code, ready)
				if tt.timed {
					c.Timeout = timeout
				}
				start := time.Now()
				res := runner.Exec{Env: helperEnv(t)}.Run(t.Context(), c)
				took := time.Since(start)
				if tt.timed && res.Code == runner.CodeTimedOut {
					// Killed by SIGKILL between its ready file and its
					// exit, as one slow to exit under load is: its ready
					// point is its exit, so it wasn't ready.
					unready(t, ready)
				}
				return run{res: res, ln: ln, took: took}
			})

			if got.res != tt.want {
				t.Errorf("Run(orphan) = %+v, want %+v: a child holding its output doesn't change what the program came to", got.res, tt.want)
			}
			if tt.timed && got.took < timeout {
				t.Errorf("Run(orphan) returned after %v, within its timeout of %v: the deadline must pass while the child holds the output", got.took, timeout)
			}
			readToTheEnd(t, accept(t, got.ln))
		})
	}
}

func TestExec_WhatACommandLeftRunningWithoutItsOutputRuns(t *testing.T) {
	t.Parallel()
	socket, ln := listen(t)

	res := runner.Exec{Env: helperEnv(t)}.Run(t.Context(), helper(t, "daemon", socket))

	if want := (runner.Result{Stdout: "hi\n"}); res != want {
		t.Errorf("Run(daemon) = %+v, want %+v", res, want)
	}
	conn := accept(t, ln)
	line, err := readLine(conn)
	pid, convErr := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || convErr != nil {
		t.Fatalf("the daemon said %q (%v), want its pid", line, err)
	}
	defer func() {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		readToTheEnd(t, conn)
	}()
	if _, err := io.WriteString(conn, "ping\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := readLine(conn); err != nil || line != "pong\n" {
		t.Errorf("the daemon answered %q (%v), want %q: a program's daemon that let its output go must be left to run", line, err, "pong\n")
	}
}

func TestExec_BothStreamsAreReadAsTheyCome(t *testing.T) {
	t.Parallel()
	c := helper(t, "flood")
	// A runner reading one stream after the other would wait for good: so
	// it fails, rather than hangs.
	c.Timeout = time.Minute

	res := runner.Exec{Env: helperEnv(t)}.Run(t.Context(), c)

	wantOut, wantErr := strings.Repeat(chunk('o'), floodChunks), strings.Repeat(chunk('e'), floodChunks)
	if res.Code != 0 || res.Stdout != wantOut || res.Stderr != wantErr {
		t.Errorf("Run(flood) = %d, %d bytes of stdout, %d of stderr, want 0, %d bytes each, as written", res.Code, len(res.Stdout), len(res.Stderr), len(wantOut))
	}
}

func TestExec_WhatAKilledCommandWroteIsAllKept(t *testing.T) {
	t.Parallel()
	var read func() []string

	res, timeout := untilReady(t, func(timeout time.Duration, ready string) runner.Result {
		var log *logs.Log
		log, read = openLog(t)
		socket, ln := listen(t)
		c := helper(t, "fill-then-wait", socket, ready)
		c.Stream, c.Timeout = true, timeout
		slow := &stallingLog{Log: log, stall: func() { awaitTheEnd(ln, timeout+time.Second) }}
		return runner.WithLog(runner.Exec{Env: helperEnv(t)}, slow).Run(t.Context(), c)
	})

	if want := strings.Repeat(line47, filled); res.Code != runner.CodeTimedOut || res.Stdout != want {
		t.Errorf("Run(fill-then-wait), its timeout %v, = %d, %d bytes of stdout, want %d, all %d bytes written before the kill", timeout, res.Code, len(res.Stdout), runner.CodeTimedOut, len(want))
	}
	if got := len(read()); got != filled+3 {
		t.Errorf("the log holds %d lines, want the command, the %d written, the timeout and the code", got, filled)
	}
}

// stallingLog is a log whose first line written stalls the copy of the
// output until stall returns, once the command is killed, so what the
// command wrote is still in the pipe when it's killed, and the copy has
// all Exec's grace after the kill to drain it.
type stallingLog struct {
	runner.Log
	stall func()
	once  sync.Once
}

func (l *stallingLog) Write(line string) {
	l.once.Do(l.stall)
	l.Log.Write(line)
}

// awaitTheEnd waits for the helper's connection on ln to close, as it does
// once the helper is killed, or for within to pass where the helper never
// connected, or never ended.
func awaitTheEnd(ln *net.UnixListener, within time.Duration) {
	deadline := time.Now().Add(within)
	if err := ln.SetDeadline(deadline); err != nil {
		return
	}
	conn, err := ln.Accept()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetReadDeadline(deadline); err == nil {
		_, _ = io.Copy(io.Discard, conn)
	}
}

func TestExec_ARunWhoseContextHasEndedRunsNothing(t *testing.T) {
	t.Parallel()
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name string
		c    runner.Command
	}{
		{name: "a program", c: helper(t, "report")},
		{name: "a program not found", c: runner.Command{Name: "press-test-missing"}},
		{name: "a folder that isn't there", c: runner.Command{Name: "./press-test-missing", Dir: filepath.Join(t.TempDir(), "gone")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			res := runner.Exec{Env: helperEnv(t)}.Run(ended, tt.c)

			if want := (runner.Result{Code: -1, Stderr: "context canceled"}); res != want {
				t.Errorf("Run(%s), the context ended, = %+v, want %+v", tt.c.Name, res, want)
			}
		})
	}
}

func TestExec_ACommandThatCantStartSaysWhy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	garbage := filepath.Join(dir, "garbage")
	if err := os.WriteFile(garbage, []byte("not a program\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone")
	tests := []struct {
		name string
		c    runner.Command
		want string
	}{
		{name: "a folder that isn't there", c: runner.Command{Name: garbage, Dir: gone}, want: garbage + " can't run in " + gone + ": no such folder"},
		{name: "a file that's no program", c: runner.Command{Name: garbage}, want: "fork/exec " + garbage + ": exec format error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			res := runner.Exec{}.Run(t.Context(), tt.c)

			if want := (runner.Result{Code: runner.CodeCantRun, Stderr: tt.want}); res != want {
				t.Errorf("Run(%s) = %+v, want %+v", tt.c.Name, res, want)
			}
		})
	}
}

func TestExec_ASignalledExitSaysTheSignal(t *testing.T) {
	t.Parallel()

	res := runner.Exec{Env: helperEnv(t)}.Run(t.Context(), helper(t, "die"))

	if want := (runner.Result{Code: -1, Stderr: "signal: killed"}); res != want {
		t.Errorf("Run(die) = %+v, want %+v", res, want)
	}
}

func TestExec_ARelativePathRunsFromTheCommandsFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	linkHelper(t, dir)
	c := helper(t, "report", "RUNNER_TEST_A")
	c.Name, c.Dir = "./bin/helper", dir

	res := runner.Exec{Env: append(helperEnv(t), "RUNNER_TEST_A=ran")}.Run(t.Context(), c)

	if want := (runner.Result{Stdout: "RUNNER_TEST_A=ran\n"}); res != want {
		t.Errorf("Run(./bin/helper) in %s = %+v, want %+v", dir, res, want)
	}
}

// It changes the folder the process runs in, so runs alone.
func TestExec_ARelativePathInARelativeFolderRunsFromThatFolder(t *testing.T) {
	root := t.TempDir()
	linkHelper(t, filepath.Join(root, "work"))
	t.Chdir(root)
	tests := []struct {
		name string
		dir  string
		want runner.Result
	}{
		{name: "a folder that's there", dir: "work", want: runner.Result{Stdout: "RUNNER_TEST_A=ran\n"}},
		{name: "a folder that isn't", dir: "gone", want: runner.Result{Code: runner.CodeCantRun, Stderr: "./bin/helper can't run in gone: no such folder"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := helper(t, "report", "RUNNER_TEST_A")
			c.Name, c.Dir = "./bin/helper", tt.dir

			res := runner.Exec{Env: append(helperEnv(t), "RUNNER_TEST_A=ran")}.Run(t.Context(), c)

			if res != tt.want {
				t.Errorf("Run(./bin/helper) in %s = %+v, want %+v", tt.dir, res, tt.want)
			}
		})
	}
}

// linkHelper links this test binary into dir as bin/helper.
func linkHelper(t *testing.T, dir string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(dir, "bin", "helper")); err != nil {
		t.Fatal(err)
	}
}

func TestExec_KillingAGroupWithNothingLeftIsAProcessDone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// reaped is whether the leader is waited on before the kill: else
		// it's a zombie, its group's one member.
		reaped bool
	}{
		{name: "the leader reaped", reaped: true},
		{name: "the leader exited, not yet reaped"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := helper(t, "report")
			leader := exec.CommandContext(t.Context(), c.Name, c.Args...)
			leader.Env = helperEnv(t)
			leader.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			out, err := leader.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := leader.Start(); err != nil {
				t.Fatal(err)
			}
			// Its stdout ends as it exits.
			if _, err := io.ReadAll(out); err != nil {
				t.Fatal(err)
			}
			if tt.reaped {
				_ = leader.Wait()
			}

			err = runner.KillGroup(leader.Process)

			if !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("KillGroup = %v, want os.ErrProcessDone, which os/exec takes as done", err)
			}
			if !tt.reaped {
				_ = leader.Wait()
			}
		})
	}
}

func TestExec_AWithheldVariableNeverReachesACommand(t *testing.T) {
	t.Parallel()
	e := runner.Exec{Env: append(helperEnv(t), "APPLE_SIGNING_PASSWORD=test-password", "RUNNER_TEST_A=kept")}

	res := e.Withhold("APPLE_SIGNING_PASSWORD").Run(t.Context(), helper(t, "report", "APPLE_SIGNING_PASSWORD", "RUNNER_TEST_A"))

	if want := (runner.Result{Stdout: "APPLE_SIGNING_PASSWORD unset\nRUNNER_TEST_A=kept\n"}); res != want {
		t.Errorf("Run(report), withholding the password, = %+v, want %+v", res, want)
	}
	if !slices.Contains(e.Env, "APPLE_SIGNING_PASSWORD=test-password") {
		t.Errorf("Withhold changed the runner it was called on: %q", e.Env)
	}
}

// TestHelperProcess is the program Exec's tests run: this test binary again,
// told what to do by the arguments after "--". As a test of its own, it does
// nothing.
func TestHelperProcess(t *testing.T) {
	args := flag.Args()
	if len(args) == 0 {
		t.Skip("the program Exec's tests run, not a test")
	}
	switch args[0] {
	case "report":
		report(t, args[1:])
	case "lines":
		fmt.Print("one\ntwo")
		fmt.Fprint(os.Stderr, "three\n") //nolint:forbidigo // the helper process writes its own stderr, which is what the test reads
	case "group":
		holdInAChild(t, args[1:]...)
	case "hold":
		hold(t, args[1], args[2:]...)
	case "orphan":
		leaveAChild(t, args[1], os.Stdout) //nolint:forbidigo // the child holds the helper process's own stdout, which is what the test is about
		fmt.Print("hi\n")
		code, err := strconv.Atoi(args[2])
		if err != nil {
			t.Fatal(err)
		}
		markReady(t, args[3])
		os.Exit(code) //nolint:forbidigo // the helper process exits with the code the test reads
	case "daemon":
		leaveAChild(t, args[1], nil)
		fmt.Print("hi\n")
	case "answer":
		answer(t)
	case "die":
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL) //nolint:forbidigo // the helper process kills itself, which is what the test reads
		<-t.Context().Done()
	case "tty":
		openTheTerminal()
	case "under-a-terminal":
		openTheTerminal()
		res := runner.Exec{Env: os.Environ()}.Run(t.Context(), helper(t, "tty")) //nolint:forbidigo // the helper process hands its own environment on, as main does
		fmt.Print(res.Stdout)
	case "flood":
		flood(t)
	case "fill-then-wait":
		conn := connect(t, args[1])
		fmt.Print(strings.Repeat(line47, filled))
		markReady(t, args[2])
		<-t.Context().Done()
		runtime.KeepAlive(conn)
	case "say-then-wait":
		fmt.Print("started\n")
		markReady(t, args[1])
		<-t.Context().Done()
	default:
		t.Fatalf("TestHelperProcess: %q names nothing to do", args[0])
	}
	os.Exit(0) //nolint:forbidigo // the helper process ends before the test binary prints PASS into what the test reads
}

// report prints each variable named, as NAME=value or NAME unset, then
// what came on stdin.
func report(t *testing.T, names []string) {
	t.Helper()
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok { //nolint:forbidigo // the helper process reports its own environment, which is what the test reads
			fmt.Printf("%s=%s\n", name, value)
			continue
		}
		fmt.Printf("%s unset\n", name)
	}
	in, err := io.ReadAll(os.Stdin) //nolint:forbidigo // the helper process reads its own stdin, which is what the test gives it
	if err != nil {
		t.Fatal(err)
	}
	fmt.Print(string(in))
}

// leaveAChild connects to the socket, then starts this binary again, in this
// one's process group, holding the connection, and stdout where it's given,
// and leaves it running, answering pings.
func leaveAChild(t *testing.T, socket string, stdout *os.File) {
	t.Helper()
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	held, err := conn.(*net.UnixConn).File()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), self, "-test.run=^TestHelperProcess$", "-test.timeout=5m", "--", "answer")
	if stdout != nil {
		child.Stdout = stdout
	}
	child.ExtraFiles = []*os.File{held}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
}

// line47 is a line of 48 bytes, newline and all.
var line47 = strings.Repeat("x", 47) + "\n"

// filled is how many of line47 fill-then-wait writes: under a pipe's 64
// KiB, so all are written whether press reads them or not.
const filled = 1000

// floodChunks are how many chunks flood writes to each stream, a stream
// after the other, chunk by chunk: 1 MiB each, well past a pipe's buffer.
const floodChunks = 256

// flood writes floodChunks of 4 KiB to stdout and stderr in turn.
func flood(t *testing.T) {
	t.Helper()
	out, errs := chunk('o'), chunk('e')
	for range floodChunks {
		if _, err := io.WriteString(os.Stdout, out); err != nil { //nolint:forbidigo // the helper process writes its own stdout, which is what the test reads
			t.Fatal(err)
		}
		if _, err := io.WriteString(os.Stderr, errs); err != nil { //nolint:forbidigo // the helper process writes its own stderr, which is what the test reads
			t.Fatal(err)
		}
	}
}

// chunk is 4 KiB of b, as a line.
func chunk(b byte) string {
	return strings.Repeat(string(b), 4095) + "\n"
}

// answer says its pid on the connection it was handed as fd 3, then answers
// each ping with a pong until it's killed.
func answer(t *testing.T) {
	t.Helper()
	conn, err := net.FileConn(os.NewFile(3, "held"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "%d\n", os.Getpid()); err != nil { //nolint:forbidigo // the child says its own pid, so the test can end it
		t.Fatal(err)
	}
	pings := bufio.NewScanner(conn)
	for pings.Scan() {
		_, _ = io.WriteString(conn, "pong\n")
	}
	<-t.Context().Done()
}

// openTheTerminal says whether the process could open its terminal.
func openTheTerminal() {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		fmt.Print("no terminal\n")
		return
	}
	_ = f.Close()
	fmt.Print("a terminal\n")
}

// holdInAChild starts this binary again, in this one's process group,
// holding a connection to the socket, args[0], and handing it any ready
// file, then waits to be killed.
func holdInAChild(t *testing.T, args ...string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), self, append([]string{"-test.run=^TestHelperProcess$", "-test.timeout=5m", "--", "hold"}, args...)...)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	<-t.Context().Done()
}

// connect connects to the socket, which the process's end closes.
func connect(t *testing.T, socket string) net.Conn {
	t.Helper()
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

// hold connects to the socket, says it's holding, makes the ready file
// where it's given one, then waits to be killed, its end closing the
// connection.
func hold(t *testing.T, socket string, ready ...string) {
	t.Helper()
	conn := connect(t, socket)
	if _, err := io.WriteString(conn, "holding\n"); err != nil {
		t.Fatal(err)
	}
	for _, path := range ready {
		markReady(t, path)
	}
	<-t.Context().Done()
}

// untilReady is what run gives, run with a timeout, and that timeout: a
// second, then a second more each time the helper it runs was killed
// before it made the file ready, as one slow to start under load is. So a
// test of a timeout counts it, in effect, from the helper's start, and
// passes the helper's own ready point by under a second: a second's steps,
// not doubling, keep a deadline that must pass within Exec's 5-second hold
// past the program's end within it.
func untilReady[R any](t *testing.T, run func(timeout time.Duration, ready string) R) (R, time.Duration) {
	t.Helper()
	const most = 30 * time.Second
	for timeout := time.Second; ; timeout += time.Second {
		ready := filepath.Join(t.TempDir(), "ready")
		got := run(timeout, ready)
		if _, err := os.Stat(ready); err == nil {
			return got, timeout
		}
		if timeout >= most {
			t.Fatalf("the helper wasn't ready within a timeout of %v, tried a second at a time", most)
		}
	}
}

// markReady makes the file at path, saying the helper got as far as the
// test needs it to before its timeout.
func markReady(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// unready removes the file at path, if the helper made it, saying the
// helper didn't get as far as the test needs it to before its timeout.
func unready(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

// helper is a command running TestHelperProcess with args. Its own time limit
// outlasts every deadline here, so a child a broken runner left running
// can't end itself before a test has seen it.
func helper(t *testing.T, args ...string) runner.Command {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return runner.Command{Name: self, Args: append([]string{"-test.run=^TestHelperProcess$", "-test.timeout=5m", "--"}, args...)}
}

// helperEnv is what a helper process needs of its environment: a temporary
// folder of the test's own for its guard, and, under the race detector, no
// second's sleep as it exits.
func helperEnv(t *testing.T) []string {
	t.Helper()
	return []string{"TMPDIR=" + t.TempDir(), "GORACE=atexit_sleep_ms=0"}
}

// writeProgram writes an executable file at path, which nothing runs.
func writeProgram(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// listen listens on a unix socket in a short folder of the test's own.
func listen(t *testing.T) (string, *net.UnixListener) {
	t.Helper()
	dir, err := os.MkdirTemp("", "rt") //nolint:usetesting // t.TempDir's path, holding the test's name, can pass the 104 bytes macOS allows a unix socket's
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "held.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return socket, ln
}

// accept takes the connection the helper's child made, failing the test where
// none comes within a minute.
func accept(t *testing.T, ln *net.UnixListener) net.Conn {
	t.Helper()
	if err := ln.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	conn, err := ln.Accept()
	if err != nil {
		t.Fatalf("no child of the helper connected: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// readLine reads from conn up to and including a newline, giving up where
// none comes within a minute.
func readLine(conn net.Conn) (string, error) {
	if err := conn.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
		return "", err
	}
	var line []byte
	buf := make([]byte, 1)
	for !strings.HasSuffix(string(line), "\n") {
		if _, err := conn.Read(buf); err != nil {
			return string(line), err
		}
		line = append(line, buf[0])
	}
	return string(line), nil
}

// readToTheEnd reads conn until its other end closes, as it does when its
// process ends, failing the test where it's still open a minute on.
func readToTheEnd(t *testing.T, conn net.Conn) string {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(conn)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the helper's child still holds its connection a minute on, having said %q: its group outlived the run", got)
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}
