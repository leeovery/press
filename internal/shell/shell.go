// Package shell writes words as a POSIX shell reads them back: the one owner
// of press's shell quoting, for the commands it logs and the templates it
// fills.
package shell

import (
	"regexp"
	"strings"
)

// bare is a word a shell reads as itself, needing no quotes.
var bare = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// Quote is s as a shell reads it back whole: as it is where it needs no
// quoting, else in single quotes, each single quote in it written '"'"'.
func Quote(s string) string {
	if bare.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// Join is words as one command line a shell reads back word for word.
func Join(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = Quote(w)
	}
	return strings.Join(quoted, " ")
}
