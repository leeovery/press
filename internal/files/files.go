// Package files says what a path on disk is, for the code that looks before
// it reads.
package files

import "os"

// IsRegular reports whether path is a regular file, or a link to one.
func IsRegular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
