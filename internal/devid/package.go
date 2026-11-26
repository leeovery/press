package devid

import (
	"context"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// VerifyFunc checks each part of the archive a, unpacked in unpacked.
type VerifyFunc func(ctx context.Context, j *job.Job, unpacked string, a config.Archive) error

// Package makes the archives, then unpacks each and checks it with verify.
func Package(ctx context.Context, j *job.Job, verify VerifyFunc) error {
	return failure.Failf("%s isn't built yet", "devid.Package")
}
