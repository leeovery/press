package version

import (
	"regexp"
	"strings"
)

// Line is a line pattern: the text of a line a version is written on, with
// Placeholder, once, where the version stands. Text matches it where it
// holds the pattern's text before Placeholder, then a version, then its text
// after. The version is numbers joined by dots, as 1.0 or 1.2.3, then a
// pre-release, as -rc.1, and a build, as +5, each if there: as long as it
// can be that the text after follows. A slot that's empty, or holds
// anything but a version, as YES or $(BASE), is no match.
type Line string

// Count is how many versions text holds where l matches it.
func (l Line) Count(text string) int { return len(l.match().FindAllStringIndex(text, -1)) }

// WithVersion is text with each version where l matches it set to version.
func (l Line) WithVersion(text, version string) string {
	return l.match().ReplaceAllLiteralString(text, l.fill(version))
}

// Blank is text with each version where l matches it blanked, so two texts
// that differ only by those versions read the same. The version is blanked
// to a NUL, which no text file holds, so a line whose version was emptied
// doesn't read as a version blanked.
func (l Line) Blank(text string) string { return l.WithVersion(text, "\x00") }

// fill is the text l matches that reads version.
func (l Line) fill(version string) string {
	return strings.Replace(string(l), Placeholder, version, 1)
}

func (l Line) match() *regexp.Regexp {
	head, tail, _ := strings.Cut(string(l), Placeholder)
	return regexp.MustCompile(regexp.QuoteMeta(head) + slotPattern + regexp.QuoteMeta(tail))
}
