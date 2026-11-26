// Package cli is press's command line: its verbs, flags and arguments, read
// with cobra and handed to the Verbs that do them, and the one renderer of
// what went wrong.
package cli

import (
	"io"
	"net/http"
	"time"

	"github.com/leeovery/press/internal/runner"
)

// Process is everything press takes from the process it runs in, read once
// by cmd/press/main.go: nothing below reads the process itself.
type Process struct {
	// Args are press's arguments, its own name left out.
	Args []string
	// Env is the environment press started with, which the runner gives the
	// commands it runs; Getenv reads it.
	Env    []string
	Getenv func(string) string
	// Home is the home folder, "" where HOME isn't set; Temp the temporary
	// folder; Dir the folder press runs in.
	Home, Temp, Dir string
	// Stdout takes what a person asked for, help and the version; Stderr
	// every line press says.
	Stdout, Stderr io.Writer
	// Zone is the Mac's time zone, for logs' times and build numbers.
	Zone *time.Location
	// Runner runs every command press runs, and Finder finds a program on a
	// PATH, as the runner would.
	Runner runner.Runner
	Finder runner.Finder
	// HTTP is the client App Store Connect is asked through, its transport
	// cloned from http.DefaultTransport, and ASCBase the API's base URL.
	HTTP    *http.Client
	ASCBase string
	// TrialProgram is the small binary press signs a copy of to prove it
	// signs with no dialog.
	TrialProgram string
	// Alive reports whether the process pid is running, for a work folder's
	// lock; PID is press's own.
	Alive func(pid int) bool
	PID   int
}
