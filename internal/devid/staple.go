package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Staple staples Apple's ticket to each app that ships.
func Staple(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.Staple")
}
