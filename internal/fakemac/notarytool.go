package fakemac

import "github.com/leeovery/press/internal/runner"

// Notary is what Apple's notary service and Gatekeeper answer.
type Notary struct{}

func newNotary() *Notary { return &Notary{} }

// notarytool simulates xcrun notarytool: slice B's to build.
func (m *Mac) notarytool(c runner.Command) runner.Result { return m.notYet(c, "B") }
