package fakemac

import "github.com/leeovery/press/internal/runner"

// stapler simulates xcrun stapler: slice B's to build.
func (m *Mac) stapler(c runner.Command) runner.Result { return m.notYet(c, "B") }
