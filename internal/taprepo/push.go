package taprepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// tries is how many times a push is tried in all, each from the tap's fresh
// tip, while the tap moves on as press pushes.
const tries = 5

// Change is a file a push writes whole into the tap.
type Change struct {
	// Path is the file's path in the tap.
	Path string
	// Message is the commit's message.
	Message string
	// Make makes the file from the tap as a try finds it, freshly reset to
	// the tap's tip: each try's own, as the tap may have moved on.
	Make func(tap Tree) (File, error)
}

// File is what a try writes: Text, the file whole; or, where Leave, nothing,
// the tap left as it is, as a later release holds it.
type File struct {
	Text  string
	Leave bool
}

// Tree is the clone's files as a try finds them.
type Tree struct{ dir string }

// Read is the file at path in the tap, and whether it holds one. A path
// through a symbolic link is refused.
func (t Tree) Read(path string) (text string, found bool, err error) {
	full, err := within(t.dir, path, "read")
	if err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(full)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the tap's %s: %w", path, err)
	}
	return string(data), true, nil
}

// within is the file at path, relative, in the clone dir, which press is
// doing to, as read or write, refusing a path through a symbolic link the
// tap holds, as a file or a folder: press would write where it leads,
// outside the clone, and git stage the link as it was, so the tap would
// seem to hold the file already.
func within(dir, path, doing string) (string, error) {
	full := dir
	for part := range strings.SplitSeq(path, "/") {
		full = filepath.Join(full, part)
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			return filepath.Join(dir, path), nil
		}
		if err != nil {
			return "", fmt.Errorf("%s the tap's %s: %w", doing, path, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", linked(dir, path, full, doing)
		}
	}
	return full, nil
}

// linked refuses path, in the clone dir, which press is doing to, as link,
// a symbolic link, is the file or one of its folders.
func linked(dir, path, link, doing string) error {
	rel, err := filepath.Rel(dir, link)
	if err != nil {
		return fmt.Errorf("%s the tap's %s: %w", doing, path, err)
	}
	if rel == path {
		return failure.Fail("the tap's "+path+" is a symbolic link, and press reads and writes a tap's files as themselves, never through one",
			"replace the link in the tap with the file itself")
	}
	return failure.Fail("the tap's "+path+" is in "+rel+", a symbolic link, and press reads and writes a tap's files as themselves, never through one",
		"replace the link in the tap with the folder itself")
}

// Outcome is what a push, or a dry run of one, came to. Its zero is none
// yet: a try's file staged, its commit to come.
type Outcome int

// The outcomes of a push, and of a dry run of one.
const (
	outcomeStaged Outcome = iota
	// OutcomePushed is the file committed and pushed.
	OutcomePushed
	// OutcomeHeld is the tap holding the file already: nothing to commit.
	OutcomeHeld
	// OutcomeLeft is the tap left as it is, as the change's Make said.
	OutcomeLeft
	// OutcomeShown is a dry run's diff given, nothing committed or pushed.
	OutcomeShown
)

// String is the outcome in a word.
func (o Outcome) String() string {
	switch o {
	case outcomeStaged:
		return "staged"
	case OutcomePushed:
		return "pushed"
	case OutcomeHeld:
		return "held"
	case OutcomeLeft:
		return "left"
	case OutcomeShown:
		return "shown"
	}
	return fmt.Sprintf("Outcome(%d)", int(o))
}

// Push writes ch's file whole into the tap, from the clone readied afresh,
// and commits and pushes it to the tap's default branch. A push the tap
// rejects, as it moved on meanwhile, is redone from its fresh tip, the
// file made again, up to tries times in all, a second or two apart; never
// merged or rebased. Any other failure fails at once. The clone must be
// held.
func (c Clone) Push(ctx context.Context, ch Change) (Outcome, error) {
	for try := 1; ; try++ {
		branch, done, err := c.stage(ctx, ch)
		if err != nil || done != outcomeStaged {
			return done, err
		}
		if _, err := c.remote().must(ctx, c.git("commit", "-m", ch.Message), "git can't commit to the tap's clone", ""); err != nil {
			return outcomeStaged, err
		}
		behind, err := c.push(ctx, branch)
		switch {
		case err != nil:
			return outcomeStaged, err
		case !behind:
			return OutcomePushed, nil
		case try == tries:
			return outcomeStaged, failure.Failf("the tap, %s, moved on each of the %d times press pushed %s to it", c.shown, tries, ch.Path)
		}
		if err := wait(ctx, pause()); err != nil {
			return outcomeStaged, err
		}
	}
}

