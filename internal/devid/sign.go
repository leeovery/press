package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Sign signs each shipped app inside out, then each Mac binary.
func Sign(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.Sign")
}
