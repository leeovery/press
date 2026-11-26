// Package gatekeeper is what macOS makes of an app once Apple has notarised
// it: stapling Apple's ticket to it, checking the ticket's there, and
// Gatekeeper's verdict on a quarantined copy, as a browser leaves a
// download.
package gatekeeper

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// Staple staples Apple's ticket to the app at app.
func Staple(ctx context.Context, r runner.Runner, app string) error {
	_, err := runner.Must(ctx, r, runner.Command{Name: "xcrun", Args: []string{"stapler", "staple", app}}, "stapler couldn't staple Apple's ticket to "+app)
	return err
}

// Validate refuses the app at app where it has no valid ticket stapled.
func Validate(ctx context.Context, r runner.Runner, app string) error {
	_, err := runner.Must(ctx, r, runner.Command{Name: "xcrun", Args: []string{"stapler", "validate", app}}, app+" has no valid ticket stapled")
	return err
}

// Quarantine is how a copy is quarantined to be judged: in a folder of its
// own made in Temp, and marked as downloaded At.
type Quarantine struct {
	Temp string
	At   time.Time
}

// Judge refuses the app at app where Gatekeeper doesn't accept a
// quarantined copy of it as notarised by Apple. The copy goes once judged.
func Judge(ctx context.Context, r runner.Runner, app string, q Quarantine) error {
	scratch, err := os.MkdirTemp(q.Temp, "press-gatekeeper-")
	if err != nil {
		return fmt.Errorf("make a folder to judge a copy of %s in: %w", app, err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	copied := filepath.Join(scratch, filepath.Base(app))
	if _, err := runner.Must(ctx, r, runner.Command{Name: "ditto", Args: []string{app, copied}}, "ditto couldn't copy "+app); err != nil {
		return err
	}
	if _, err := runner.Must(ctx, r, runner.Command{Name: "xattr", Args: []string{"-w", "com.apple.quarantine", quarantine(q.At), copied}}, "xattr couldn't quarantine "+copied); err != nil {
		return err
	}
	res, err := runner.Try(ctx, r, runner.Command{Name: "spctl", Args: []string{"-a", "-vvv", "-t", "exec", copied}}, "ask Gatekeeper about "+copied)
	if err != nil {
		return err
	}
	if verdict := res.Both(); !acceptedAsNotarised(verdict) {
		return failure.Failf("Gatekeeper doesn't accept %s, quarantined, as notarised: %s", filepath.Base(app), verdict)
	}
	return nil
}

// quarantine is the quarantine Safari gives what it downloads at, which
// Gatekeeper judges as it would that download.
func quarantine(at time.Time) string {
	return "0081;" + strconv.FormatInt(at.Unix(), 16) + ";Safari;"
}

// acceptedAsNotarised reports whether verdict, what spctl said, accepts what
// it judged as notarised with a Developer ID.
func acceptedAsNotarised(verdict string) bool {
	lines := strings.Split(verdict, "\n")
	accepted := slices.ContainsFunc(lines, func(l string) bool { return strings.HasSuffix(l, ": accepted") })
	return accepted && slices.Contains(lines, "source=Notarized Developer ID")
}
