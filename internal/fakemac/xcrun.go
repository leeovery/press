package fakemac

import "github.com/leeovery/press/internal/runner"

// xcrun simulates the tools press runs through xcrun, each by its own
// method.
func (m *Mac) xcrun(c runner.Command) runner.Result {
	if len(c.Args) == 0 {
		return m.unexpected(c)
	}
	switch c.Args[0] {
	case "notarytool":
		return m.notarytool(c)
	case "stapler":
		return m.stapler(c)
	}
	return m.unexpected(c)
}
