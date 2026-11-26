package github

import (
	"context"

	"github.com/leeovery/press/internal/failure"
)

// Contents is the file at path in repo's default branch.
func (c Client) Contents(ctx context.Context, repo, path string) (string, error) {
	return "", failure.Failf("%s isn't built yet", "github.Client.Contents")
}
