// Package smoke is the real-tools smoke test's harness: the fixture it
// releases, the config folder press runs with, the environment press is
// handed, and its reading of what the real tools and press leave behind.
// The tests, built under the smoke tag alone, drive the checkout's press
// with it against the real keychain and Apple; nothing in press imports it.
package smoke

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// CopyFixture copies the fixture folder src into dst, which it makes, each
// file keeping its mode, so scripts/app stays executable.
func CopyFixture(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		case info.Mode().IsRegular():
			return copyFile(path, to, info.Mode().Perm())
		}
		return fmt.Errorf("copy the fixture: %s is neither a file nor a folder", path)
	})
}

func copyFile(from, to string, perm fs.FileMode) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, perm)
}

// Projects are the checkouts the schema 1 sweep builds: those given,
// separated by spaces, each read from ~/ as home where it says so; else
// each Developer ID project's checkout in ~/Code.
func Projects(given, home string) []string {
	names := strings.Fields(given)
	if len(names) == 0 {
		for _, name := range []string{"kit", "mint", "sitrep", "spaceman", "stitch", "switchboard"} {
			names = append(names, filepath.Join(home, "Code", name))
		}
		return names
	}
	for i, name := range names {
		if rest, ok := strings.CutPrefix(name, "~/"); ok {
			names[i] = filepath.Join(home, rest)
		}
	}
	return names
}
