// Package failure is press's errors as people read them: what went wrong, how
// to put it right, and the kind of failure it was, which ExitCode maps to the
// code press exits with.
package failure

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Kind is the kind of failure an error is, which a script reading press's
// exit code branches on.
type Kind int

// The kinds of failure. The zero value is the plain failure, as any error
// press didn't make is.
const (
	// KindFailed is a run that couldn't do what it was asked.
	KindFailed Kind = iota
	// KindUsage is a command line press can't read.
	KindUsage
	// KindConfig is a config file missing, unreadable or invalid.
	KindConfig
	// KindWaiting is Apple not finished within press's wait: the same
	// command run again picks it up.
	KindWaiting
	// KindInterrupted is a run stopped by Ctrl-C or SIGTERM.
	KindInterrupted
)

func (k Kind) String() string {
	switch k {
	case KindFailed:
		return "failed"
	case KindUsage:
		return "usage"
	case KindConfig:
		return "config"
	case KindWaiting:
		return "waiting"
	case KindInterrupted:
		return "interrupted"
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

// Error is a failure press says to the person who ran it: What went wrong, in
// press's words for what it was doing, and the Fix that puts it right, which
// the renderer shows apart from it.
type Error struct {
	Kind Kind
	What string
	Fix  string
	// Err is the cause, for errors.Is and errors.AsType: What already says it.
	Err error
}

func (e *Error) Error() string { return e.What }

func (e *Error) Unwrap() error { return e.Err }

// Fail is a failure saying what went wrong, and the fix, "" where there's none.
func Fail(what, fix string) error {
	return &Error{Kind: KindFailed, What: what, Fix: fix}
}

// Doc is the address of page, a path under the user docs as
// "reference/press-toml.md", for a fix to point at.
func Doc(page string) string {
	return "https://github.com/leeovery/press/blob/main/docs/" + page
}

// JoinFixes is each fix given, as sentences of one fix: an empty one, as a
// Mac's machine.toml may leave a fix, is left out.
func JoinFixes(fixes ...string) string {
	var given []string
	for _, f := range fixes {
		if f != "" {
			given = append(given, f)
		}
	}
	return strings.Join(given, ". ")
}

// Failf is a failure worded as fmt.Errorf words it, wrapping what its %w
// verbs name.
func Failf(format string, args ...any) error {
	return newf(KindFailed, format, args...)
}

// Usage is a command line press can't read, saying what's wrong with it,
// and the fix.
func Usage(what, fix string) error {
	return &Error{Kind: KindUsage, What: what, Fix: fix}
}

// Usagef is a command line press can't read, worded as fmt.Errorf words it.
func Usagef(format string, args ...any) error {
	return newf(KindUsage, format, args...)
}

// Configf is a config file that's missing, unreadable or invalid, the
// message after the file's name, as "<file>: <message>".
func Configf(file, format string, args ...any) error {
	return newf(KindConfig, "%s: "+format, append([]any{file}, args...)...)
}

// Waitingf is a wait that ran out before Apple finished, worded as
// fmt.Errorf words it, with fix, how to pick it up again: such a wait counts
// its own time, as a context deadline reads as an interrupt.
func Waitingf(fix, format string, args ...any) error {
	e := newf(KindWaiting, format, args...)
	e.Fix = fix
	return e
}

// Interrupted is a run stopped by Ctrl-C or SIGTERM, said as the person did
// it, "interrupted", whatever err, what the stop left, says.
func Interrupted(err error) error {
	return &Error{Kind: KindInterrupted, What: "interrupted", Err: err}
}

func newf(kind Kind, format string, args ...any) *Error {
	err := fmt.Errorf(format, args...)
	e := &Error{Kind: kind, What: err.Error()}
	if strings.Contains(format, "%w") {
		e.Err = err
	}
	return e
}

// ExitCode is the code press exits with after err: the one table of them.
// An interrupt is 130 whatever wraps it, as the shell reports one.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	e, ok := errors.AsType[*Error](err)
	if !ok {
		return 1
	}
	switch e.Kind {
	case KindFailed:
		return 1
	case KindUsage:
		return 2
	case KindConfig:
		return 3
	case KindWaiting:
		return 4
	case KindInterrupted:
		return 130
	}
	return 1
}
