package runner

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/leeovery/press/internal/format"
)

const (
	// waitDelay is how long a command's output is waited for once it has
	// ended: what holds it open past that is killed.
	waitDelay = 5 * time.Second
	// killGrace is how long the output's copies are given to drain what
	// was written before a kill.
	killGrace = time.Second
)

// Exec runs real programs, each in a session and process group of its own,
// away from press's terminal, with its output captured and standard input
// from the command's Input, else /dev/null. Its environment is Env and the
// command's own after it, but what the command withholds, or the command's
// alone with CleanEnv; a program is found on that environment's PATH.
type Exec struct {
	Env []string
}

var (
	_ Finder     = Exec{}
	_ Withholder = Exec{}
)

// Withhold is e with the variables named left out of the environment every
// command inherits from it, as the signing keychain's password is: a command
// that names one in its own Env passes it on purpose.
func (e Exec) Withhold(names ...string) Runner {
	return Exec{Env: without(e.Env, func(name string) bool { return slices.Contains(names, name) })}
}

// without is env but the variables whose names left reports.
func without(env []string, left func(name string) bool) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return left(name)
	})
}

// Run runs c. A program not found is CodeNotFound; one that runs past c's
// Timeout is killed, with everything it started, and is CodeTimedOut. Ended
// with ctx, it's killed the same way, and says ctx's error. What it started
// and left holding its output is killed once it ends.
func (e Exec) Run(ctx context.Context, c Command) Result {
	return e.run(ctx, c, func(string) {})
}

// runLines is Run, saying each line of output to line as it comes, and why
// a command didn't run or finish, where the program can't say it.
func (e Exec) runLines(ctx context.Context, c Command, line func(string)) Result {
	return e.run(ctx, c, line)
}

func (e Exec) run(ctx context.Context, c Command, line func(string)) Result {
	if err := ctx.Err(); err != nil {
		return untold(Result{Code: -1}, err.Error(), line)
	}
	// os/exec would say only that the program wasn't there.
	if c.Dir != "" && !isDir(c.Dir) {
		return untold(Result{Code: CodeCantRun}, c.Name+" can't run in "+c.Dir+": no such folder", line)
	}
	env := e.environment(c)
	program, ok := e.locate(c, lookup(env, "PATH"))
	if !ok {
		return untold(Result{Code: CodeNotFound}, c.Name+": command not found", line)
	}
	limited, cancel := limit(ctx, c.Timeout)
	defer cancel()
	cmd := exec.CommandContext(limited, program, c.Args...)
	cmd.Env = env
	cmd.Dir = c.Dir
	if c.Input != "" {
		cmd.Stdin = strings.NewReader(c.Input)
		// Only for the copy of Input, which a child that never reads it, and
		// what it started, could hold up.
		cmd.WaitDelay = waitDelay
	}
	// A session of its own, not only a group: a group of press's session
	// would be a background job of its terminal, and a program opening
	// /dev/tty there, as ssh asking for a passphrase does, would stop for
	// good. Its own session has no terminal, so /dev/tty fails at once.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var killed atomic.Int32
	cmd.Cancel = func() error {
		why := killedForTimeout
		if ctx.Err() != nil {
			why = killedForCancel
		}
		if err := killGroup(cmd.Process); err != nil {
			return err
		}
		killed.Store(int32(why))
		return nil
	}
	out, errs := &capture{line: lines{say: line}}, &capture{line: lines{say: line}}
	err := runCapturing(limited, cmd, out, errs, func() bool { return killing(killed.Load()) != killedNot })
	code, reason := outcome(ctx, c, cmd.ProcessState, err, killing(killed.Load()))
	return untold(Result{Code: code, Stdout: out.String(), Stderr: errs.String()}, reason, line)
}

// runCapturing runs cmd, its output copied into out and errs over pipes of
// press's own, and returns what starting or waiting on it came to. Once the
// program has ended, what it started that holds the output past waitDelay, or
// past ctx's end, is killed with its group, as is what outlived a kill
// already; a daemon that let the output go, as git's credential cache does,
// is left to run.
func runCapturing(ctx context.Context, cmd *exec.Cmd, out, errs *capture, killedAlready func() bool) error {
	outR, outW, err := os.Pipe()
	if err != nil {
		return err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_, _ = outR.Close(), outW.Close()
		return err
	}
	cmd.Stdout, cmd.Stderr = outW, errW
	err = cmd.Start()
	// The child has its own copies; press's must go for the reads to end.
	_, _ = outW.Close(), errW.Close()
	if err != nil {
		_, _ = outR.Close(), errR.Close()
		return err
	}
	copied := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		wg.Go(func() { out.copyFrom(outR) })
		wg.Go(func() { errs.copyFrom(errR) })
		wg.Wait()
		close(copied)
	}()
	err = cmd.Wait()
	if held := !letGo(ctx, copied); held || killedAlready() {
		_ = killGroup(cmd.Process)
		// What the killed wrote is still in the pipes: the copies drain it,
		// and end, once the last writer's gone.
		drained(copied, killGrace)
	}
	// What holds the output from a session of its own outlives the kill:
	// closing the reads ends the copies all the same.
	_, _ = outR.Close(), errR.Close()
	<-copied
	return err
}

// letGo reports whether the output was let go, copied closing, within
// waitDelay of the program's end and before ctx ended.
func letGo(ctx context.Context, copied <-chan struct{}) bool {
	select {
	case <-copied:
		return true
	default:
	}
	timer := time.NewTimer(waitDelay)
	defer timer.Stop()
	select {
	case <-copied:
		return true
	case <-timer.C:
	case <-ctx.Done():
	}
	return false
}

