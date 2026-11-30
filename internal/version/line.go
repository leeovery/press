package version

import (
	"regexp"
	"strings"
)

// The version slot of a line pattern. Closed, with the pattern's text after
// it, it holds a release's version, and a build after it, as 1.2.3-rc.1+5:
// the text after bounds it. Open, at the pattern's end, it holds a version's
// three numbers alone, and what follows them is the file's own text.
const (
	closedSlot = releasePattern + `(?:\+[0-9A-Za-z.-]+)?`
	openSlot   = numbersPattern
)

// Line is a line pattern: the text of a line a version is written on, with
// Placeholder, once, where the version stands. Text matches it where it
// holds the pattern's text before Placeholder, then a version, then its text
// after. With text after Placeholder, the version is a release's, as 1.2.3
// or 1.2.3-rc.1, a build after it too; with none, it's the three numbers
// alone, and what follows them, as -alpine3.19 or .5, is the file's own. A
// slot that's empty, or holds anything else, as 1.0, YES or $(BASE), is no
// match, and stays as it is. So a file whose other lines read as the
// pattern does, as Cargo.toml's dependencies' version lines, can't take one.
type Line string

// Count is how many versions text holds where l matches it.
func (l Line) Count(text string) int { return len(l.match().FindAllStringIndex(text, -1)) }

// WithVersion is text with each version where l matches it set to version.
func (l Line) WithVersion(text, version string) string {
	return l.match().ReplaceAllLiteralString(text, l.fill(version))
}

// Blank is text with each version where l matches it blanked, so two texts
// that differ only by those versions read the same. It reads each slot as
// closed, so a pre-release written in a slot at the pattern's end, or over
// one, blanks as a version: it's what the checkout check compares, and a
// tag that kept other text after the numbers is Beyond's to refuse. The
// version is blanked to a NUL, which no text file holds, so a line whose
// version was emptied doesn't read as a version blanked.
func (l Line) Blank(text string) string {
	return l.matchWith(closedSlot).ReplaceAllLiteralString(text, l.fill("\x00"))
}

// fill is the text l matches that reads version.
func (l Line) fill(version string) string {
	return strings.Replace(string(l), Placeholder, version, 1)
}

func (l Line) match() *regexp.Regexp {
	if strings.HasSuffix(string(l), Placeholder) {
		return l.matchWith(openSlot)
	}
	return l.matchWith(closedSlot)
}

func (l Line) matchWith(slot string) *regexp.Regexp {
	head, tail, _ := strings.Cut(string(l), Placeholder)
	return regexp.MustCompile(regexp.QuoteMeta(head) + slot + regexp.QuoteMeta(tail))
}
