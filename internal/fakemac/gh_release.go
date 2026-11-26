package fakemac

import "github.com/leeovery/press/internal/runner"

// Releases are the project's GitHub releases and their assets.
type Releases struct{}

func newReleases() *Releases { return &Releases{} }

// ghRelease simulates gh release and gh api's releases: slice C's to build.
func (m *Mac) ghRelease(c runner.Command) runner.Result { return m.notYet(c, "C") }
