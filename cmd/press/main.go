// Command press builds, signs, notarises and ships a project's release on a
// Mac. It reads the process once, here, and hands what it read to cli.Run.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/leeovery/press/internal/cli"
	"github.com/leeovery/press/internal/runner"
)

const (
	// ascBase is App Store Connect's API.
	ascBase = "https://api.appstoreconnect.apple.com/v1/"
	// trialProgram is the small binary press signs a copy of to prove it
	// signs with no dialog.
	trialProgram = "/usr/bin/true"
)

func main() { os.Exit(run()) }

func run() int {
	catchBrokenPipe()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	// The first signal ends the run, which then stops its commands and says
	// so. A second Ctrl-C, given back, ends press at once. SIGHUP and SIGTERM
	// stay caught, so ignored: a closing terminal sends SIGHUP twice, and the
	// second mustn't kill press as it stops commands in sessions of their own,
	// which would be left running. Caught, not set to SIG_IGN, which the
	// commands run after would inherit.
	context.AfterFunc(ctx, func() { signal.Reset(os.Interrupt) })
	env := os.Environ()
	exec := runner.Exec{Env: env}
	// Where it can't be read, Dir is "", and the verbs that need a folder say
	// so; os.Getwd fails only when the folder press runs in has gone.
	dir, _ := os.Getwd()
	return cli.Run(ctx, cli.Process{
		Args:         os.Args[1:],
		Env:          env,
		Getenv:       os.Getenv,
		Home:         os.Getenv("HOME"),
		Temp:         os.TempDir(),
		Dir:          dir,
		Stdout:       os.Stdout,
		Stderr:       os.Stderr,
		Zone:         time.Local,
		Runner:       exec,
		Finder:       exec,
		HTTP:         &http.Client{Transport: transport()},
		ASCBase:      ascBase,
		Alive:        alive,
		PID:          os.Getpid(),
		TrialProgram: trialProgram,
	})
}

// catchBrokenPipe catches SIGPIPE. Uncaught, a write to a stderr whose
// reader has gone, as mint's pipe once a hang-up ends mint, ends press there,
// before it stops its commands or writes its last words to the log; caught,
// the write fails with EPIPE and the run goes on. Caught, not ignored: an
// ignored signal stays ignored across exec, a caught one is reset to its
// default, so the commands press runs still die of a broken pipe of theirs.
func catchBrokenPipe() { signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) }

// transport is a clone of http.DefaultTransport, whose dials testguard
// guards in tests, so a client made from it is guarded too.
func transport() http.RoundTripper {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return http.DefaultTransport
}

// alive reports whether the process pid is running: one that exists but
// isn't press's to signal is running too.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
