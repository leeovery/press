package fakemac_test

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
)

func TestGhRelease_AnUploadIsListedAtItsSize(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("v1.2.3")
	file := filepath.Join(t.TempDir(), "kit.tar.gz")
	if err := os.WriteFile(file, []byte("twelve bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	up := run(t, m, "gh", "release", "upload", "v1.2.3", file, "--clobber")
	listed := run(t, m, "gh", "api", "repos/{owner}/{repo}/releases/tags/v1.2.3")

	want := `{"tag_name":"v1.2.3","assets":[{"name":"kit.tar.gz","size":12}]}` + "\n"
	if !up.OK() || listed.Stdout != want {
		t.Errorf("an upload = %+v, then the release = %q, want %q", up, listed.Stdout, want)
	}
}

func TestGhRelease_AnUploadWithoutClobberRefusesANameHeld(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("v1.2.3")
	m.Releases.Made["v1.2.3"]["kit.tar.gz"] = 3
	file := filepath.Join(t.TempDir(), "kit.tar.gz")
	if err := os.WriteFile(file, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := run(t, m, "gh", "release", "upload", "v1.2.3", file)

	if res.Code != 1 || res.Stderr != "asset under the same name already exists: [kit.tar.gz]" {
		t.Errorf("an upload over a name held = %+v, want gh's refusal", res)
	}
}

func TestGhRelease_TheNewestReleaseMadeIsTheLatest(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("v1.2.3")
	m.Releases.Make("v1.3.0-rc.1")

	res := run(t, m, "gh", "release", "view", "--json", "tagName", "--jq", ".tagName")

	if res.Stdout != "v1.3.0-rc.1\n" {
		t.Errorf("the latest release, once mint published v1.3.0-rc.1 after v1.2.3 = %q, want v1.3.0-rc.1, which mint flags no pre-release", res.Stdout)
	}
}

func TestGhRelease_AnUploadOpensEveryFileBeforeTheNamesHeldAndUploadsNoneOnAFailure(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("v1.2.3")
	m.Releases.Made["v1.2.3"]["kit.tar.gz"] = 3
	dir := t.TempDir()
	held, fresh, gone := filepath.Join(dir, "kit.tar.gz"), filepath.Join(dir, "sums.txt"), filepath.Join(dir, "gone.tar.gz")
	for _, f := range []string{held, fresh} {
		if err := os.WriteFile(f, []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	res := run(t, m, "gh", "release", "upload", "v1.2.3", held, fresh, gone)

	if res.Code != 1 || res.Stderr != "open "+gone+": no such file or directory" {
		t.Errorf("an upload with a file missing and a name held = %+v, want the missing file said first", res)
	}
	if want := map[string]int64{"kit.tar.gz": 3}; !maps.Equal(m.Releases.Made["v1.2.3"], want) {
		t.Errorf("a refused upload left the release holding %v, want %v", m.Releases.Made["v1.2.3"], want)
	}
}

func TestGhRelease_AnswersWhatsMade(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("v1.2.3")
	tests := []struct {
		name     string
		argv     []string
		wantCode int
		wantOut  string
	}{
		{name: "a release made", argv: []string{"gh", "release", "view", "v1.2.3"}, wantOut: "title:\tv1.2.3\ntag:\tv1.2.3\n"},
		{name: "a release not made", argv: []string{"gh", "release", "view", "v9.9.9"}, wantCode: 1},
		{name: "the latest", argv: []string{"gh", "release", "view", "--json", "tagName", "--jq", ".tagName"}, wantOut: "v1.2.3\n"},
		{name: "no release to read", argv: []string{"gh", "api", "repos/{owner}/{repo}/releases/tags/v9.9.9"}, wantCode: 1},
		{name: "an upload to no release", argv: []string{"gh", "release", "upload", "v9.9.9", "kit.tar.gz"}, wantCode: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			res := run(t, m, tt.argv...)

			if res.Code != tt.wantCode || res.Stdout != tt.wantOut {
				t.Errorf("%q = %+v, want exit %d, %q", tt.argv, res, tt.wantCode, tt.wantOut)
			}
		})
	}
}
