package fakemac

import "github.com/leeovery/press/internal/runner"

// Builds is what the Mac's builds make: the binaries go build writes and the apps
// a test's builders make.
type Builds struct{}

func newBuilds() *Builds { return &Builds{} }

// shell simulates sh -c, running a build command: slice A's to build.
func (m *Mac) shell(c runner.Command) runner.Result { return m.notYet(c, "A") }
