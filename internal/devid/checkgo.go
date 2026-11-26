package devid

import (
	"context"

	"github.com/leeovery/press/internal/gobuild"
	"github.com/leeovery/press/internal/job"
)

// CheckGoflags is the check item refusing GOFLAGS, or another setting a
// release builds without, where go env -w set it. It says nothing where
// none is set.
func CheckGoflags(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	return nil, gobuild.CheckGoEnv(ctx, j.Runner)
}
