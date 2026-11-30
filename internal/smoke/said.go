package smoke

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/leeovery/press/internal/version"
)

// indent is how press indents a file it shows whole.
const indent = "    "

// Shown is the text press showed after the line heading, each of its lines
// indented: as a dry run of press upload shows the diff it would push to
// the tap.
func Shown(said, heading string) (string, error) {
	lines := strings.Split(said, "\n")
	at := -1
	for i, line := range lines {
		if line == heading {
			at = i
			break
		}
	}
	if at < 0 {
		return "", fmt.Errorf("press didn't say %q", heading)
	}
	var file strings.Builder
	for _, line := range lines[at+1:] {
		rest, indented := strings.CutPrefix(line, indent)
		if !indented {
			break
		}
		file.WriteString(rest + "\n")
	}
	if file.Len() == 0 {
		return "", fmt.Errorf("press showed no file after %q", heading)
	}
	return file.String(), nil
}

// Added is the file diff, as git diff shows it, adds whole: each line of its
// one hunk, without its +. A diff that keeps or removes a line changes a
// file, rather than adding one.
func Added(diff string) (string, error) {
	var file strings.Builder
	hunks := 0
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "@@ "):
			hunks++
		case hunks == 0:
		case strings.HasPrefix(line, "+"):
			file.WriteString(line[1:])
		default:
			return "", fmt.Errorf("the diff changes a file, rather than adding one: %q", strings.TrimRight(line, "\n"))
		}
	}
	if hunks != 1 {
		return "", fmt.Errorf("the diff has %d hunks, and a file added whole has one", hunks)
	}
	return file.String(), nil
}

// Said are press's own lines in what it said, its failure's press: and fix:
// lines, each with the folder dir written as <folder>: not what its
// commands said, nor the paths it named, which can hold any word.
func Said(said, dir string) []string {
	var own []string
	for line := range strings.Lines(said) {
		line = strings.TrimRight(line, "\n")
		if strings.HasPrefix(line, "press: ") || strings.HasPrefix(line, "fix: ") {
			own = append(own, strings.ReplaceAll(line, dir, "<folder>"))
		}
	}
	return own
}

// Fill is the template with each {{name}} of fills written as its value,
// as the smoke test fills the formula itself to judge press's.
func Fill(template string, fills map[string]string) string {
	pairs := make([]string, 0, 2*len(fills))
	for name, value := range fills {
		pairs = append(pairs, "{{"+name+"}}", value)
	}
	return strings.NewReplacer(pairs...).Replace(template)
}

// LatestRelease is the first of tags, one a line, newest first, that isn't
// a pre-release: the tag the schema 1 sweep builds.
func LatestRelease(tags string) (string, error) {
	for tag := range strings.Lines(tags) {
		tag = strings.TrimSpace(tag)
		if tag != "" && !version.Prerelease(strings.TrimPrefix(tag, "v")) {
			return tag, nil
		}
	}
	return "", errors.New("no release tag that isn't a pre-release")
}

// Identity is a codesigning identity as security find-identity lists it.
type Identity struct {
	SHA1, Name string
}

// identityLine is a line of security find-identity -v: an identity's SHA-1
// and name.
var identityLine = regexp.MustCompile(`^\s*\d+\)\s+([0-9A-F]{40})\s+"([^"]*)"\s*$`)

// Identities are the identities of kind, as Apple Development, that
// security find-identity -v listed, read by the smoke test alone, so
// press's reading is judged against it.
func Identities(listed, kind string) []Identity {
	var found []Identity
	for line := range strings.Lines(listed) {
		m := identityLine.FindStringSubmatch(strings.TrimRight(line, "\n"))
		if m != nil && strings.HasPrefix(m[2], kind+": ") {
			found = append(found, Identity{SHA1: m[1], Name: m[2]})
		}
	}
	return found
}
