package github

import (
	"context"

	"github.com/leeovery/press/internal/failure"
)

// Runs are repo's workflow's runs a repository dispatch started.
func (c Client) Runs(ctx context.Context, repo, workflow string) ([]Run, error) {
	return nil, failure.Failf("%s isn't built yet", "github.Client.Runs")
}

// RunState is the status and conclusion of repo's run id.
func (c Client) RunState(ctx context.Context, repo string, id int64) (status, conclusion string, err error) {
	return "", "", failure.Failf("%s isn't built yet", "github.Client.RunState")
}
