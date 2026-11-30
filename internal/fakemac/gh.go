package fakemac

import (
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// gh simulates gh: the project's releases, by ghRelease.
func (m *Mac) gh(c runner.Command) runner.Result {
	args := c.Args
	if len(args) < 2 {
		return m.unexpected(c)
	}
	switch {
	case args[0] == "release":
		return m.ghRelease(c)
	case args[0] == "api" && strings.Contains(args[1], "/releases"):
		return m.ghRelease(c)
	}
	return m.unexpected(c)
}
