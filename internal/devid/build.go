// Package devid is the Developer ID steps: building each app and binary,
// signing, notarising, stapling and verifying them, packaging, summing and
// keeping the release.
package devid

import (
	"context"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// EmbedFunc signs the app built at built, which ships inside the binaries,
// and zips it into the tree.
type EmbedFunc func(ctx context.Context, j *job.Job, app config.App, built string) error

// Build builds each app and binary in the worktree, handing each embedded
// app to embed.
func Build(ctx context.Context, j *job.Job, embed EmbedFunc) error {
	return failure.Failf("%s isn't built yet", "devid.Build")
}
