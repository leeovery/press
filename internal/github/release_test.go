package github_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

const repo = "/Users/someone/Code/kit"

func TestClient_RunsGhInTheRepository(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "release", "view", "v1.2.3"}})

	if _, err := (github.Client{R: fake, Dir: repo}).ReleaseExists(t.Context(), "v1.2.3"); err != nil {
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
			fake := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "release", "view", "v1.2.3"}, Result: runner.Result{Code: tt.code}})

			got, err := github.Client{R: fake, Dir: repo}.ReleaseExists(t.Context(), "v1.2.3")

			if err != nil || got != tt.want {
				t.Errorf("ReleaseExists(v1.2.3) with gh exiting %d = %v, %v, want %v", tt.code, got, err, tt.want)
			}
		})
	}
}

func TestClient_UploadsClobberingWhatsThere(t *testing.T) {
	t.Parallel()
	want := []string{"gh", "release", "upload", "v1.2.3", "/kept/sums.txt", "/kept/kit.tar.gz", "--clobber"}
	fake := runnertest.New(t, runnertest.Answer{Argv: want})

	err := github.Client{R: fake, Dir: repo}.Upload(t.Context(), "v1.2.3", []string{"/kept/sums.txt", "/kept/kit.tar.gz"})
	if err != nil {
		t.Errorf("Upload(v1.2.3) error = %v", err)
	}
}

func TestClient_AnUploadGhRefusesSaysWhatGhSaid(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "release", "upload", "v1.2.3", "/kept/kit.tar.gz", "--clobber"},
		Result: runner.Result{Code: 1, Stderr: "HTTP 422: Validation Failed\n"},
	})

	err := github.Client{R: fake, Dir: repo}.Upload(t.Context(), "v1.2.3", []string{"/kept/kit.tar.gz"})

	if e, ok := errors.AsType[*failure.Error](err); !ok || e.What != "gh couldn't upload to v1.2.3: HTTP 422: Validation Failed" {
		t.Errorf("Upload(v1.2.3) refused by gh = %v, want gh's words inside press's", err)
	}
}

func TestClient_AssetsAreTheReleasesSizesByName(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "api", "repos/{owner}/{repo}/releases/tags/v1.2.3"},
		Result: runner.Result{Stdout: `{"tag_name":"v1.2.3","assets":[{"name":"kit.tar.gz","size":1024,"state":"uploaded"},{"name":"sums.txt","size":98}]}`},
	})

	got, err := github.Client{R: fake, Dir: repo}.Assets(t.Context(), "v1.2.3")

	want := map[string]int64{"kit.tar.gz": 1024, "sums.txt": 98}
	if err != nil || !maps.Equal(got, want) {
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
			fake := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "api", "repos/{owner}/{repo}/releases/tags/v1.2.3"}, Result: tt.result})

			_, err := github.Client{R: fake, Dir: repo}.Assets(t.Context(), "v1.2.3")

			if err == nil || err.Error() != tt.want {
				t.Errorf("Assets(v1.2.3) error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestClient_LatestIsTheLatestReleasesTag(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "release", "view", "--json", "tagName", "--jq", ".tagName"},
		Result: runner.Result{Stdout: "v1.2.3\n"},
	})

	got, err := github.Client{R: fake, Dir: repo}.Latest(t.Context())

	if err != nil || got != "v1.2.3" {
		t.Errorf("Latest() = %q, %v, want v1.2.3", got, err)
	}
}
