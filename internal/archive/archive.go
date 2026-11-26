// Package archive is a release's archives as they ship: tar with
// reproducible flags and zip with clean ones, unpacking either, and the
// SHA-256 sums written beside them as shasum -a 256 writes them.
package archive

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// IsTar reports whether the archive named name is a gzipped tar, not a zip.
func IsTar(name string) bool { return strings.HasSuffix(name, ".tar.gz") }

// Tar makes the gzipped tar into of names in the folder stage, owned by
// root, holding none of the Mac's metadata, extended attributes, ACLs or
// flags, and no time in its gzip header, so the same stage makes the same
// archive.
func Tar(ctx context.Context, r runner.Runner, into, stage string, names []string) error {
	args := []string{
		"--create", "--gzip", "--options", "gzip:!timestamp", "--file", into, "--format", "ustar",
		"--no-mac-metadata", "--no-xattrs", "--no-acls", "--no-fflags",
		"--uid", "0", "--gid", "0", "--uname", "root", "--gname", "wheel",
		"--directory", stage,
	}
	c := runner.Command{Name: "tar", Args: append(args, names...), Env: []string{"COPYFILE_DISABLE=1"}}
	_, err := runner.Must(ctx, r, c, "tar couldn't make "+filepath.Base(into))
	return err
}

// Zip makes the zip into of names in the folder stage, without resource
// forks, extended attributes, quarantine or ACLs: one name zipped as itself,
// several as what stage holds.
func Zip(ctx context.Context, r runner.Runner, into, stage string, names []string) error {
	args := []string{"-c", "-k", "--norsrc", "--noextattr", "--noqtn", "--noacl"}
	if len(names) == 1 {
		args = append(args, "--keepParent", filepath.Join(stage, names[0]))
	} else {
		args = append(args, stage)
	}
	c := runner.Command{Name: "ditto", Args: append(args, into)}
	_, err := runner.Must(ctx, r, c, "ditto couldn't make "+filepath.Base(into))
	return err
}

// Unpack opens the archive at path, a gzipped tar or a zip by its name, into
// the folder into.
func Unpack(ctx context.Context, r runner.Runner, path, into string) error {
	name := filepath.Base(path)
	c := runner.Command{Name: "ditto", Args: []string{"-x", "-k", path, into}}
	why := "ditto couldn't unpack " + name
	if IsTar(name) {
		c = runner.Command{Name: "tar", Args: []string{"-xzf", path, "-C", into}}
		why = "tar couldn't unpack " + name
	}
	_, err := runner.Must(ctx, r, c, why)
	return err
}
