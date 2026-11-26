package fakemac

import "github.com/leeovery/press/internal/runner"

// xattr simulates xattr, quarantining a copy: slice B's to build.
func (m *Mac) xattr(c runner.Command) runner.Result { return m.notYet(c, "B") }
