package appstore

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Upload uploads the kept build to TestFlight, building the tag again with
// rebuild where what's kept doesn't fit it, and waits on Apple's processing.
func Upload(ctx context.Context, j *job.Job, rebuild job.StepFunc) error {
	return failure.Failf("%s isn't built yet", "appstore.Upload")
}
