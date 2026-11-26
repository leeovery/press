package fakemac

import "github.com/leeovery/press/internal/runner"

// codesignSign simulates codesign --sign, writing a Signature into what it signs: slice B's to build.
func (m *Mac) codesignSign(c runner.Command) runner.Result { return m.notYet(c, "B") }
