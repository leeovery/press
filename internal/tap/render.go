// Package tap is the Homebrew tap's file, as press makes it: a schema 2
// template rendered, or a schema 1 file patched, and the payload the tap's
// workflow reads.
package tap

import (
	"github.com/leeovery/press/internal/failure"
)

// Values are what a tap file is filled with: the version, and each
// archive's sum by its name.
type Values struct {
	Version string
	Sums    map[string]string
}

// Render fills template with values.
func Render(template string, values Values) (string, error) {
	return "", failure.Failf("%s isn't built yet", "tap.Render")
}
