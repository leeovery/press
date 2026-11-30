package github_test

import (
	"testing"
	"time"

	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

func TestClient_ReadsAskWithinThirtySecondsAndWritesHaveNoDeadline(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		argv   []string
		stdout string
		call   func(github.Client) error
		want   time.Duration
	}{
		{
			name: "ReleaseExists", argv: []string{"gh", "release", "view", "-R", "example/kit", "v1.2.3"}, want: 30 * time.Second,
			call: func(c github.Client) error { _, err := c.ReleaseExists(t.Context(), "v1.2.3"); return err },
		},
		{
			name: "Assets", argv: []string{"gh", "api", "repos/example/kit/releases/tags/v1.2.3"}, stdout: `{"assets":[]}`, want: 30 * time.Second,
			call: func(c github.Client) error { _, err := c.Assets(t.Context(), "v1.2.3"); return err },
		},
		{
			name: "Upload", argv: []string{"gh", "release", "upload", "-R", "example/kit", "v1.2.3", "/kept/kit.tar.gz"},
			call: func(c github.Client) error { return c.Upload(t.Context(), "v1.2.3", []string{"/kept/kit.tar.gz"}) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := runnertest.New(t, runnertest.Answer{Argv: tt.argv, Result: runner.Result{Stdout: tt.stdout}})

			if err := tt.call(github.Client{R: f, Dir: repo, Repo: "example/kit"}); err != nil {
				t.Fatalf("%s() error = %v", tt.name, err)
			}

			if got := f.Ran()[0].Timeout; got != tt.want {
				t.Errorf("%s() ran gh with a deadline of %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestClient_AReleaseViewThatRanOutOfTimeFails(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "release", "view", "-R", "example/kit", "v1.2.3"},
		Result: runner.Result{Code: runner.CodeTimedOut, Stderr: "gh didn't finish within 30 seconds"},
	})

	_, err := github.Client{R: f, Dir: repo, Repo: "example/kit"}.ReleaseExists(t.Context(), "v1.2.3")

	if want := "gh can't find the GitHub release v1.2.3: gh didn't finish within 30 seconds"; err == nil || err.Error() != want {
		t.Errorf("ReleaseExists(v1.2.3) error = %v, want %q", err, want)
	}
}

func TestRepoOf_ReadsAGitHubRemote(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url, want string
	}{
		{url: "git@github.com:example/kit.git", want: "example/kit"},
		{url: "git@github.com:example/kit", want: "example/kit"},
		{url: "ssh://git@github.com/example/kit.git", want: "example/kit"},
		{url: "ssh://git@github.com/example/kit", want: "example/kit"},
		{url: "https://github.com/example/kit.git", want: "example/kit"},
		{url: "https://github.com/example/kit", want: "example/kit"},
		{url: "https://github.com/example/homebrew-tools.v2", want: "example/homebrew-tools.v2"},
		{url: "https://github.com/example/kit/", want: "example/kit"},
		{url: "https://github.com/example/kit.git/", want: "example/kit"},
		{url: "https://git@github.com/example/kit.git", want: "example/kit"},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()
			if got, ok := github.RepoOf(tt.url); !ok || got != tt.want {
				t.Errorf("RepoOf(%s) = %q, %v, want %q", tt.url, got, ok, tt.want)
			}
		})
	}
}

func TestRepoOf_RefusesAnyOtherRemote(t *testing.T) {
	t.Parallel()
	for _, url := range []string{
		"git@gitlab.example.com:example/kit.git",
		"https://example.com/example/kit.git",
		"http://github.com/example/kit.git",
		"/Users/someone/Code/kit.git",
		"https://github.com/example",
		"https://github.com/example/kit/tree/main",
		"git@github.com:example/..",
		"github-work:example/kit.git",
		"https://someone@gitlab.example.com/example/kit.git",
		"",
	} {
		t.Run(url, func(t *testing.T) {
			t.Parallel()
			if got, ok := github.RepoOf(url); ok {
				t.Errorf("RepoOf(%q) = %q, true, want none", url, got)
			}
		})
	}
}
