package github_test

import (
	"errors"
	"maps"
	"path/filepath"
	"testing"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

const repo = "/Users/someone/Code/kit"

func TestClient_RunsGhInTheRepository(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "release", "view", "-R", "example/kit", "v1.2.3"}})

	if _, err := (github.Client{R: fake, Dir: repo, Repo: "example/kit"}).ReleaseExists(t.Context(), "v1.2.3"); err != nil {
		t.Fatalf("ReleaseExists(v1.2.3) error = %v", err)
	}

	if got := fake.Ran()[0].Dir; got != repo {
		t.Errorf("ReleaseExists(v1.2.3) ran gh in %q, want %q", got, repo)
	}
}

func TestClient_ReleaseExistsWhereGhViewsIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		code int
		want bool
	}{
		{name: "viewed", code: 0, want: true},
		{name: "not found", code: 1, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "release", "view", "-R", "example/kit", "v1.2.3"}, Result: runner.Result{Code: tt.code}})

			got, err := github.Client{R: fake, Dir: repo, Repo: "example/kit"}.ReleaseExists(t.Context(), "v1.2.3")

			if err != nil || got != tt.want {
				t.Errorf("ReleaseExists(v1.2.3) with gh exiting %d = %v, %v, want %v", tt.code, got, err, tt.want)
			}
		})
	}
}

func TestClient_UploadsReplacingNothing(t *testing.T) {
	t.Parallel()
	want := []string{"gh", "release", "upload", "-R", "example/kit", "v1.2.3", "/kept/sums.txt", "/kept/kit.tar.gz"}
	fake := runnertest.New(t, runnertest.Answer{Argv: want})

	err := github.Client{R: fake, Dir: repo, Repo: "example/kit"}.Upload(t.Context(), "v1.2.3", []string{"/kept/sums.txt", "/kept/kit.tar.gz"})
	if err != nil {
		t.Errorf("Upload(v1.2.3) error = %v", err)
	}
}

func TestClient_AnUploadGhRefusesSaysWhatGhSaid(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "release", "upload", "-R", "example/kit", "v1.2.3", "/kept/kit.tar.gz"},
		Result: runner.Result{Code: 1, Stderr: "HTTP 422: Validation Failed\n"},
	})

	err := github.Client{R: fake, Dir: repo, Repo: "example/kit"}.Upload(t.Context(), "v1.2.3", []string{"/kept/kit.tar.gz"})

	if e, ok := errors.AsType[*failure.Error](err); !ok || e.What != "gh couldn't upload to v1.2.3: HTTP 422: Validation Failed" {
		t.Errorf("Upload(v1.2.3) refused by gh = %v, want gh's words inside press's", err)
	}
}

func TestClient_DownloadsAnAssetToAFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		result  runner.Result
		wantErr string
	}{
		{name: "downloaded"},
		{name: "refused", result: runner.Result{Code: 1, Stderr: "no assets match the file pattern\n"}, wantErr: "gh couldn't download kit_checksums.txt from v1.2.3: no assets match the file pattern"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, runnertest.Answer{
				Argv:   []string{"gh", "release", "download", "-R", "example/kit", "v1.2.3", "--pattern", "kit_checksums.txt", "--output", "/tmp/sums.txt"},
				Result: tt.result,
			})

			err := github.Client{R: fake, Dir: repo, Repo: "example/kit"}.Download(t.Context(), "v1.2.3", "kit_checksums.txt", "/tmp/sums.txt")

			var got string
			if err != nil {
				got = err.Error()
			}
			if got != tt.wantErr {
				t.Errorf("Download() = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestClient_DownloadsANameHoldingGlobCharactersAsItself(t *testing.T) {
	t.Parallel()
	name := `kit[1]*?\.tar.gz`
	pattern := `kit\[1]\*\?\\.tar.gz`
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "release", "download", "-R", "example/kit", "v1.2.3", "--pattern", pattern, "--output", "/tmp/kit.tar.gz"}})

	if err := (github.Client{R: fake, Dir: repo, Repo: "example/kit"}).Download(t.Context(), "v1.2.3", name, "/tmp/kit.tar.gz"); err != nil {
		t.Fatalf("Download(%q) error = %v", name, err)
	}

	// gh matches the pattern with filepath.Match, so it's matched here as gh
	// matches it.
	for _, other := range []string{name, "kit1*?\\.tar.gz", "kit[1]xy\\.tar.gz", "kit[1]*?a.tar.gz"} {
		if matched, err := filepath.Match(pattern, other); err != nil || matched != (other == name) {
			t.Errorf("the pattern %q matches %q: %v, %v; want it to match %q alone", pattern, other, matched, err, name)
		}
	}
}

func TestClient_AssetsAsksForATagHoldingASlashEscaped(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "api", "repos/example/kit/releases/tags/kit%2Fv1.2.3"},
		Result: runner.Result{Stdout: `{"tag_name":"kit/v1.2.3","assets":[{"name":"kit.tar.gz","size":1024,"state":"uploaded"}]}`},
	})

	got, err := github.Client{R: fake, Dir: repo, Repo: "example/kit"}.Assets(t.Context(), "kit/v1.2.3")

	if err != nil || got["kit.tar.gz"].Size != 1024 {
		t.Errorf("Assets(kit/v1.2.3) = %v, %v, want kit.tar.gz, read with the tag escaped", got, err)
	}
}

func TestClient_AssetsAreTheReleasesSizesAndStatesByName(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "api", "repos/example/kit/releases/tags/v1.2.3"},
		Result: runner.Result{Stdout: `{"tag_name":"v1.2.3","assets":[{"name":"kit.tar.gz","size":1024,"state":"uploaded"},{"name":"sums.txt","size":98,"state":"open"}]}`},
	})

	got, err := github.Client{R: fake, Dir: repo, Repo: "example/kit"}.Assets(t.Context(), "v1.2.3")

	want := map[string]github.Asset{"kit.tar.gz": {Size: 1024, State: "uploaded"}, "sums.txt": {Size: 98, State: "open"}}
	if err != nil || !maps.Equal(got, want) || !got["kit.tar.gz"].Uploaded() || got["sums.txt"].Uploaded() {
		t.Errorf("Assets(v1.2.3) = %v, %v, want %v", got, err, want)
	}
}

func TestClient_AssetsGhCantReadFail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		result runner.Result
		want   string
	}{
		{
			name:   "gh fails",
			result: runner.Result{Code: 1, Stderr: "gh: Not Found (HTTP 404)\n"},
			want:   "gh can't read the release v1.2.3: gh: Not Found (HTTP 404)",
		},
		{
			name:   "not JSON",
			result: runner.Result{Stdout: "<html>"},
			want:   "gh can't read the release v1.2.3: jsontext: invalid character '<' at start of value",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "api", "repos/example/kit/releases/tags/v1.2.3"}, Result: tt.result})

			_, err := github.Client{R: fake, Dir: repo, Repo: "example/kit"}.Assets(t.Context(), "v1.2.3")

			if err == nil || err.Error() != tt.want {
				t.Errorf("Assets(v1.2.3) error = %v, want %q", err, tt.want)
			}
		})
	}
}
