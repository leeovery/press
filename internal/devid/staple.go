package devid

import (
	"context"
	"path/filepath"

	"github.com/leeovery/press/internal/gatekeeper"
	"github.com/leeovery/press/internal/job"
)

// Staple staples Apple's ticket to each app that ships. An embedded app is
// notarised, not stapled, as what ships is its copy inside the binaries, and
// a bare binary can't hold a ticket.
func Staple(ctx context.Context, j *job.Job) error {
	for _, app := range j.Project.Shipped() {
		if err := gatekeeper.Staple(ctx, j.Runner, filepath.Join(j.Work.Apps, app.Path)); err != nil {
			return err
		}
		j.Log.Sayf("Stapled %s", app.Path)
	}
	return nil
}
