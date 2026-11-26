package devid

import (
	"context"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Embed signs the embedded app built at built inside out, and zips it into
// the tree.
func Embed(ctx context.Context, j *job.Job, app config.App, built string) error {
	return failure.Failf("%s isn't built yet", "devid.Embed")
}
