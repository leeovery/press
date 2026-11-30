// Package files says what a path on disk is, for the code that looks before
// it reads, or writes.
package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// IsRegular reports whether path is a regular file, or a link to one.
func IsRegular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// IsFolder reports whether path is a folder, or a link to one.
func IsFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Exists reports whether anything is at path, a link that leads nowhere
// among it.
func Exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// Parents are the folders path, relative, is in, outermost first.
func Parents(path string) []string {
	var out []string
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		out = append(out, dir)
	}
	slices.Reverse(out)
	return out
}

// LinkedParent is the first folder path, relative to root, is in that root
// holds as a link, which a write to path would go through: "" where there's
// none, or a folder isn't there, so nothing inside it is either.
func LinkedParent(root *os.Root, path string) (string, error) {
	for _, dir := range Parents(path) {
		info, err := root.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", nil
		case err != nil:
			return "", err
		case info.Mode()&fs.ModeSymlink != 0:
			return dir, nil
		}
	}
	return "", nil
}
