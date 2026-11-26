package appstore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/asc"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/xcode"
)

// xcodebuild is xcodebuild run in dir, with press's PATH, Apple's folders
// first.
func xcodebuild(j *job.Job, dir string) xcode.Tool {
	return xcode.Tool{R: j.Runner, PATH: j.Getenv("PATH"), Dir: dir}
}

// What a run reads once, its steps sharing it: the build settings of a
// project's scheme read in a folder, the app a bundle ID names, and the
// client asking App Store Connect, whose token they share.
type (
	settingsKey struct{ dir, project, scheme string }
	appKey      struct{ bundle string }
	clientKey   struct{}
)

// settings are the build settings of the app j's scheme archives, read in
// dir once a run.
func settings(ctx context.Context, j *job.Job, dir string) (map[string]string, error) {
	x := j.Project.Xcode
	return job.Remember(j.Memo, settingsKey{dir, x.Project, x.Scheme}, func() (map[string]string, error) {
		return xcodebuild(j, dir).Settings(ctx, x.Project, x.Scheme)
	})
}

// appID is the App Store Connect ID of the app whose bundle ID is bundle,
// asked for once a run.
func appID(ctx context.Context, j *job.Job, bundle string) (string, error) {
	return job.Remember(j.Memo, appKey{bundle}, func() (string, error) {
		return client(j).App(ctx, bundle)
	})
}

// bundleID is the app's bundle ID, as its settings s give it, refused where
// they give none.
func bundleID(p config.Project, s map[string]string) (string, error) {
	id := s["PRODUCT_BUNDLE_IDENTIFIER"]
	if id == "" {
		return "", failure.Fail(
			fmt.Sprintf("%s's scheme %s sets no PRODUCT_BUNDLE_IDENTIFIER", p.Xcode.Project, p.Xcode.Scheme),
			"set it in the app target's build settings",
		)
	}
	return id, nil
}

// key names a key of p's Xcode table as its .press.toml writes it: schema
// 1's [appstore], or schema 2's [xcode].
func key(p config.Project, name string) string {
	if p.Schema == 1 {
		return "appstore." + name
	}
	return "xcode." + name
}

// client asks App Store Connect for j, with the account's key: one a run,
// so its token serves every step.
func client(j *job.Job) *asc.Client {
	c, _ := job.Remember(j.Memo, clientKey{}, func() (*asc.Client, error) {
		return &asc.Client{Key: j.Account.ASC, HTTP: j.HTTP, Base: j.ASCBase, Fix: j.Machine.Fixes.AppStoreConnect, Now: j.Now}, nil
	})
	return c
}

// archivePath is p's archive in dir: the work folder's dist, or a kept
// release's folder.
func archivePath(dir string, p config.Project) string {
	return filepath.Join(dir, p.Name+".xcarchive")
}

// appIn is where in the archive at archive its app is, as app, its
// Info.plist's ApplicationProperties, says; refused where it says nowhere,
// as in the generic archive Xcode makes where it doesn't install the app.
func appIn(archive string, app xcode.App) (string, error) {
	if app.Path == "" {
		return "", failure.Fail(
			filepath.Base(archive)+" holds no app: its Info.plist has no ApplicationPath",
			"Xcode archives the app only where the app target's SKIP_INSTALL is NO and each framework target's is YES: set them so in their Release build settings",
		)
	}
	return filepath.Join(archive, "Products", app.Path), nil
}

// emptied empties the folder dir, leaving it there.
func emptied(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("empty %s: %w", dir, err)
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("empty %s: %w", dir, err)
		}
	}
	return nil
}
