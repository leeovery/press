package devid

import (
	"context"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Verify checks what's built: signatures, versions, tickets and Gatekeeper.
func Verify(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.Verify")
}

// VerifyArchive checks each part of the archive a, unpacked in unpacked.
func VerifyArchive(ctx context.Context, j *job.Job, unpacked string, a config.Archive) error {
	return failure.Failf("%s isn't built yet", "devid.VerifyArchive")
}
