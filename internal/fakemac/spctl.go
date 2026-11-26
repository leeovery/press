package fakemac

import "github.com/leeovery/press/internal/runner"

// spctl simulates spctl, Gatekeeper's verdict: slice B's to build.
func (m *Mac) spctl(c runner.Command) runner.Result { return m.notYet(c, "B") }
