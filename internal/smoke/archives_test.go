//go:build !smoke

package smoke_test

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/smoke"
)

// tarOf is a gzipped tar in a new folder holding an empty file at each name.
func tarOf(t *testing.T, names ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	w := tar.NewWriter(gz)
	for _, name := range names {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []interface{ Close() error }{w, gz, f} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// zipOf is a zip in a new folder holding an empty file at each name.
func zipOf(t *testing.T, names ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, name := range names {
		if _, err := w.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []interface{ Close() error }{w, f} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestEntries_ReadsATarsNamesAsWritten(t *testing.T) {
	t.Parallel()
	want := []string{"smoke", "Smoke.app/Contents/Info.plist", "Smoke.app/Contents/._Info.plist"}

	got, err := smoke.Entries(tarOf(t, want...))

	if err != nil {
		t.Fatalf("Entries() error = %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Entries() = %q, want %q", got, want)
	}
}

func TestEntries_ReadsAZipsNamesAsWritten(t *testing.T) {
	t.Parallel()
	want := []string{"Smoke.app/Contents/Info.plist", "__MACOSX/Smoke.app/._Contents"}

	got, err := smoke.Entries(zipOf(t, want...))

	if err != nil {
		t.Fatalf("Entries() error = %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Entries() = %q, want %q", got, want)
	}
}

func TestRoots_AreEachTopNameOnceSorted(t *testing.T) {
	t.Parallel()
	entries := []string{"smoke", "Smoke.app/", "Smoke.app/Contents/Info.plist", "./Smoke.app/Contents/MacOS/Smoke"}

	if got, want := smoke.Roots(entries), []string{"Smoke.app", "smoke"}; !slices.Equal(got, want) {
		t.Errorf("Roots(%q) = %q, want %q", entries, got, want)
	}
}

func TestAppleDouble_FindsEachMetadataEntry(t *testing.T) {
	t.Parallel()
	entries := []string{
		"smoke",
		"._smoke",
		"Smoke.app/Contents/Info.plist",
		"Smoke.app/Contents/._Info.plist",
		"__MACOSX/",
		"__MACOSX/Smoke.app/Contents/x",
		"Smoke.app/Contents/Resources/not._this",
	}

	got := smoke.AppleDouble(entries)

	want := []string{"._smoke", "Smoke.app/Contents/._Info.plist", "__MACOSX/", "__MACOSX/Smoke.app/Contents/x"}
	if !slices.Equal(got, want) {
		t.Errorf("AppleDouble(%q) = %q, want %q", entries, got, want)
	}
}
