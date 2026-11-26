package fakemac

import "github.com/leeovery/press/internal/runner"

// xattr simulates xattr -w <name> <value> <path>, which press runs to
// quarantine a copy as a browser leaves a download. The Mac keeps nothing
// of it, as spctl -a judges an app alike with it or without, but refuses a
// path that isn't there, as xattr does.
func (m *Mac) xattr(c runner.Command) runner.Result {
	if len(c.Args) != 4 || c.Args[0] != "-w" {
		return m.unexpected(c)
	}
	if path := c.Args[3]; !exists(path) {
		return failed(1, "xattr: No such file: "+path)
	}
	return ok("")
}
