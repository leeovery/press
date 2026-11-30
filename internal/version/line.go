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

// Blank is text with the version blanked from each line l matches, so two
// texts that differ only by the version on those lines read the same.
func (l Line) Blank(text string) string {
	return l.match().ReplaceAllLiteralString(text, l.Fill(""))
}

// Matches reports whether text has a line l matches.
func (l Line) Matches(text string) bool { return l.match().MatchString(text) }

// Holds reports whether text has a line l matches, and each such line reads
// l filled with version.
func (l Line) Holds(text, version string) bool {
	found := l.match().FindAllString(text, -1)
	if len(found) == 0 {
		return false
	}
	want := l.Fill(version)
	for _, f := range found {
		if f != want {
			return false
		}
	}
	return true
}

// Fill is the line l matches that reads version.
func (l Line) Fill(version string) string {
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
