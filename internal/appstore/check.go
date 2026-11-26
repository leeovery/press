// Package appstore is the App Store steps: checking Xcode, the project and
// App Store Connect, archiving and exporting, keeping, and uploading to
// TestFlight.
package appstore

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// CheckMac is the check items of the Mac an App Store build needs: Xcode,
// Apple's tools, the key, the signing keychain and its Apple Development
// identity.
func CheckMac(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	return nil, failure.Failf("%s isn't built yet", "appstore.CheckMac")
}

// CheckApp is the check items of the project: its app in App Store Connect,
// and its version.
func CheckApp(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	return nil, failure.Failf("%s isn't built yet", "appstore.CheckApp")
}
