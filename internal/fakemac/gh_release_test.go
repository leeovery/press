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

	up := run(t, m, "gh", "release", "upload", "-R", "example/example", "v1.2.3", file)
	listed := run(t, m, "gh", "api", "repos/example/example/releases/tags/v1.2.3")

	want := `{"tag_name":"v1.2.3","assets":[{"name":"kit.tar.gz","size":12,"state":"uploaded"}]}` + "\n"
	if !up.OK() || listed.Stdout != want {
		t.Errorf("an upload = %+v, then the release = %q, want %q", up, listed.Stdout, want)
	}
}

func TestGhRelease_TheAPIReadsATagHoldingASlashEscapedAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("kit/v1.2.3")

	escaped := run(t, m, "gh", "api", "repos/example/example/releases/tags/kit%2Fv1.2.3")
	raw := run(t, m, "gh", "api", "repos/example/example/releases/tags/kit/v1.2.3")

	if want := `{"tag_name":"kit/v1.2.3","assets":[]}` + "\n"; escaped.Stdout != want || raw.Code != 1 {
		t.Errorf("the release read escaped = %+v, raw = %+v; want %q, then GitHub's 404", escaped, raw, want)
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

	res := run(t, m, "gh", "release", "upload", "-R", "example/example", "v1.2.3", file)

	if res.Code != 1 || res.Stderr != "asset under the same name already exists: [kit.tar.gz]" {
		t.Errorf("an upload over a name held = %+v, want gh's refusal", res)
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

	res := run(t, m, "gh", "release", "upload", "-R", "example/example", "v1.2.3", held, fresh, gone)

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
		{name: "a release made", argv: []string{"gh", "release", "view", "-R", "example/example", "v1.2.3"}, wantOut: "title:\tv1.2.3\ntag:\tv1.2.3\n"},
		{name: "a release not made", argv: []string{"gh", "release", "view", "-R", "example/example", "v9.9.9"}, wantCode: 1},
		{name: "no release to read", argv: []string{"gh", "api", "repos/example/example/releases/tags/v9.9.9"}, wantCode: 1},
		{name: "an upload to no release", argv: []string{"gh", "release", "upload", "-R", "example/example", "v9.9.9", "kit.tar.gz"}, wantCode: 1},
		{name: "a release in another repository", argv: []string{"gh", "release", "view", "-R", "example/another", "v1.2.3"}, wantCode: 1},
		{name: "a release of another repository read", argv: []string{"gh", "api", "repos/example/another/releases/tags/v1.2.3"}, wantCode: 1},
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

func TestGhRelease_ADownloadWritesWhatGitHubServes(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("v1.2.3")
	m.Releases.Put("v1.2.3", "kit_checksums.txt", []byte("sums\n"))
	file := filepath.Join(t.TempDir(), "kit.tar.gz")
	if err := os.WriteFile(file, []byte("uploaded"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, m, "gh", "release", "upload", "-R", "example/example", "v1.2.3", file)
	dir := t.TempDir()

	for name, want := range map[string]string{"kit_checksums.txt": "sums\n", "kit.tar.gz": "uploaded"} {
		out := filepath.Join(dir, name)
		res := run(t, m, "gh", "release", "download", "-R", "example/example", "v1.2.3", "--pattern", name, "--output", out)
		if got, err := os.ReadFile(out); !res.OK() || err != nil || string(got) != want {
			t.Errorf("gh release download of %s = %+v, writing %q, %v, want %q", name, res, got, err, want)
		}
	}
	if res := run(t, m, "gh", "release", "download", "-R", "example/example", "v1.2.3", "--pattern", "kit.zip", "--output", filepath.Join(dir, "kit.zip")); res.Code != 1 || res.Stderr != "no assets match the file pattern" {
		t.Errorf("gh release download of an asset not there = %+v, want gh's refusal", res)
	}
}

func TestGhRelease_AnUploadCutShortIsListedOpen(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Releases.Make("v1.2.3")
	m.Releases.PutUnfinished("v1.2.3", "kit.tar.gz", []byte("half"))

	res := run(t, m, "gh", "api", "repos/example/example/releases/tags/v1.2.3")

	if want := `{"tag_name":"v1.2.3","assets":[{"name":"kit.tar.gz","size":4,"state":"open"}]}` + "\n"; res.Stdout != want {
		t.Errorf("gh api of a release with an upload cut short = %q, want %q", res.Stdout, want)
	}
}

func TestGhRelease_ADownloadMatchesItsPatternAsGhDoes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, pattern string
		wantCode      int
		wantErr       string
		want          string
	}{
		{name: "a name, taken as a glob", pattern: "kit[1].tar.gz", want: "the other"},
		{name: "a name escaped", pattern: `kit\[1].tar.gz`, want: "one"},
		{name: "a glob matching one", pattern: "kit1*", want: "the other"},
		{name: "a glob matching both", pattern: "kit*", wantCode: 1, wantErr: "unable to write more than one asset with `--output`, got 2 assets"},
		{name: "a malformed glob", pattern: "kit[", wantCode: 1, wantErr: "no assets match the file pattern"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Releases.Make("v1.2.3")
			m.Releases.Put("v1.2.3", "kit[1].tar.gz", []byte("one"))
			m.Releases.Put("v1.2.3", "kit1.tar.gz", []byte("the other"))
			out := filepath.Join(t.TempDir(), "got")

			res := run(t, m, "gh", "release", "download", "-R", "example/example", "v1.2.3", "--pattern", tt.pattern, "--output", out)

			got, _ := os.ReadFile(out)
			if res.Code != tt.wantCode || res.Stderr != tt.wantErr || string(got) != tt.want {
				t.Errorf("gh release download --pattern %q = %+v, writing %q, want exit %d, %q, writing %q", tt.pattern, res, got, tt.wantCode, tt.wantErr, tt.want)
			}
		})
	}
}
