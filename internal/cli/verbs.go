package cli

import (
	"context"

	"github.com/leeovery/press/internal/failure"
)

// Call is what a verb is asked to do, read from its command line.
type Call struct {
	// Version is the version given, "" for mint's: check, build, prepare and
	// upload take one.
	Version string
	// Ref is the ref to build, given after a version: build and prepare.
	Ref string
	// Folder is the folder whose parts to sign or check: sign and verify.
	Folder string
	// Dev is --dev: no secure timestamp, ticket or Gatekeeper.
	Dev bool
	// DryRun is --dry-run: say what upload would do, and send nothing.
	DryRun bool
}

// Verbs does what each verb asks.
//
//nolint:interfacebloat // one method a verb, so an implementation missing one doesn't compile
type Verbs interface {
	Check(ctx context.Context, call Call) error
	Build(ctx context.Context, call Call) error
	Sign(ctx context.Context, call Call) error
	Notarise(ctx context.Context, call Call) error
	Staple(ctx context.Context, call Call) error
	Verify(ctx context.Context, call Call) error
	Package(ctx context.Context, call Call) error
	Sum(ctx context.Context, call Call) error
	Keep(ctx context.Context, call Call) error
	Prepare(ctx context.Context, call Call) error
	Upload(ctx context.Context, call Call) error
}

// notBuilt is the Verbs of a press none of whose verbs are built yet: each
// fails, saying so.
type notBuilt struct{}

func (notBuilt) Check(context.Context, Call) error    { return notYet("check") }
func (notBuilt) Build(context.Context, Call) error    { return notYet("build") }
func (notBuilt) Sign(context.Context, Call) error     { return notYet("sign") }
func (notBuilt) Notarise(context.Context, Call) error { return notYet("notarise") }
func (notBuilt) Staple(context.Context, Call) error   { return notYet("staple") }
func (notBuilt) Verify(context.Context, Call) error   { return notYet("verify") }
func (notBuilt) Package(context.Context, Call) error  { return notYet("package") }
func (notBuilt) Sum(context.Context, Call) error      { return notYet("sum") }
func (notBuilt) Keep(context.Context, Call) error     { return notYet("keep") }
func (notBuilt) Prepare(context.Context, Call) error  { return notYet("prepare") }
func (notBuilt) Upload(context.Context, Call) error   { return notYet("upload") }

func notYet(verb string) error {
	return failure.Failf("press %s isn't built yet", verb)
}
