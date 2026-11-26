package fakemac

import (
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// gh simulates gh, by its subcommand: the project's releases by
// ghRelease, the tap's dispatches, runs, contents and repository by ghTap.
func (m *Mac) gh(c runner.Command) runner.Result {
	args := c.Args
	if len(args) < 2 {
		return m.unexpected(c)
	}
	switch {
	case args[0] == "release":
		return m.ghRelease(c)
	case args[0] == "run":
		return m.ghTap(c)
	case args[0] == "api" && strings.Contains(args[1], "/releases"):
		return m.ghRelease(c)
	case args[0] == "api" && (strings.HasSuffix(args[1], "/dispatches") || strings.Contains(args[1], "/contents/")):
		return m.ghTap(c)
	case args[0] == "api" && strings.HasPrefix(args[1], "repos/") && strings.Count(args[1], "/") == 2:
		return m.ghTap(c)
	}
	return m.unexpected(c)
}
