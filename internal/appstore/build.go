package appstore

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Build archives the app in the tree and exports an .ipa.
func Build(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "appstore.Build")
}
