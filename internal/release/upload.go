// Package release is a Developer ID release's upload: whether what's kept
// fits the tag, building it again where it doesn't, uploading it to the
// GitHub release, and telling the tap.
package release

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// TellFunc tells the tap of the release kept in kept.
type TellFunc func(ctx context.Context, j *job.Job, kept string) error

// Upload uploads the kept release to its GitHub release, building the tag
// again with rebuild where what's kept doesn't fit it, then tells the tap
// with tell.
func Upload(ctx context.Context, j *job.Job, tell TellFunc, rebuild job.StepFunc) error {
	return failure.Failf("%s isn't built yet", "release.Upload")
}
