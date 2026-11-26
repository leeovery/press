package keychain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// trialWait is how long a trial signing may take: longer, and macOS is
// asking on the screen.
const trialWait = 30 * time.Second

// LockedKey is what codesign says where it can't use the signing keychain's
// key: the keychain has locked again, or macOS is asking on the Mac's screen
// to let codesign use the key, as its partition list doesn't let it without
// a dialog.
const LockedKey = "errSecInternalComponent"

// TrySigning signs a copy of TrialProgram, a small binary, in scratch with
// id, within 30 seconds, so a dialog asking to use the key fails a check
// rather than hanging a release.
func (k *Keychain) TrySigning(ctx context.Context, id Identity, scratch string) error {
	trial := filepath.Join(scratch, "true")
	if err := copyProgram(k.TrialProgram, trial); err != nil {
		return err
	}
	defer func() { _ = os.Remove(trial) }()
	c := runner.Command{
		Name:    "codesign",
		Args:    []string{"--force", "--timestamp=none", "--keychain", id.Keychain, "--sign", id.SHA1, trial},
		Timeout: trialWait,
	}
	res := k.r.Run(ctx, c)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("sign a trial copy: %w", err)
	}
	return k.trialFailure(id, res)
}

// trialFailure says what res, a trial signing with id, means went wrong, nil
// where it signed.
func (k *Keychain) trialFailure(id Identity, res runner.Result) error {
	switch said := res.Both(); {
	case res.OK():
		return nil
	case res.Code == runner.CodeTimedOut:
		return failure.Fail(
			fmt.Sprintf("codesign didn't sign a trial copy with %s within %d seconds: macOS is likely asking on the Mac's screen to let codesign use the signing keychain's key", id.Name, int(trialWait.Seconds())),
			failure.JoinFixes("security set-key-partition-list lets it, with no dialog", k.Fix),
		)
	case strings.Contains(said, LockedKey):
		return failure.Fail(
			fmt.Sprintf("codesign can't use the %s key in the signing keychain (%s): its partition list likely doesn't let codesign use it with no dialog, which a session over SSH can't show", id.Name, LockedKey),
			failure.JoinFixes("security set-key-partition-list lets it", k.Fix),
		)
	case said != "":
		return failure.Fail(fmt.Sprintf("codesign can't sign with %s: %s", id.Name, said), k.Fix)
	}
	return failure.Fail(fmt.Sprintf("codesign can't sign with %s: it exited %d", id.Name, res.Code), k.Fix)
}

// copyProgram copies the program at src to dst, runnable: its bytes alone,
// as /usr/bin's flags don't copy.
func copyProgram(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("copy %s for a trial signing: %w", src, err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		return fmt.Errorf("copy %s for a trial signing: %w", src, err)
	}
	return nil
}
