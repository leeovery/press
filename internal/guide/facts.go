package guide

import (
	"strings"
	"unicode/utf8"
)

// title is the first line press agent prints.
const title = "press agent: how an agent sets up and changes a release through press"

// labelWidth is how wide a fact's label runs before its text, as press check
// lays out what it found.
const labelWidth = 18

// Fact is one fact press agent opens with: its label, indented as deep as it
// sits under another, and its text, "" for a label alone.
type Fact struct {
	Label, Text string
}

// Section is a heading and the facts under it.
type Section struct {
	Heading string
	Facts   []Fact
}

// Header is the facts as press agent opens with them: its title, then each
// section's heading and facts, a blank line after each.
func Header(sections ...Section) string {
	lines := []string{title, ""}
	for _, s := range sections {
		lines = append(lines, s.Heading)
		for _, f := range s.Facts {
			lines = append(lines, f.lines()...)
		}
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n") + "\n"
}

// lines are f as press agent prints it: its label in a column of its own,
// its text after it, wrapped within Width under its first line.
func (f Fact) lines() []string {
	lead := "  " + f.Label
	if f.Text == "" {
		return []string{lead}
	}
	lead += strings.Repeat(" ", max(2+labelWidth-utf8.RuneCountInString(lead), 2))
	room := utf8.RuneCountInString(lead)
	wrapped := Wrap(f.Text, max(Width-room, 20))
	for i := range wrapped {
		if i == 0 {
			wrapped[i] = lead + wrapped[i]
			continue
		}
		wrapped[i] = strings.Repeat(" ", room) + wrapped[i]
	}
	return wrapped
}
