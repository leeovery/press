package github_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

// The answers below are as gh 2.105.0 gives them, the repository's names
// and the file made up.
const (
	// notFound is what gh api says of a path the repository hasn't got.
	notFound = "gh: Not Found (HTTP 404)\n"
	// listed is gh run list --json databaseId,displayTitle.
	listed = `[{"databaseId":45863346594,"displayTitle":"Write formula kit v1.2.3 (0123abcd)"},{"databaseId":45863346593,"displayTitle":"Add a tool"}]`
	// viewed is gh run view --json status,conclusion of a run that's done.
	viewed = `{"conclusion":"success","status":"completed"}`
	// contents is gh api's .content of a file, its base64 in lines of 60.
	contents = "Y2xhc3MgS2l0IDwgRm9ybXVsYQogIGRlc2MgIlNldCB1cCBhIE1hYyBmcm9t\nIGEgY29uZmlnIHJlcG9zaXRvcnkiCiAgdmVyc2lvbiAiMS4yLjMiCmVuZAo=\n"
	// contentsText is the file contents holds.
	contentsText = "class Kit < Formula\n  desc \"Set up a Mac from a config repository\"\n  version \"1.2.3\"\nend\n"
)

const tapRepo = "example/homebrew-tools"

func client(f *runnertest.Fake) github.Client { return github.Client{R: f, Dir: "/Users/someone/kit"} }

func TestDispatch_PostsThePayloadFileWithNoDeadlineButTheRuns(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv: []string{"gh", "api", "repos/example/homebrew-tools/dispatches", "--method", "POST", "--input", "/kept/tap.json"},
	})

	err := client(f).Dispatch(t.Context(), tapRepo, "/kept/tap.json")

	if err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	if got := f.Ran()[0].Timeout; got != 0 {
		t.Errorf("Dispatch() ran gh with a timeout of %v, want none: a dispatch cut short may have gone", got)
	}
}

func TestDispatch_SaysWhatGhSaid(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "api", "repos/example/homebrew-tools/dispatches", "--method", "POST", "--input", "/kept/tap.json"},
		Result: runner.Result{Code: 1, Stderr: "gh: Not Found (HTTP 404)\n"},
	})

	err := client(f).Dispatch(t.Context(), tapRepo, "/kept/tap.json")

	want := "gh couldn't send example/homebrew-tools the dispatch in /kept/tap.json: gh: Not Found (HTTP 404)"
	if err == nil || err.Error() != want {
		t.Errorf("Dispatch() error = %v, want %s", err, want)
	}
}

func TestRuns_ReadsEachRunsIDAndTitle(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "run", "list", "-R", tapRepo, "--workflow", "write-formula.yml", "--event", "repository_dispatch", "--limit", "20", "--json", "databaseId,displayTitle"},
		Result: runner.Result{Stdout: listed},
	})

	got, err := client(f).Runs(t.Context(), tapRepo, "write-formula.yml")

	want := []github.Run{{ID: 45863346594, Title: "Write formula kit v1.2.3 (0123abcd)"}, {ID: 45863346593, Title: "Add a tool"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Runs() = %v, %v; want %v", got, err, want)
	}
	if timeout := f.Ran()[0].Timeout; timeout != 30*time.Second {
		t.Errorf("Runs() ran gh with a timeout of %v, want 30s", timeout)
	}
}

func TestRuns_RefusesAListThatIsntJSON(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "run", "list", "-R", tapRepo, "--workflow", "write-formula.yml", "--event", "repository_dispatch", "--limit", "20", "--json", "databaseId,displayTitle"},
		Result: runner.Result{Stdout: "no runs\n"},
	})

	_, err := client(f).Runs(t.Context(), tapRepo, "write-formula.yml")

	if _, ok := errors.AsType[*failure.Error](err); !ok {
		t.Errorf("Runs() error = %v, want a failure saying gh's list doesn't read", err)
	}
}

func TestRunState_ReadsStatusAndConclusion(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "run", "view", "45863346594", "-R", tapRepo, "--json", "status,conclusion"},
		Result: runner.Result{Stdout: viewed},
	})

	got, err := client(f).RunState(t.Context(), tapRepo, 45863346594)

	if want := (github.RunState{Status: "completed", Conclusion: "success"}); err != nil || got != want {
		t.Errorf("RunState() = %+v, %v; want %+v", got, err, want)
	}
}

