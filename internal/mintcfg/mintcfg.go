// Package mintcfg reads what press needs of mint's .mint.toml: the file mint
// writes the version into, and how its version line reads, so the bookkeeping
// mint commits between a build and its tag can be told from a real change.
package mintcfg

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// placeholder is where a version_pattern holds the version.
const placeholder = "{version}"

// VersionFile is the file .mint.toml's [release] has mint write the version
// into, and the pattern its version line follows, each "" where it names
// none. A text of "" is a project without .mint.toml. mint checks the rest of
// the file: a value of either that isn't a string is read as none, and
// refused no more than the Python press refused it.
func VersionFile(text string) (file, pattern string, err error) {
	var m map[string]any
	if _, err := toml.Decode(text, &m); err != nil {
		return "", "", fmt.Errorf("read .mint.toml: %w", err)
	}
	release, _ := m["release"].(map[string]any)
	file, _ = release["version_file"].(string)
	pattern, _ = release["version_pattern"].(string)
	return file, pattern, nil
}

// Unversioned is text with each version line pattern matches blanked, as
// mint's version_pattern writes it with "{version}" empty: two versions of a
// file that differ only by their version read the same. The version runs to
// the end of its line where nothing follows it in the pattern.
func Unversioned(text, pattern string) string {
	head, tail, _ := strings.Cut(pattern, placeholder)
	rest := `[^\n]*`
	if tail != "" {
		rest = `[^\n]*?` + regexp.QuoteMeta(tail)
	}
	line := regexp.MustCompile(regexp.QuoteMeta(head) + rest)
	return line.ReplaceAllLiteralString(text, strings.ReplaceAll(pattern, placeholder, ""))
}
