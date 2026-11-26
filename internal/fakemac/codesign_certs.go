package fakemac

import "github.com/leeovery/press/internal/runner"

// codesignCerts simulates codesign -d --extract-certificates, writing the signer's certificate: slice E's to build.
func (m *Mac) codesignCerts(c runner.Command) runner.Result { return m.notYet(c, "E") }
