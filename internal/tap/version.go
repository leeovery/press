package tap

import (
	"regexp"
	"strings"
)

// versionRule is a tap file's version line, two spaces in, its version
// caught.
var versionRule = regexp.MustCompile(`^  version "([^"]*)"$`)

// versionLine is the line of a tap file that says its version, as press
// reads it.
func versionLine(version string) string { return `  version "` + version + `"` }

// VersionOf is the version text, a file in the tap, says on its first
// version line, and whether it has one.
func VersionOf(text string) (string, bool) {
	for line := range strings.Lines(text) {
		if m := versionRule.FindStringSubmatch(strings.TrimRight(line, "\r\n")); m != nil {
			return m[1], true
		}
	}
	return "", false
}
