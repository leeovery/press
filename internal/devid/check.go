package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// CheckNotary is the check item that notarytool signs in with the App Store
// Connect key.
func CheckNotary(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	return nil, failure.Failf("%s isn't built yet", "devid.CheckNotary")
}
