// Package appstore is the App Store steps: checking Xcode, the project and
// App Store Connect, archiving and exporting, keeping, and uploading to
// TestFlight, then waiting on Apple's processing.
package appstore

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/xcode"
)

// CheckMac is the check items of the Mac an App Store build needs: Xcode,
// not the Command Line Tools alone, with Apple's tools first on its PATH;
// the App Store Connect key, signing in; the project in the checkout,
// where the worktree's files are, its scheme and its team; and the signing
// keychain, unlocked, its Apple Development identity signing a scratch copy
// of a small binary, asking nothing.
func CheckMac(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	x := xcodebuild(j, j.Repo.Root)
	xcodeSays, err := x.Version(ctx)
	if err != nil {
		return nil, err
	}
	rsync, err := checkRsync(j)
	if err != nil {
		return nil, err
	}
	if _, err := client(j).Token(j.Now()); err != nil {
		return nil, err
	}
	s, err := checkProject(ctx, j, x)
	if err != nil {
		return nil, err
	}
	if err := j.Keychain.Unlock(ctx); err != nil {
		return nil, err
	}
	id, err := j.Keychain.One(ctx, j.Account.Development, j.Account.Team)
	if err != nil {
		return nil, err
	}
	if err := trySigning(ctx, j, id); err != nil {
		return nil, err
	}
	bundle, err := bundleID(j.Project, s)
	if err != nil {
		return nil, err
	}
	if _, err := appID(ctx, j, bundle); err != nil {
		return nil, err
	}
	return []job.Finding{
		{Label: "Xcode", Text: strings.Join(xcodeSays, ", ")},
		{Label: "Apple's tools", Text: "first on xcodebuild's PATH: rsync is " + rsync},
		{Label: "App Store key", Text: j.Account.ASC.KeyID + " signs in to App Store Connect"},
		{Label: "signing keychain", Text: "opens, first on the search list"},
		{Label: "signing", Text: id.Name + " signs from it, asking nothing"},
	}, nil
}

// checkRsync is the rsync xcodebuild finds, refused where it isn't Apple's:
// an export with another fails, "Copy failed".
func checkRsync(j *job.Job) (string, error) {
	at, found := j.Finder.Find("rsync", xcode.Path(j.Getenv("PATH")))
	if found && xcode.IsApples(at) {
		return at, nil
	}
	if !found {
		at = "nowhere"
	}
	return "", failure.Fail(fmt.Sprintf(`xcodebuild would find rsync %s, not Apple's, and an export with another fails, "Copy failed"`, at), "")
}

// checkProject refuses the checkout's project where it isn't there, has no
// scheme .press.toml names, or signs for another team than the account's;
// else it's the build settings of the app its scheme archives.
func checkProject(ctx context.Context, j *job.Job, x xcode.Tool) (map[string]string, error) {
	p := j.Project
	project, scheme := p.Xcode.Project, p.Xcode.Scheme
	if info, err := os.Stat(filepath.Join(j.Repo.Root, project)); err != nil || !info.IsDir() {
		return nil, failure.Fail(
			fmt.Sprintf("%s has no %s, which .press.toml's %s names", j.Repo.Root, project, key(p, "project")),
			"name the repository's Xcode project there, as App.xcodeproj",
		)
	}
	schemes, err := x.Schemes(ctx, project)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(schemes, scheme) {
		return nil, failure.Fail(
			fmt.Sprintf("%s has no scheme %s, which .press.toml's %s names: it has %s", project, scheme, key(p, "scheme"), cmp.Or(strings.Join(schemes, ", "), "none")),
			"name one of its schemes there",
		)
	}
	s, err := settings(ctx, j, j.Repo.Root)
	if err != nil {
		return nil, err
	}
	if team := s["DEVELOPMENT_TEAM"]; team != j.Account.Team {
		return nil, failure.Fail(
			fmt.Sprintf("%s signs for team %s, not %s, as account.toml's apple.team says", project, cmp.Or(team, "none"), j.Account.Team),
			"set DEVELOPMENT_TEAM in its build settings",
		)
	}
	return s, nil
}

// trySigning signs a scratch copy of a small binary with id, from the
// signing keychain, as Xcode archives with it before the export's cloud
// signing: over SSH, only that keychain's copy of its key can be used.
func trySigning(ctx context.Context, j *job.Job, id keychain.Identity) error {
	scratch, err := os.MkdirTemp(j.Temp, "press-check-")
	if err != nil {
		return fmt.Errorf("make a folder for a trial signing: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	return j.Keychain.TrySigning(ctx, id, scratch)
}

// CheckApp is the check items of the project: its app, as App Store Connect
// knows it by its bundle ID, and the version a build would have, the
// project's own where none is given.
func CheckApp(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	s, err := settings(ctx, j, j.Repo.Root)
	if err != nil {
		return nil, err
	}
	bundle, err := bundleID(j.Project, s)
	if err != nil {
		return nil, err
	}
	app, err := appID(ctx, j, bundle)
	if err != nil {
		return nil, err
	}
	release := j.Version
	if release == "" {
		own, err := marketingVersion("check", j.Project, s)
		if err != nil {
			return nil, err
		}
		release = own + ", the project's own: a test build, with no tag"
	}
	return []job.Finding{
		{Label: "app", Text: fmt.Sprintf("%s, team %s, app %s in App Store Connect", bundle, j.Account.Team, app)},
		{Label: "version", Text: release},
	}, nil
}