// Diff is what pushing ch would change in the tap, as git diff --cached
// shows it, the clone reset after it, with nothing committed or pushed;
// none where the tap is left, or holds the file already. The clone must be
// held.
func (c Clone) Diff(ctx context.Context, ch Change) (string, Outcome, error) {
	branch, done, err := c.stage(ctx, ch)
	if err != nil || done != outcomeStaged {
		return "", done, err
	}
	res, err := c.remote().must(ctx, c.git("diff", "--cached", "--no-ext-diff", "--no-textconv", "--no-color"), "git can't show what would change in the tap", "")
	if err != nil {
		return "", outcomeStaged, err
	}
	why, err := c.resetTo(ctx, branch)
	if err == nil && why != "" {
		err = failure.Fail("the tap's clone, "+c.Dir+", won't reset: "+why, c.removeIt())
	}
	return res.Stdout, OutcomeShown, err
}

// stage readies the clone, makes ch's file from it and stages it, giving
// the tap's default branch. done says where the try ends there: the tap
// left, or holding the file already; else the file is staged.
func (c Clone) stage(ctx context.Context, ch Change) (branch string, done Outcome, err error) {
	branch, err = c.ready(ctx)
	if err != nil {
		return "", outcomeStaged, err
	}
	f, err := ch.Make(Tree{dir: c.Dir})
	switch {
	case err != nil:
		return "", outcomeStaged, err
	case f.Leave:
		return branch, OutcomeLeft, nil
	}
	if err := c.write(ch.Path, f.Text); err != nil {
		return "", outcomeStaged, err
	}
	if _, err := c.remote().must(ctx, c.git("add", "--", ch.Path), "git can't stage the tap's "+ch.Path, ""); err != nil {
		return "", outcomeStaged, err
	}
	why := "git can't compare the tap's " + ch.Path + " with what it holds"
	res, err := runner.Try(ctx, c.r, c.git("diff", "--cached", "--quiet"), why)
	switch {
	case err != nil:
		return "", outcomeStaged, err
	case res.Code == 0:
		return branch, OutcomeHeld, nil
	case res.Code == 1:
		return branch, outcomeStaged, nil
	}
	return "", outcomeStaged, c.remote().failed(why, "", res)
}

// write writes text, whole, as the file at path in the clone, never
// through a symbolic link.
func (c Clone) write(path, text string) error {
	full, err := within(c.Dir, path, "write")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("write the tap's %s: %w", path, err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		return fmt.Errorf("write the tap's %s: %w", path, err)
	}
	return nil
}

// rejectedBehind is git push --porcelain's line of a ref the remote
// rejected as behind its tip: no fast-forward, or one press hadn't fetched.
var rejectedBehind = regexp.MustCompile(`(?m)^!\t[^\t]*\t\[rejected\] \((non-fast-forward|fetch first)\)$`)

// push pushes HEAD to the tap's branch, reporting whether the tap rejected
// it as behind its tip. Any other failure fails.
func (c Clone) push(ctx context.Context, branch string) (behind bool, err error) {
	why := "git can't push to the tap, " + c.shown
	res, err := runner.Try(ctx, c.r, c.git("push", "--porcelain", "origin", "HEAD:refs/heads/"+branch), why)
	switch {
	case err != nil:
		return false, err
	case res.OK():
		return false, nil
	case rejectedBehind.MatchString(res.Stdout):
		return true, nil
	}
	return false, c.remote().failed(why, "", res)
}

// pause is how long a push waits before it's tried again: a second or two,
// at random, so two Macs pushing at once fall out of step.
func pause() time.Duration { return time.Second + rand.N(time.Second) }

// wait waits d, or until ctx ends.
func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("wait to push to the tap again: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}
