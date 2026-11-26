// Package logs is a run's transcript: each line press says goes to stderr and
// to the run's log, each command it runs to the log, a secret one without its
// arguments or output, and old logs are pruned.
package logs

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/leeovery/press/internal/format"
	"github.com/leeovery/press/internal/runner"
)

// Announce is whether Open says the log's header on stderr as well as writing
// it to the log.
type Announce int

// The ways Open treats the header. The zero value says it, as every verb but
// check does.
const (
	// AnnounceHeader says the header on stderr and writes it to the log.
	AnnounceHeader Announce = iota
	// AnnounceNothing writes the header to the log alone, as check does.
	AnnounceNothing
)

// Log is a run's transcript. Until Open, what it's told goes to stderr, and
// what's written is held, then written in once the log first opens: the
// commands a run asks before it knows which release it is, git's and
// xcodebuild's among them.
type Log struct {
	// Now is the clock the header reads, time.Now where nil.
	Now func() time.Time

	stderr io.Writer
	zone   *time.Location

	mu   sync.Mutex // guards what follows, held across each write so lines never interleave
	file *os.File
	path string
	// held are the lines written before the log first opened; opened is
	// whether it has.
	held   []string
	opened bool
}

// New is a log saying its lines on stderr, its header's time in zone, UTC
// where zone is nil.
func New(stderr io.Writer, zone *time.Location) *Log {
	return &Log{stderr: stderr, zone: cmp.Or(zone, time.UTC)}
}

// Open has the log write to the file at path, made private to its owner, its
// folder too, and appended to where it's there: a release's log is shared by
// every verb of the release. It writes the header, "== press <args>, <time>,
// logged to <path>", saying it on stderr unless announce says not to. Opening
// the path it's already writing to does nothing.
func (l *Log) Open(path string, announce Announce, args []string) error {
	l.mu.Lock()
	if path == l.path {
		l.mu.Unlock()
		return nil
	}
	err := l.openFile(path)
	l.mu.Unlock()
	if err != nil {
		return err
	}
	header := fmt.Sprintf("== press %s, %s, logged to %s", strings.Join(args, " "), format.Time(l.now().In(l.zone)), path)
	if announce == AnnounceHeader {
		l.Say(header)
	} else {
		l.Write(header)
	}
	l.writeHeld()
	return nil
}

// writeHeld writes in the lines held from before the log first opened,
// after its header.
func (l *Log) writeHeld() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.held {
		_, _ = io.WriteString(l.file, line+"\n")
	}
	l.held = nil
}

func (l *Log) now() time.Time {
	if l.Now == nil {
		return time.Now()
	}
	return l.Now()
}

// openFile replaces the file written to with the one at path. Its caller
// holds mu.
func (l *Log) openFile(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("open the log: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("open the log: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("open the log: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		return fmt.Errorf("open the log: %w", errors.Join(err, f.Close()))
	}
	closeErr := l.closeFile()
	l.file, l.path, l.opened = f, path, true
	if closeErr != nil {
		return fmt.Errorf("close the log before: %w", closeErr)
	}
	return nil
}

// Say writes line to the log, then says it on stderr: a stderr whose
// reader has gone, as mint's once mint dies, loses the line, never the log
// its writing, and doesn't stop the run.
func (l *Log) Say(line string) {
	l.Write(line)
	// A line stderr can't take has nowhere left to go.
	_, _ = io.WriteString(l.stderr, line+"\n")
}

// Sayf says a line worded as fmt.Sprintf words it.
func (l *Log) Sayf(msg string, args ...any) {
	l.Say(fmt.Sprintf(msg, args...))
}

// Write writes line to the log alone: held until it first opens, and
// nowhere once it's closed.
func (l *Log) Write(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.file != nil:
		// As in press before: a line the log can't take doesn't stop the run.
		_, _ = io.WriteString(l.file, line+"\n")
	case !l.opened:
		l.held = append(l.held, line)
	}
}

// Command writes c to the log as "$ <argv>", quoted as a shell reads it back;
// a secret command as "$ <name> … (secret)".
func (l *Log) Command(c runner.Command) {
	l.Write("$ " + c.String())
}

// Output writes what c said, as r has it, to the log: nothing of a secret
// command's.
func (l *Log) Output(c runner.Command, r runner.Result) {
	if said := r.Both(); said != "" && !c.Secret {
		l.Write(said)
	}
}

// Exit writes the code c came to, as r has it, to the log, a secret
// command's too: "(exit <code>)".
func (l *Log) Exit(_ runner.Command, r runner.Result) {
	l.Write(fmt.Sprintf("(exit %d)", r.Code))
}

// Close closes the log's file, if it's open: what's told after goes to stderr
// alone.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closeFile()
}

func (l *Log) closeFile() error {
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file, l.path = nil, ""
	return err
}
