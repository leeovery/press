package version

import (
	"regexp"
	"strings"
)

// Line is a line pattern: the text of a line a version is written on, with
// Placeholder, once, where the version stands. A line matches it where it
// holds the pattern's text before Placeholder, then the version, then its
// text after; with nothing after, the version runs to the end of the line.
// The version is one character or more, and ends a line before its \r or \n.
type Line string

// Matches reports whether text has a line l matches.
func (l Line) Matches(text string) bool { return l.match().MatchString(text) }

// WithVersion is text with each version on a line l matches set to version.
func (l Line) WithVersion(text, version string) string {
	return l.match().ReplaceAllLiteralString(text, l.fill(version))
}

// Blank is text with each version on a line l matches blanked, so two texts
// that differ only by those versions read the same. The version is blanked
// to a NUL, which no text file holds, so a line whose version was emptied
// doesn't read as a version blanked.
func (l Line) Blank(text string) string { return l.WithVersion(text, "\x00") }

// fill is the line l matches that reads version.
func (l Line) fill(version string) string {
	return strings.Replace(string(l), Placeholder, version, 1)
}

// match matches each line l matches: the version is the shortest run of the
// line's characters that the pattern's text after Placeholder follows.
func (l Line) match() *regexp.Regexp {
	head, tail, _ := strings.Cut(string(l), Placeholder)
	rest := `[^\r\n]+`
	if tail != "" {
		rest = `[^\r\n]+?` + regexp.QuoteMeta(tail)
	}
	return regexp.MustCompile(regexp.QuoteMeta(head) + rest)
}
