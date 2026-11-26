package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// SignFolder signs the parts .press.toml lists, as found in j.Folder.
func SignFolder(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.SignFolder")
}

// VerifyFolder checks the parts .press.toml lists, as found in j.Folder.
func VerifyFolder(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.VerifyFolder")
}
