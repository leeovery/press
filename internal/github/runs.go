package github

import (
	"context"
	"encoding/json/v2"
	"strconv"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// RunState is how a workflow's run stands, in GitHub's words: its status,
// and its conclusion once completed.
type RunState struct {
	Status, Conclusion string
}

// Completed reports whether the run has ended. GitHub owns the words: any
// status but completed reads as still going.
func (s RunState) Completed() bool { return s.Status == "completed" }

// Succeeded reports whether the run ended in success; any other conclusion
// is a failure.
func (s RunState) Succeeded() bool { return s.Completed() && s.Conclusion == "success" }

// listedRun is a run as gh run list --json gives it.
type listedRun struct {
	DatabaseID   int64  `json:"databaseId"`
	DisplayTitle string `json:"displayTitle"`
}

// Runs are the newest 20 runs of repo's workflow a repository dispatch
// started, newest first.
func (c Client) Runs(ctx context.Context, repo, workflow string) ([]Run, error) {
	why := "gh can't list " + repo + "'s " + workflow + " runs"
	res, err := runner.Must(ctx, c.R, c.ask(
		"run", "list", "-R", repo, "--workflow", workflow, "--event", "repository_dispatch",
		"--limit", "20", "--json", "databaseId,displayTitle",
	), why)
	if err != nil {
		return nil, err
	}
	var listed []listedRun
	if err := json.Unmarshal([]byte(res.Stdout), &listed); err != nil {
		return nil, failure.Failf("%s: gh's list doesn't read as JSON: %v", why, err)
	}
	runs := make([]Run, len(listed))
	for i, l := range listed {
		runs[i] = Run{ID: l.DatabaseID, Title: l.DisplayTitle}
	}
	return runs, nil
}

// RunState is how repo's run id stands.
func (c Client) RunState(ctx context.Context, repo string, id int64) (RunState, error) {
	why := "gh can't read " + repo + "'s run " + strconv.FormatInt(id, 10)
	res, err := runner.Must(ctx, c.R, c.ask("run", "view", strconv.FormatInt(id, 10), "-R", repo, "--json", "status,conclusion"), why)
	if err != nil {
		return RunState{}, err
	}
	var state struct {
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &state); err != nil {
		return RunState{}, failure.Failf("%s: gh's answer doesn't read as JSON: %v", why, err)
	}
	return RunState{Status: state.Status, Conclusion: state.Conclusion}, nil
}

// FailedLog is what the failed steps of repo's run id said.
func (c Client) FailedLog(ctx context.Context, repo string, id int64) (string, error) {
	res, err := runner.Must(ctx, c.R, c.ask("run", "view", strconv.FormatInt(id, 10), "-R", repo, "--log-failed"),
		"gh can't read the log of "+repo+"'s run "+strconv.FormatInt(id, 10))
	return res.Stdout, err
}
