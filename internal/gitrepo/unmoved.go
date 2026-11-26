package gitrepo

import (
	"context"
	"fmt"

	"github.com/leeovery/press/internal/failure"
)

// Short is commit as people read it: its first seven characters.
func Short(commit string) string { return commit[:min(7, len(commit))] }

// EnsureUnmoved refuses HEAD moved from commit, the commit a release of HEAD
// builds, or the checkout changed, as Clean reads it: mint would tag what
// wasn't built, committing those changes into the tag. A release asks it
// before building, after, and as it keeps what it built.
func (g *Repo) EnsureUnmoved(ctx context.Context, commit string) error {
	head, err := g.Head(ctx)
	if err != nil {
		return err
	}
	if head != commit {
		return failure.Fail(fmt.Sprintf("HEAD moved from %s, the commit this release builds, to %s, which mint would tag unbuilt", commit, head), "release again")
	}
	clean, err := g.Clean(ctx)
	if err != nil {
		return err
	}
	if !clean {
		return failure.Fail(
			fmt.Sprintf("the checkout changed during the release of %s: mint would commit those changes into the tag unbuilt", Short(commit)),
			"undo, remove or commit them, or have git ignore them, then release again",
		)
	}
	return nil
}