// drained reports whether copied closed within grace.
func drained(copied <-chan struct{}, grace time.Duration) bool {
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-copied:
		return true
	case <-timer.C:
		return false
	}
}

// capture is one stream of a command's output: kept whole, and said line by
// line as it comes. One goroutine writes it, then String reads it.
type capture struct {
	bytes.Buffer
	line lines
}

// copyFrom copies r into c until r ends or is closed, then says its last
// line, should it have no newline.
func (c *capture) copyFrom(r io.Reader) {
	// What ends the copy, EOF or the read closed under it, ends it alike.
	_, _ = io.Copy(io.MultiWriter(&c.Buffer, &c.line), r)
	c.line.flush()
}

// killing is why press killed a command's group, if it did.
type killing int32

const (
	// killedNot is a command press didn't kill.
	killedNot killing = iota
	// killedForTimeout is one killed as it ran past its Timeout.
	killedForTimeout
	// killedForCancel is one killed as the run's ctx ended.
	killedForCancel
)

// outcome is the code a run came to, and why it didn't run or finish where
// the program can't say: read from how the process ended first, whatever
// Run's error, so a program that exited is its exit code even where what it
// started held its output past the wait or a deadline. One killed by
// SIGKILL once press killed its group is its timeout, or ctx's error; by any
// other signal, its own SIGSEGV or SIGPIPE racing a timeout among them, -1
// and the signal. No process is ctx's error where ctx had ended, else one
// that couldn't start.
//
// Two windows are accepted: press's kill can land just after the leader was
// reaped, killing only what it left; and in the hold before that kill, the
// group's id could be reused, were every member gone and the id given to a
// new group: unlikely, and accepted.
func outcome(ctx context.Context, c Command, state *os.ProcessState, err error, why killing) (int, string) {
	switch {
	case state == nil && ctx.Err() != nil:
		return -1, ctx.Err().Error()
	case state == nil:
		return CodeCantRun, err.Error()
	case state.Exited():
		return state.ExitCode(), ""
	case !killedBySIGKILL(state):
		return -1, state.String()
	}
	switch why {
	case killedForTimeout:
		return CodeTimedOut, c.Name + " didn't finish within " + format.Seconds(c.Timeout)
	case killedForCancel:
		return -1, ctx.Err().Error()
	case killedNot:
	}
	return -1, state.String()
}

// killedBySIGKILL reports whether the process ended by SIGKILL, the signal
// press kills with.
func killedBySIGKILL(state *os.ProcessState) bool {
	status, ok := state.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGKILL
}

// killGroup kills the process group p leads, its session's: nothing where p
// never started, and os.ErrProcessDone where nothing's left in it to kill,
// which os/exec takes as a process already done. macOS says so with ESRCH,
// or with EPERM where the group's one member is its leader, exited and not
// yet reaped.
func killGroup(p *os.Process) error {
	if p == nil {
		return nil
	}
	err := syscall.Kill(-p.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM) {
		return os.ErrProcessDone
	}
	return err
}

// untold is r with why, the reason it didn't run or finish that the program
// couldn't say itself, as its last line of stderr, said to line too; r as it
// is where there's none.
func untold(r Result, why string, line func(string)) Result {
	if why == "" {
		return r
	}
	line(why)
	if r.Stderr != "" && !strings.HasSuffix(r.Stderr, "\n") {
		r.Stderr += "\n"
	}
	r.Stderr += why
	return r
}

// environment is what c runs with: e's environment, but what c withholds,
// and c's after it, which wins where both name a variable; or c's alone
// with CleanEnv.
func (e Exec) environment(c Command) []string {
	if c.CleanEnv {
		return append([]string{}, c.Env...)
	}
	return append(without(e.Env, c.Withholds), c.Env...)
}

// locate is the program c runs: found on path, or, named by a path relative
// to the folder c runs in, checked there and given to os/exec as it is,
// which runs it from that folder.
func (e Exec) locate(c Command, path string) (string, bool) {
	if strings.Contains(c.Name, "/") && !filepath.IsAbs(c.Name) && c.Dir != "" {
		return c.Name, executable(filepath.Join(c.Dir, c.Name))
	}
	return e.Find(c.Name, path)
}

// limit is ctx ended after timeout as well, where there is one.
func limit(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, timeout)
}

// Find finds the program name in path's folders, as a shell does: the first
// executable file of that name. A name holding a slash is a path, found
// where it's executable. A relative folder in path finds nothing, as it
// would lead wherever press runs.
func (Exec) Find(name, path string) (string, bool) {
	if strings.Contains(name, "/") {
		return name, executable(name)
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if p := filepath.Join(dir, name); executable(p) {
			return p, true
		}
	}
	return "", false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&fs.ModePerm&0o111 != 0
}

// lookup is the value env gives name, the last where it's given twice, as
// the program reads it.
func lookup(env []string, name string) string {
	for _, kv := range slices.Backward(env) {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v
		}
	}
	return ""
}

// lines says each line written to it, without its newline, as it comes; a
// last line with none is said by flush. One goroutine writes it, the one
// copying the stream, and flush follows once that's done.
type lines struct {
	say func(string)
	// part is what's come of a line not yet ended.
	part []byte
}

func (l *lines) Write(p []byte) (int, error) {
	l.part = append(l.part, p...)
	for {
		end := bytes.IndexByte(l.part, '\n')
		if end < 0 {
			return len(p), nil
		}
		l.say(string(l.part[:end]))
		l.part = l.part[end+1:]
	}
}

func (l *lines) flush() {
	if len(l.part) > 0 {
		l.say(string(l.part))
		l.part = nil
	}
}
