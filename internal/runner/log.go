package runner

import "context"

// Log is where WithLog writes each command, what it said and the code it
// came to: the run's log, *logs.Log, which words a secret command without its
// arguments and leaves out its output. A streamed command's lines come to
// Write from two goroutines at once, one a stream, so it must be safe for
// concurrent use.
type Log interface {
	Command(c Command)
	Output(c Command, r Result)
	Exit(c Command, r Result)
	Write(line string)
}

// lineRunner is a runner that can say each line of a command's output as it
// comes, as Exec can.
type lineRunner interface {
	runLines(ctx context.Context, c Command, line func(string)) Result
}

// WithLog is r with every command it runs written to log, what it said and
// the code it came to: a streamed command's lines as they come, where r can
// stream them, and the rest once it's done. A command's Input never reaches
// the log.
func WithLog(r Runner, log Log) Logged {
	return Logged{r: r, log: log}
}

// Logged is a runner whose every command, and what it said, is written to a
// log: WithLog makes one.
type Logged struct {
	r   Runner
	log Log
}

// Run runs c through the runner WithLog was given, writing it to the log.
func (l Logged) Run(ctx context.Context, c Command) Result {
	l.log.Command(c)
	var res Result
	if lr, ok := l.r.(lineRunner); ok && c.Stream && !c.Secret {
		res = lr.runLines(ctx, c, l.log.Write)
	} else {
		res = l.r.Run(ctx, c)
		l.log.Output(c, res)
	}
	l.log.Exit(c, res)
	return res
}
