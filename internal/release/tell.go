package release

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Tell sends the tap the release kept in kept, and watches the run it
// starts.
func Tell(ctx context.Context, j *job.Job, kept string) error {
	return failure.Failf("%s isn't built yet", "release.Tell")
}

// CheckTap is the check item that the tap can be told, and its template
// fills.
func CheckTap(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	return nil, failure.Failf("%s isn't built yet", "release.CheckTap")
}
