package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// CheckGoflags is the check item refusing a GOFLAGS that go env -w set.
func CheckGoflags(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	return nil, failure.Failf("%s isn't built yet", "devid.CheckGoflags")
}
