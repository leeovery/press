package gitrepo

import (
	"context"
	"fmt"

	"github.com/leeovery/press/internal/failure"
)

// Short is commit as people read it: its first seven characters.
func Short(commit string) string { return commit[:min(7, len(commit))] }

// EnsureUnmoved refuses HEAD moved from commit, the commit a release of HEAD
// builds, or the checkout changed, as Clean reads it: the release tool would
// tag what press didn't build, committing those changes into the tag. A
// release asks it before building, after, and as it keeps what it built.
func (g *Repo) EnsureUnmoved(ctx context.Context, commit string) error {
	head, err := g.Head(ctx)
	if err != nil {
		return err
	}
	if head != commit {
		return failure.Fail(fmt.Sprintf("HEAD moved from %s, the commit this release builds, to %s, so the tag would name a commit press didn't build", commit, head), "release again")
	}
	clean, change, err := g.Clean(ctx)
	switch {
	case err != nil:
		return err
	case clean:
		return nil
	case change.Why != "":
		return failure.Fail(
			fmt.Sprintf("the checkout changed during the release of %s: %s, so the tag would hold changes press didn't build", Short(commit), change.Why),
			change.Undo+", then release again",
		)
	}
	return failure.Fail(
		fmt.Sprintf("the checkout changed during the release of %s: the tag would hold changes press didn't build", Short(commit)),
		"undo, remove or commit them, or have git ignore them, then release again",
	)
}
