package github

import (
	"context"

	"github.com/leeovery/press/internal/runner"
)

// Dispatch sends repo the repository dispatch whose body is in payloadFile.
// It has no deadline but the run's: GitHub can't tell a dispatch sent twice
// from two, so one cut short would leave unknown whether it went.
func (c Client) Dispatch(ctx context.Context, repo, payloadFile string) error {
	_, err := runner.Must(ctx, c.R, c.gh("api", "repos/"+repo+"/dispatches", "--method", "POST", "--input", payloadFile),
		"gh couldn't send "+repo+" the dispatch in "+payloadFile)
	return err
}
