// Package format words values for the people reading press's lines: every
// span of time and every instant press says goes through it, so two messages
// never word one value two ways; and wraps text within a width.
package format

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Seconds words d in whole seconds, as press always has a limit: "30
// seconds", "1 seconds" too, as the Python press said it.
func Seconds(d time.Duration) string {
	return strconv.FormatInt(int64(d/time.Second), 10) + " seconds"
}

// Minutes words d in whole minutes, as a wait press counts in them: "15
// minutes", "1 minute".
func Minutes(d time.Duration) string {
	n := int64(d / time.Minute)
	if n == 1 {
		return "1 minute"
	}
	return strconv.FormatInt(n, 10) + " minutes"
}

// Time words an instant as a log's header says it, in t's own zone, as
// "Thu Nov 26 14:03:12 2026".
func Time(t time.Time) string {
	return t.Format(time.ANSIC)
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
