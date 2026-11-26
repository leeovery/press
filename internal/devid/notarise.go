package devid

import (
	"context"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
)

// Notarise sends what ships to Apple's notary service and waits for its
// verdict.
func Notarise(ctx context.Context, j *job.Job) error {
	return failure.Failf("%s isn't built yet", "devid.Notarise")
}
