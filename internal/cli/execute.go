package cli

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leeovery/press/internal/failure"
)

// Execute runs root on args, shows any error through show, the one renderer
// of errors, with the command it was found on, and returns press's exit code.
// The commands mark their own usage errors, as cobra reads each flag and
// argument; an error a run ended by ctx comes to is an interrupt.
func Execute(ctx context.Context, root *cobra.Command, args []string, show func(*cobra.Command, error)) int {
	if args == nil {
		args = []string{} // given nil, cobra parses the process's own arguments
	}
	if word, ok := unknownVerb(root, args); ok {
		err := noVerb(word)
		show(root, err)
		return failure.ExitCode(err)
	}
	root.SetArgs(args)
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return 0
	}
	if (ctx.Err() != nil || errors.Is(err, context.Canceled)) && !saysWhatTheStopLeft(err) {
		err = failure.Interrupted(err)
	}
	show(cmd, err)
	return failure.ExitCode(err)
}

// saysWhatTheStopLeft reports whether err is an interrupt press worded
// itself, as one that stopped a send that may or may not have gone, so it
// keeps its words and its fix.
func saysWhatTheStopLeft(err error) bool {
	e, ok := errors.AsType[*failure.Error](err)
	return ok && e.Kind == failure.KindInterrupted
}

// unknownVerb is the first word of args that isn't a flag, where it names no
// verb: found before cobra reads the line, which would show help for --help,
// or the version for --version, before it found the word names nothing. The
// root's flags take no value, so every word but a flag is the verb's place.
func unknownVerb(root *cobra.Command, args []string) (string, bool) {
	root.InitDefaultHelpCmd() // so help is found as the verb it is
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		found, _, err := root.Find([]string{arg})
		return arg, err != nil || found == root
	}
	return "", false
}

// sayer says a line to stderr and the run's log, as *logs.Log does.
type sayer interface {
	Say(line string)
}

// Show is the one renderer of errors: "press: <message>", said to stderr and
// the log, then the fix the error carries on a line of its own. A usage error
// is followed on stderr by the help of the command it was found on.
func Show(log sayer, stderr io.Writer) func(*cobra.Command, error) {
	return func(cmd *cobra.Command, err error) {
		log.Say("press: " + err.Error())
		e, ok := errors.AsType[*failure.Error](err)
		if ok && e.Fix != "" {
			log.Say("fix: " + e.Fix)
		}
		if ok && e.Kind == failure.KindUsage {
			// A failed write to stderr has nowhere left to go.
			_, _ = io.WriteString(stderr, "\n"+cmd.Long)
		}
	}
}
