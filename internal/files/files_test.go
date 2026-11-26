package files_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/press/internal/files"
)

func TestIsRegular_IsAFileOrALinkToOne(t *testing.T) {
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
		name string
		path string
		want bool
	}{
		{name: "a file", path: file, want: true},
		{name: "a link to a file", path: filepath.Join(dir, "to-file"), want: true},
		{name: "a folder", path: filepath.Join(dir, "folder")},
		{name: "a link to a folder", path: filepath.Join(dir, "to-folder")},
		{name: "a link to nothing", path: filepath.Join(dir, "to-nothing")},
		{name: "nothing", path: filepath.Join(dir, "missing")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := files.IsRegular(tt.path); got != tt.want {
				t.Errorf("IsRegular(%s) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}
