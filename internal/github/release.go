package github

import (
	"context"

	"github.com/leeovery/press/internal/failure"
)

// ReleaseExists reports whether tag has a GitHub release.
func (c Client) ReleaseExists(ctx context.Context, tag string) (bool, error) {
	return false, failure.Failf("%s isn't built yet", "github.Client.ReleaseExists")
}

// Upload uploads files to tag's release, replacing any of the same name.
func (c Client) Upload(ctx context.Context, tag string, files []string) error {
	return failure.Failf("%s isn't built yet", "github.Client.Upload")
}

// Assets are the sizes of tag's release's assets, by name.
func (c Client) Assets(ctx context.Context, tag string) (map[string]int64, error) {
	return nil, failure.Failf("%s isn't built yet", "github.Client.Assets")
}

// Latest is the tag of the repository's latest release.
func (c Client) Latest(ctx context.Context) (string, error) {
	return "", failure.Failf("%s isn't built yet", "github.Client.Latest")
}
