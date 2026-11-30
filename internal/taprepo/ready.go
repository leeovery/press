package taprepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner"
)

// ready readies the clone for a try, and gives the tap's default branch: it
// clones the tap where there's no clone, fetches, then resets and cleans
// the clone to that branch. A clone that isn't the tap's, or that won't
// reset or clean, is damaged: deleted and cloned again, once. A fetch that
// fails fails, the clone kept, as it's the network or the key.
func (c Clone) ready(ctx context.Context) (string, error) {
	fresh, err := c.cloned(ctx)
	if err != nil {
		return "", err
	}
	branch, why, err := c.reset(ctx)
	if err != nil || why == "" {
		return branch, err
	}
	if fresh {
		return "", c.wontReset(why)
	}
	if err := c.reclone(ctx, why); err != nil {
		return "", err
	}
	branch, why, err = c.reset(ctx)
	if err == nil && why != "" {
		return "", c.wontReset(why)
	}
	return branch, err
}

// cloned clones the tap where there's no clone, or where the clone isn't
// the tap's, reporting whether it did.
func (c Clone) cloned(ctx context.Context) (bool, error) {
	entries, err := os.ReadDir(c.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("read the tap's clone: %w", err)
	}
	if len(entries) == 0 {
		return true, c.clone(ctx)
	}
	why, err := c.damaged(ctx)
	if err != nil || why == "" {
		return false, err
	}
	return true, c.reclone(ctx, why)
}

// clone clones the tap into the clone's folder, where there's none, or it
// holds nothing. Its remote is origin, whatever the user's git calls a
// clone's by default.
func (c Clone) clone(ctx context.Context) error {
	taps := filepath.Dir(c.Dir)
	if err := os.MkdirAll(taps, 0o700); err != nil {
		return fmt.Errorf("make the taps' folder: %w", err)
	}
	g := apart(gitrepo.Command(taps, "clone", "--origin", "origin", c.URL, c.Dir))
	_, err := must(ctx, c.r, g, "git can't clone the tap, "+c.shown, "")
	return err
}

// reclone deletes the clone, damaged as why says, and clones the tap again,
// refusing a clone that's damaged still.
func (c Clone) reclone(ctx context.Context, why string) error {
	c.say(fmt.Sprintf("Cloning the tap again into %s, as %s.", c.Dir, why))
	if err := os.RemoveAll(c.Dir); err != nil {
		return fmt.Errorf("remove the tap's damaged clone: %w", err)
	}
	if err := c.clone(ctx); err != nil {
		return err
	}
	still, err := c.damaged(ctx)
	if err != nil || still == "" {
		return err
	}
	return failure.Fail(fmt.Sprintf("the tap's clone, %s, cloned again, isn't the tap's still: %s", c.Dir, still), c.removeIt())
}

// damaged says why the clone isn't the tap's: it's no repository whose top
// is the clone, or its origin is another; "" where it is the tap's.
func (c Clone) damaged(ctx context.Context) (string, error) {
	res, err := runner.Try(ctx, c.r, c.git("rev-parse", "--show-toplevel"), "git can't read the tap's clone")
	if err != nil {
		return "", err
	}
	if !res.OK() || !sameFolder(strings.TrimSpace(res.Stdout), c.Dir) {
		return "it isn't a git repository of its own", nil
	}
	res, err = runner.Try(ctx, c.r, c.git("config", "--get", "remote.origin.url"), "git can't read the tap's clone")
	if err != nil {
		return "", err
	}
	switch origin := strings.TrimSpace(res.Stdout); {
	case !res.OK() || origin == "":
		return "it has no origin", nil
	case origin != c.URL:
		return "its origin is " + config.ShownURL(origin) + ", not " + c.shown, nil
	}
	return "", nil
}

// reset fetches the tap, then resets and cleans the clone to its default
// branch, which it gives. why says how a reset or clean failed, so the clone
// is damaged: "" where it didn't.
func (c Clone) reset(ctx context.Context) (branch, why string, err error) {
	fix := "should git say the clone itself is broken, remove " + c.Dir + ", and press clones the tap again"
	if _, err := must(ctx, c.r, c.git("fetch", "--prune", "origin"), "git can't fetch the tap, "+c.shown, fix); err != nil {
		return "", "", err
	}
	branch, err = branchOf(ctx, c.r, c.git("ls-remote", "--symref", "origin", "HEAD"), c.shown)
	if err != nil {
		return "", "", err
	}
	why, err = c.resetTo(ctx, branch)
	return branch, why, err
}

// resetTo has the clone's branch, its index and its files be what the tap's
// branch was at the last fetch, and nothing else, ignored files too. why
// says which git failed, and what it said: "" where none did.
func (c Clone) resetTo(ctx context.Context, branch string) (why string, err error) {
	fetched := "refs/remotes/origin/" + branch
	for _, args := range [][]string{
		{"checkout", "--force", "-B", branch, fetched},
		{"reset", "--hard", fetched},
		{"clean", "-ffdx"},
	} {
		res, err := runner.Try(ctx, c.r, c.git(args...), "git can't reset the tap's clone")
		if err != nil {
			return "", err
		}
		if !res.OK() {
			return fmt.Sprintf("git %s failed: %s", strings.Join(args, " "), res.Both()), nil
		}
	}
	return "", nil
}

// wontReset is the clone, cloned afresh, failing to reset as why says.
func (c Clone) wontReset(why string) error {
	return failure.Fail(fmt.Sprintf("the tap's clone, %s, cloned afresh, won't reset: %s", c.Dir, why), "put right what git says, then "+c.removeIt())
}

// removeIt is the fix for a clone that's broken: remove it, so the next run
// clones the tap afresh.
func (c Clone) removeIt() string {
	return "remove " + c.Dir + ", and press clones the tap again"
}

// sameFolder reports whether a and b are one folder, however their paths
// read: git resolves a clone's links as it names its top.
func sameFolder(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
