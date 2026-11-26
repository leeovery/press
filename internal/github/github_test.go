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
			name: "ReleaseExists", argv: []string{"gh", "release", "view", "v1.2.3"}, want: 30 * time.Second,
			call: func(c github.Client) error { _, err := c.ReleaseExists(t.Context(), "v1.2.3"); return err },
		},
		{
			name: "Assets", argv: []string{"gh", "api", "repos/{owner}/{repo}/releases/tags/v1.2.3"}, stdout: `{"assets":[]}`, want: 30 * time.Second,
			call: func(c github.Client) error { _, err := c.Assets(t.Context(), "v1.2.3"); return err },
		},
		{
			name: "Latest", argv: []string{"gh", "release", "view", "--json", "tagName", "--jq", ".tagName"}, stdout: "v1.2.3\n", want: 30 * time.Second,
			call: func(c github.Client) error { _, err := c.Latest(t.Context()); return err },
		},
		{
			name: "Upload", argv: []string{"gh", "release", "upload", "v1.2.3", "/kept/kit.tar.gz", "--clobber"},
			call: func(c github.Client) error { return c.Upload(t.Context(), "v1.2.3", []string{"/kept/kit.tar.gz"}) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := runnertest.New(t, runnertest.Answer{Argv: tt.argv, Result: runner.Result{Stdout: tt.stdout}})

			if err := tt.call(client(f)); err != nil {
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
		Argv:   []string{"gh", "release", "view", "v1.2.3"},
		Result: runner.Result{Code: runner.CodeTimedOut, Stderr: "gh didn't finish within 30 seconds"},
	})

	_, err := client(f).ReleaseExists(t.Context(), "v1.2.3")

	if want := "gh can't find the GitHub release v1.2.3: gh didn't finish within 30 seconds"; err == nil || err.Error() != want {
		t.Errorf("ReleaseExists(v1.2.3) error = %v, want %q", err, want)
	}
}