func TestRunState_CompletedAndSucceeded(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                         string
		state                        github.RunState
		wantCompleted, wantSucceeded bool
	}{
		{name: "queued", state: github.RunState{Status: "queued"}},
		{name: "in progress", state: github.RunState{Status: "in_progress"}},
		{name: "a status GitHub adds", state: github.RunState{Status: "requested"}},
		{name: "succeeded", state: github.RunState{Status: "completed", Conclusion: "success"}, wantCompleted: true, wantSucceeded: true},
		{name: "failed", state: github.RunState{Status: "completed", Conclusion: "failure"}, wantCompleted: true},
		{name: "cancelled", state: github.RunState{Status: "completed", Conclusion: "cancelled"}, wantCompleted: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if completed, succeeded := tt.state.Completed(), tt.state.Succeeded(); completed != tt.wantCompleted || succeeded != tt.wantSucceeded {
				t.Errorf("%+v: Completed() = %t, Succeeded() = %t; want %t, %t", tt.state, completed, succeeded, tt.wantCompleted, tt.wantSucceeded)
			}
		})
	}
}

func TestFailedLog_IsWhatTheFailedStepsSaid(t *testing.T) {
	t.Parallel()
	log := "write\tCheck and write\t2026-11-26T10:00:00.0000000Z write-formula: the kind \"tool\" is neither formula nor cask.\n"
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "run", "view", "45863346594", "-R", tapRepo, "--log-failed"},
		Result: runner.Result{Stdout: log},
	})

	got, err := client(f).FailedLog(t.Context(), tapRepo, 45863346594)

	if err != nil || got != log {
		t.Errorf("FailedLog() = %q, %v; want %q", got, err, log)
	}
}

func TestContents_DecodesGitHubsLinesOfBase64(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "api", "repos/example/homebrew-tools/contents/Formula/kit.rb", "--jq", ".content"},
		Result: runner.Result{Stdout: contents},
	})

	got, found, err := client(f).Contents(t.Context(), tapRepo, "Formula/kit.rb")

	if err != nil || !found || got != contentsText {
		t.Errorf("Contents() = %q, %t, %v; want %q, found", got, found, err, contentsText)
	}
}

func TestContents_AMissingFileIsNotFound(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv: []string{"gh", "api", "repos/example/homebrew-tools/contents/Formula/kit.rb", "--jq", ".content"},
		Result: runner.Result{
			Code:   1,
			Stdout: `{"message":"Not Found","documentation_url":"https://docs.github.com/rest/repos/contents#get-repository-content","status":"404"}`,
			Stderr: notFound,
		},
	})

	got, found, err := client(f).Contents(t.Context(), tapRepo, "Formula/kit.rb")

	if err != nil || found || got != "" {
		t.Errorf("Contents() = %q, %t, %v; want nothing found", got, found, err)
	}
}

func TestContents_AnyOtherFailureSaysWhatGhSaid(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"gh", "api", "repos/example/homebrew-tools/contents/Formula/kit.rb", "--jq", ".content"},
		Result: runner.Result{Code: 1, Stderr: "error connecting to api.github.com\n"},
	})

	_, _, err := client(f).Contents(t.Context(), tapRepo, "Formula/kit.rb")

	want := "gh can't read Formula/kit.rb in example/homebrew-tools: error connecting to api.github.com"
	if err == nil || err.Error() != want {
		t.Errorf("Contents() error = %v, want %s", err, want)
	}
}

func TestReadable_AsksForTheRepository(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		result       runner.Result
		wantReadable bool
		wantErr      string
	}{
		{name: "one gh can read", result: runner.Result{}, wantReadable: true},
		{name: "one gh's token can't see", result: runner.Result{Code: 1, Stderr: notFound}},
		{name: "GitHub failing", result: runner.Result{Code: 1, Stderr: "gh: Bad Gateway (HTTP 502)\n"}, wantErr: "gh can't read example/homebrew-tools: gh: Bad Gateway (HTTP 502)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := runnertest.New(t, runnertest.Answer{Argv: []string{"gh", "api", "repos/example/homebrew-tools", "--silent"}, Result: tt.result})

			readable, err := client(f).Readable(t.Context(), tapRepo)

			if readable != tt.wantReadable || (err == nil) != (tt.wantErr == "") || (err != nil && err.Error() != tt.wantErr) {
				t.Errorf("Readable() = %t, %v; want %t, %q", readable, err, tt.wantReadable, tt.wantErr)
			}
		})
	}
}
