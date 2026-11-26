package archive_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/runner/runnertest"
)

func TestTar_ReproducibleFlagsNoGzipTimeAndNoCopyfile(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{
		"tar", "--create", "--gzip", "--options", "gzip:!timestamp", "--file", "/dist/kit.tar.gz", "--format", "ustar",
		"--no-mac-metadata", "--no-xattrs", "--no-acls", "--no-fflags",
		"--uid", "0", "--gid", "0", "--uname", "root", "--gname", "wheel",
		"--directory", "/stage", "kit", "Kit.app",
	}})

	if err := archive.Tar(t.Context(), fake, "/dist/kit.tar.gz", "/stage", []string{"kit", "Kit.app"}); err != nil {
		t.Fatalf("Tar() error = %v", err)
	}

	if got := fake.Ran()[0].Env; !slices.Equal(got, []string{"COPYFILE_DISABLE=1"}) {
		t.Errorf("Tar() ran tar with %q, want COPYFILE_DISABLE=1", got)
	}
}

func TestUnpack_ByTheArchivesName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path string
		want []string
	}{
		{name: "a tar", path: "/dist/kit.tar.gz", want: []string{"tar", "-xzf", "/dist/kit.tar.gz", "-C", "/unpacked"}},
		{name: "a zip", path: "/dist/Kit.zip", want: []string{"ditto", "-x", "-k", "/dist/Kit.zip", "/unpacked"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, runnertest.Answer{Argv: tt.want})

			if err := archive.Unpack(t.Context(), fake, tt.path, "/unpacked"); err != nil {
				t.Errorf("Unpack(%s) error = %v", tt.path, err)
			}
		})
	}
}

func TestSumsText_AsShasumWritesThemSortedByNameAsBytes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "kit_linux.tar.gz"), "linux\n")
	write(t, filepath.Join(dir, "Kit.zip"), "")

	got, err := archive.SumsText(dir, []string{"kit_linux.tar.gz", "Kit.zip"})

	want := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855  Kit.zip\n" +
		"d745fba1cb70ab9dc02a80eeba8a1864a0f32b2941e008c0af389be7b56ba830  kit_linux.tar.gz\n"
	if err != nil || got != want {
		t.Errorf("SumsText() = %q, %v, want %q", got, err, want)
	}
}

func TestReadSums_PassesOverLinesShasumDoesntWrite(t *testing.T) {
	t.Parallel()
	sum := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	path := filepath.Join(t.TempDir(), "sums.txt")
	write(t, path, sum+"  Kit.zip\n"+sum+" one-space.zip\nE3B0  upper.zip\n"+sum+"  \n\n"+sum+"  crlf.zip\r\n")

	got, err := archive.ReadSums(path)

	want := map[string]string{"Kit.zip": sum, "crlf.zip": sum}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("ReadSums() = %v, %v, want %v", got, err, want)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
