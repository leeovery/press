package fakemac

import (
	"slices"

	"github.com/leeovery/press/internal/runner"
)

// tar simulates tar: --create packs the names after --directory <folder>
// into --file <archive>; -xzf <archive> -C <folder> unpacks.
func (m *Mac) tar(c runner.Command) runner.Result {
	args := c.Args
	switch {
	case slices.Contains(args, "--create"):
		i := slices.Index(args, "--directory")
		archive := flag(args, "--file")
		if i < 0 || i+2 > len(args) || archive == "" {
			return m.unexpected(c)
		}
		return done(m.pack(archive, args[i+1], args[i+2:]))
	case len(args) == 4 && args[0] == "-xzf" && args[2] == "-C":
		return done(m.unpack(args[1], args[3]))
	}
	return m.unexpected(c)
}
