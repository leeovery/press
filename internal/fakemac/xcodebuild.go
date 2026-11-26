package fakemac

import "github.com/leeovery/press/internal/runner"

// Xcode is what xcodebuild finds and makes: the project's settings and schemes,
// the archive and the export.
type Xcode struct{}

func newXcode() *Xcode { return &Xcode{} }

// xcodebuild simulates xcodebuild: slice E's to build.
func (m *Mac) xcodebuild(c runner.Command) runner.Result { return m.notYet(c, "E") }
