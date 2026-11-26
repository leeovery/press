// Package shell writes words as a POSIX shell reads them back, and reads them
// as it does: the one owner of press's shell quoting, for the commands it
// logs, the templates it fills and the flags a config gives as one line.
package shell

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// bare is a word a shell reads as itself, needing no quotes.
var bare = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// Quote is s as a shell reads it back whole: as it is where it needs no
// quoting, else in single quotes, each single quote in it written '"'"'.
func Quote(s string) string {
	if bare.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// Join is words as one command line a shell reads back word for word.
func Join(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = Quote(w)
	}
	return strings.Join(quoted, " ")
}

// errUnclosed is a line whose quote never closes, or that ends on a
// backslash with nothing for it to escape.
var errUnclosed = errors.New("a quote or a backslash isn't closed")

// Split is line's words as Python's shlex.split reads them, as the Python
// press read binary.version_flags: quotes and backslashes taken away, and
// nothing expanded. Where shlex differs from a shell, Split does as shlex:
// inside double quotes a backslash escapes only " and \, and outside them a
// backslash before a newline keeps the newline.
func Split(line string) ([]string, error) {
	var s splitter
	for _, r := range line {
		s.read(r)
	}
	if s.quote != 0 || s.escaped {
		return nil, fmt.Errorf("split %q: %w", line, errUnclosed)
	}
	s.end()
	return s.words, nil
}

// splitter reads a line a rune at a time into words.
type splitter struct {
	words []string
	word  strings.Builder
	// inWord is whether a word has begun, so that '' is a word, empty.
	inWord bool
	// quote is the quote open, ' or ", or 0.
	quote rune
	// escaped is whether the rune before was a backslash that escapes this one.
	escaped bool
}

func (s *splitter) read(r rune) {
	switch {
	case s.escaped:
		s.escape(r)
	case s.quote == '\'':
		s.inSingle(r)
	case s.quote == '"':
		s.inDouble(r)
	default:
		s.bare(r)
	}
}

func (s *splitter) escape(r rune) {
	s.escaped = false
	if s.quote == '"' && r != '\\' && r != '"' {
		s.word.WriteRune('\\')
	}
	s.word.WriteRune(r)
}

func (s *splitter) inSingle(r rune) {
	if r == '\'' {
		s.quote = 0
		return
	}
	s.word.WriteRune(r)
}

func (s *splitter) inDouble(r rune) {
	switch r {
	case '"':
		s.quote = 0
	case '\\':
		s.escaped = true
	default:
		s.word.WriteRune(r)
	}
}

func (s *splitter) bare(r rune) {
	switch r {
	case ' ', '\t', '\r', '\n':
		s.end()
	case '\'', '"':
		s.quote, s.inWord = r, true
	case '\\':
		s.escaped, s.inWord = true, true
	default:
		s.word.WriteRune(r)
		s.inWord = true
	}
}

// end ends the word begun, if one has.
func (s *splitter) end() {
	if s.inWord {
		s.words = append(s.words, s.word.String())
	}
	s.word.Reset()
	s.inWord = false
}
