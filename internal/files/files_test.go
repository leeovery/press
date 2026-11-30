package files_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/files"
)

func TestIsRegularIsFolderAndExists_SayWhatsAtAPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, link := range [][2]string{{"file", "to-file"}, {"folder", "to-folder"}, {"gone", "to-nothing"}} {
		if err := os.Symlink(link[0], filepath.Join(dir, link[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name                 string
		path                 string
		want, folder, exists bool
	}{
		{name: "a file", path: file, want: true, exists: true},
		{name: "a link to a file", path: filepath.Join(dir, "to-file"), want: true, exists: true},
		{name: "a folder", path: filepath.Join(dir, "folder"), folder: true, exists: true},
		{name: "a link to a folder", path: filepath.Join(dir, "to-folder"), folder: true, exists: true},
		{name: "a link to nothing", path: filepath.Join(dir, "to-nothing"), exists: true},
		{name: "nothing", path: filepath.Join(dir, "missing")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := files.IsRegular(tt.path); got != tt.want {
				t.Errorf("IsRegular(%s) = %v, want %v", tt.path, got, tt.want)
			}
			if got := files.IsFolder(tt.path); got != tt.folder {
				t.Errorf("IsFolder(%s) = %v, want %v", tt.path, got, tt.folder)
			}
			if got := files.Exists(tt.path); got != tt.exists {
				t.Errorf("Exists(%s) = %v, want %v", tt.path, got, tt.exists)
			}
		})
	}
}

func TestParents_AreThePathsFoldersOutermostFirst(t *testing.T) {
	t.Parallel()
	if got, want := files.Parents("a/b/c.zip"), []string{"a", "a/b"}; !slices.Equal(got, want) {
		t.Errorf("Parents(a/b/c.zip) = %q, want %q", got, want)
	}
	if got := files.Parents("c.zip"); len(got) != 0 {
		t.Errorf("Parents(c.zip) = %q, want none", got)
	}
}

func TestLinkedParent_IsTheFirstFolderHeldAsALink(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// set lays out the tree under dir.
		set  func(t *testing.T, dir string)
		want string
	}{
		{name: "folders alone", set: func(t *testing.T, dir string) { mkdir(t, filepath.Join(dir, "a", "b")) }},
		{name: "a folder not there", set: func(*testing.T, string) {}},
		{name: "a link", set: func(t *testing.T, dir string) {
			mkdir(t, filepath.Join(dir, "a"))
			if err := os.Symlink(t.TempDir(), filepath.Join(dir, "a", "b")); err != nil {
				t.Fatal(err)
			}
		}, want: "a/b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			tt.set(t, dir)
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = root.Close() })

			got, err := files.LinkedParent(root, "a/b/c.zip")

			if err != nil || got != tt.want {
				t.Errorf("LinkedParent(a/b/c.zip) with %s = %q, %v, want %q", tt.name, got, err, tt.want)
			}
		})
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}
