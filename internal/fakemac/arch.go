package fakemac

import "github.com/leeovery/press/internal/runner"

// arch simulates arch, running a binary as a chip: slice A's to build.
func (m *Mac) arch(c runner.Command) runner.Result { return m.notYet(c, "A") }

// sysctl simulates sysctl, asking whether Rosetta runs: slice A's to build.
func (m *Mac) sysctl(c runner.Command) runner.Result { return m.notYet(c, "A") }

// lipo simulates lipo, naming a binary's chips: slice A's to build.
func (m *Mac) lipo(c runner.Command) runner.Result { return m.notYet(c, "A") }
