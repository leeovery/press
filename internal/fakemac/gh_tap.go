package fakemac

import "github.com/leeovery/press/internal/runner"

// Tap is the Homebrew tap: its dispatches, its workflow's runs and its files.
type Tap struct{}

func newTap() *Tap { return &Tap{} }

// ghTap simulates gh api's dispatches and contents, and gh run: slice D's to build.
func (m *Mac) ghTap(c runner.Command) runner.Result { return m.notYet(c, "D") }
