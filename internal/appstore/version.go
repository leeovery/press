package appstore

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// ReleaseVersion is the version and tag of an App Store build: given, else
// mint's, else the project's own MARKETING_VERSION, with no tag.
func ReleaseVersion(ctx context.Context, j *job.Job, given string) (version, tag string, err error) {
	return "", "", failure.Failf("%s isn't built yet", "appstore.ReleaseVersion")
}
