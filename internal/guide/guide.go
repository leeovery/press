// Package guide is what press agent prints: the guide for an agent about to
// set press up on a Mac, or set up or change a project's release through
// it; its topics, each in depth; and the layout of the facts it opens with.
// The text is built into press, from the files in text, so it's always
// right for the press installed: a change to how press works changes them
// in the same commit.
package guide

import (
	"embed"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/leeovery/press/internal/failure"
)

//go:embed text/*.md
var files embed.FS

// Width is how wide press agent's lines go, at most: the guide's files are
// written within it, and what press agent adds to them is wrapped to it.
const Width = 80

// Topic is a subject the guide goes into in depth: its name, as press agent
// takes it, and what it's about.
type Topic struct {
	Name, About string
}

// Topics are the guide's topics, in order, each in its file,
// text/<name>.md.
var Topics = []Topic{
	{"setup", "a Mac: the App Store Connect key, account.toml, the signing keychain"},
	{"project", ".press.toml for each kind of project, its template, schema 1 to 2"},
	{"process", "processes.toml and [workflows]: each block's needs, the order rules"},
	{"release", "the release tool's hooks, prepare and publish, pre-releases"},
	{"failures", "press: and fix:, exit codes, logs, Apple's waits, rerunning"},
}

// Text is the topic's text.
func (t Topic) Text() string { return read(t.Name) }

// TopicNames are the topics' names, in order.
func TopicNames() []string {
	names := make([]string, len(Topics))
	for i, t := range Topics {
		names[i] = t.Name
	}
	return names
}

// Find is the topic given names: by its whole name, else by the start of
// it, refused as a usage error where no topic's name starts so, or more
// than one's does.
func Find(given string) (Topic, error) {
	var could []Topic
	for _, t := range Topics {
		if t.Name == given {
			return t, nil
		}
		if strings.HasPrefix(t.Name, given) {
			could = append(could, t)
		}
	}
	fix := "name one of " + inWords(TopicNames(), "or") + ", or the start of one"
	switch len(could) {
	case 1:
		return could[0], nil
	case 0:
		return Topic{}, failure.Usage(fmt.Sprintf("press agent has no topic %q", given), fix)
	}
	names := make([]string, len(could))
	for i, t := range could {
		names[i] = t.Name
	}
	return Topic{}, failure.Usage(fmt.Sprintf("%q could be %s", given, inWords(names, "or")), fix)
}

// Guide is the guide as press agent prints it after the facts: the main
// text, then the topics, a line each, and how to ask for one.
func Guide() string {
	lines := []string{"## Topics", ""}
	lines = append(lines, Wrap("Each goes deeper than this guide, with whole examples press accepts as written. press agent <topic> prints one, found by the start of its name, as press agent fail does.", Width)...)
	lines = append(lines, "")
	for _, t := range Topics {
		lines = append(lines, bullet(t.Name+": "+t.About)...)
	}
	return read("main") + "\n" + strings.Join(lines, "\n") + "\n"
}

// inWords lists names as words do: a, b and c, or a, b or c, as last says.
func inWords(names []string, last string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + last + " " + names[len(names)-1]
}

// bullet is text as an item of a list: wrapped within Width after a dash,
// its lines after the first indented under its text.
func bullet(text string) []string {
	wrapped := Wrap(text, Width-2)
	for i := range wrapped {
		lead := "  "
		if i == 0 {
			lead = "- "
		}
		wrapped[i] = lead + wrapped[i]
	}
	return wrapped
}

// Wrap is text's words in lines of width columns at most, but for a word
// wider than that, a path or an address, which is never cut.
func Wrap(text string, width int) []string {
	var lines []string
	line := ""
	for word := range strings.FieldsSeq(text) {
		switch {
		case line == "":
			line = word
		case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	return append(lines, line)
}

// read is the file text/<name>.md, which the package's tests prove is there
// for every name read.
func read(name string) string {
	data, err := files.ReadFile("text/" + name + ".md")
	if err != nil {
		panic(fmt.Sprintf("guide: %s isn't built in: %v", name, err))
	}
	return string(data)
}
