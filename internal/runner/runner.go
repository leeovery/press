// Package runner is the one place press starts a process: what a command is,
// what it came to, the runner that runs it for real, and the runner that logs
// each one it runs.
package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/shell"
)

// The codes a run comes to where the program never ran or never finished, as
// a shell gives them.
const (
	// CodeNotFound is a program not found where the command's PATH looks.
	CodeNotFound = 127
	// CodeTimedOut is a command that ran past its Timeout and was ended.
	CodeTimedOut = 124
	// CodeCantRun is a program found that couldn't be started: no folder to
	// run in, or a file that's no program.
	CodeCantRun = 126
)

// Command is one run of a program.
type Command struct {
	// Name is the program: found on the command's PATH, or a path.
	Name string
	Args []string
	// Dir is where it runs; "" for where press runs.
	Dir string
	// Env is added to the runner's environment, or is the whole of it with
	// CleanEnv.
	Env      []string
	CleanEnv bool
	// Withhold names variables the command doesn't inherit from the
	// runner's environment, as a Withholder leaves them out of every
	// command's, each a name or a prefix ending in *; Inherit those it
	// inherits all the same. Its own Env may set any still.
	Withhold, Inherit []string
	// Input is the program's standard input; without it, /dev/null. It's
	// never logged.
	Input string
	// Timeout ends the command, and everything it started, once it has run
	// this long; zero for no limit but the run's own.
	Timeout time.Duration
	// Secret keeps the command's arguments and output out of the log, as for
	// a command line holding a password.
	Secret bool
	// Stream writes each line of output to the log as it comes, so a long
	// build can be followed with tail -f.
	Stream bool
}

// String is c as the log writes it: its argv quoted as a shell reads it
// back, or, for a secret command, "<name> … (secret)". Never its Input or
// Env.
func (c Command) String() string {
	if c.Secret {
		return c.Name + " … (secret)"
	}
	return shell.Join(append([]string{c.Name}, c.Args...))
}

// Withholds reports whether c doesn't inherit the variable name from the
// runner's environment: Withhold names it, and Inherit doesn't.
func (c Command) Withholds(name string) bool {
	return names(c.Withhold, name) && !names(c.Inherit, name)
}

// names reports whether any of patterns, each a name or a prefix ending in
// *, names the variable name.
func names(patterns []string, name string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool {
		if prefix, isPrefix := strings.CutSuffix(p, "*"); isPrefix {
			return strings.HasPrefix(name, prefix)
		}
		return name == p
	})
}

// GoString is c as String gives it, so %#v leaks nothing String hides.
func (c Command) GoString() string { return c.String() }

// LogValue is c as String gives it, for slog.
func (c Command) LogValue() slog.Value { return slog.StringValue(c.String()) }

// MarshalJSON is c as String gives it, a JSON string, so encoding/json, as
// slog's JSON handler, can't print its secret arguments, Env or Input.
func (c Command) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

// Result is what a run came to: its exit code and what it printed.
type Result struct {
	Code   int
	Stdout string
	Stderr string
}

// Both is what the run printed, its standard output then its error, each
// trimmed, a blank part left out.
func (r Result) Both() string {
	var parts []string
	for _, part := range []string{strings.TrimSpace(r.Stdout), strings.TrimSpace(r.Stderr)} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n")
}

// OK reports whether the run exited 0.
func (r Result) OK() bool { return r.Code == 0 }

// Runner runs commands. A command that ends with ctx gives no code worth
// reading: the caller asks ctx.
type Runner interface {
	Run(ctx context.Context, c Command) Result
}

// Withholder is a Runner that can leave variables out of the environment
// every command it runs inherits, as press's runner must the signing
// keychain's password.
type Withholder interface {
	Runner
	// Withhold is the runner with the variables named left out.
	Withhold(names ...string) Runner
}

// Finder finds a program by name in the folders of path, a PATH's value.
type Finder interface {
	Find(name, path string) (string, bool)
}

// Must runs c, failing with why, press's words for what it was doing, and
// what the command said, where it exits other than 0: never what a secret
// command said, which the log would then hold. A run ended with ctx fails with
// ctx's error, which reads as an interrupt.
func Must(ctx context.Context, r Runner, c Command, why string) (Result, error) {
	res, err := Try(ctx, r, c, why)
	if err != nil || res.OK() {
		return res, err
	}
	if said := res.Both(); said != "" && !c.Secret {
		return res, failure.Failf("%s: %s", why, said)
	}
	return res, failure.Fail(why, "")
}

// Try runs c, failing only where the run ended with ctx, with ctx's error
// wrapped in why, which reads as an interrupt: how c exited is the caller's
// to read.
func Try(ctx context.Context, r Runner, c Command, why string) (Result, error) {
	res := r.Run(ctx, c)
	if err := ctx.Err(); err != nil {
		return res, fmt.Errorf("%s: %w", why, err)
	}
	return res, nil
}
