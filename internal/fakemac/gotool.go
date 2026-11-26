package fakemac

import "github.com/leeovery/press/internal/runner"

// gotool simulates go version -m and go env GOFLAGS: slice A's to build.
func (m *Mac) gotool(c runner.Command) runner.Result { return m.notYet(c, "A") }
