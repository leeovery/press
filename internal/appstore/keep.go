package appstore

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Keep keeps the archive and the .ipa with their commit.
func Keep(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "appstore.Keep")
}
