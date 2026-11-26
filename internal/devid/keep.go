package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Keep keeps the release with its commit, pruning old ones.
func Keep(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.Keep")
}
