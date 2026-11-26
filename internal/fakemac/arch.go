package fakemac

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// arch simulates arch running a binary as a chip, -arm64 or -x86_64: what a
// binary the Mac built prints, where it's built for that chip and the Mac
// runs that chip's binaries. Apple's own programs are built for both.
func (m *Mac) arch(c runner.Command) runner.Result {
	if len(c.Args) < 2 {
		return m.unexpected(c)
	}
	chip, path := strings.TrimPrefix(c.Args[0], "-"), c.Args[1]
	if chip != "arm64" && chip != "x86_64" {
		return m.unexpected(c)
	}
	built := Built{Archs: []string{"arm64", "x86_64"}}
	if dir := filepath.Dir(path); dir != "/usr/bin" && dir != "/bin" {
		var err error
		if built, err = ReadBuilt(path); err != nil {
			return failed(1, err.Error())
		}
	}
	if !slices.Contains(built.Archs, chip) || !m.Builds.runs(chip) {
		return failed(1, "arch: posix_spawnp: "+path+": Bad CPU type in executable")
	}
	return ok(built.Version + "\n")
}

// runs reports whether the Mac runs a binary built for chip: an Intel Mac
// no Apple-silicon one, an Apple-silicon Mac an Intel one through Rosetta.
func (b *Builds) runs(chip string) bool {
	if b.Intel {
		return chip == "x86_64"
	}
	return chip == "arm64" || !b.NoRosetta
}

// sysctl simulates sysctl -in hw.optional.arm64, which says 1 on an
// Apple-silicon Mac, and nothing on an Intel one.
func (m *Mac) sysctl(c runner.Command) runner.Result {
	if !slices.Equal(c.Args, []string{"-in", "hw.optional.arm64"}) {
		return m.unexpected(c)
	}
	if m.Builds.Intel {
		return ok("")
	}
	return ok("1\n")
}

// lipo simulates lipo -archs, naming the chips a binary the Mac built is
// for.
func (m *Mac) lipo(c runner.Command) runner.Result {
	if len(c.Args) != 2 || c.Args[0] != "-archs" {
		return m.unexpected(c)
	}
	path := c.Args[1]
	built, err := ReadBuilt(path)
	if err != nil {
		return failed(1, err.Error())
	}
	if len(built.Archs) == 0 {
		return failed(1, "fatal error: /usr/bin/lipo: can't figure out the architecture type of: "+path)
	}
	return ok(strings.Join(built.Archs, " ") + "\n")
}
