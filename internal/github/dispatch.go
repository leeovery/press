package github

import (
	"context"

	"github.com/leeovery/press/internal/failure"
)

// Dispatch sends repo the repository dispatch in payloadFile.
func (c Client) Dispatch(ctx context.Context, repo, payloadFile string) error {
	return failure.Failf("%s isn't built yet", "github.Client.Dispatch")
}
