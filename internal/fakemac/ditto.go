package fakemac

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/leeovery/press/internal/runner"
)

// ditto simulates ditto: -c -k zips a folder, or with --keepParent the file
// or folder itself; -x -k unzips; two paths alone copy one to the other.
func (m *Mac) ditto(c runner.Command) runner.Result {
	args := c.Args
	n := len(args)
	switch {
	case n == 2 && args[0][0] != '-':
		return done(copyTree(args[0], args[1]))
	case n == 4 && slices.Equal(args[:2], []string{"-x", "-k"}):
		return done(m.unpack(args[2], args[3]))
	case n >= 4 && slices.Equal(args[:2], []string{"-c", "-k"}):
		if slices.Contains(args, "--keepParent") {
			return done(m.pack(args[n-1], filepath.Dir(args[n-2]), []string{filepath.Base(args[n-2])}))
		}
		return m.zip(args[n-2], args[n-1])
	}
	return m.unexpected(c)
}

// zip packs what the folder src holds into archive.
func (m *Mac) zip(src, archive string) runner.Result {
	entries, err := os.ReadDir(src)
	if err != nil {
		return failed(1, "ditto: "+src+": No such file or directory")
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return done(m.pack(archive, src, names))
}

// done is a run that did what err says: exited 0, or 1 saying why not.
func done(err error) runner.Result {
	if err != nil {
		return failed(1, err.Error())
	}
	return ok("")
}
