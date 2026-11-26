package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Sum writes the archives' SHA-256 sums.
func Sum(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.Sum")
}
