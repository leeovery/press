package smoke

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
)

// Entries are the names an archive holds, a gzipped tar or a zip by its
// name, read as they're written: no tool folds a ._ file into the file
// beside it, as tar and ditto do unpacking on a Mac.
func Entries(archive string) ([]string, error) {
	if strings.HasSuffix(archive, ".zip") {
		return zipEntries(archive)
	}
	return tarEntries(archive)
}

func tarEntries(archive string) (names []string, err error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", archive, err)
	}
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return names, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", archive, err)
		}
		names = append(names, h.Name)
	}
}

func zipEntries(archive string) ([]string, error) {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", archive, err)
	}
	defer func() { _ = r.Close() }()
	names := make([]string, 0, len(r.File))
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	return names, nil
}

// Roots are the names at the top of entries, each once, sorted.
func Roots(entries []string) []string {
	var roots []string
	for _, name := range entries {
		root, _, _ := strings.Cut(strings.TrimPrefix(name, "./"), "/")
		if root != "" && root != "." && !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	slices.Sort(roots)
	return roots
}

// AppleDouble are the entries that hold a Mac's metadata beside a file, an
// AppleDouble ._ file or anything under __MACOSX, which no release ships.
func AppleDouble(entries []string) []string {
	var found []string
	for _, name := range entries {
		parts := strings.Split(strings.TrimSuffix(name, "/"), "/")
		if slices.Contains(parts, "__MACOSX") || strings.HasPrefix(path.Base(name), "._") {
			found = append(found, name)
		}
	}
	return found
}
