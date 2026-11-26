// Package bundle reads app bundles: their Info.plist values, through plutil,
// and the checks that an app is the one .press.toml names, at the version
// built.
package bundle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/version"
)

// IsBundle reports whether path is a bundle: a folder with an Info.plist in
// its Contents.
func IsBundle(path string) bool {
	info, err := os.Stat(InfoPlist(path))
	return err == nil && info.Mode().IsRegular()
}

// InfoPlist is the Info.plist of the bundle at path.
func InfoPlist(path string) string { return filepath.Join(path, "Contents", "Info.plist") }

// Value is the value of key in the property list at plist, refused where it
// has none.
func Value(ctx context.Context, r runner.Runner, plist, key string) (string, error) {
	res, err := runner.Must(ctx, r, runner.Command{Name: "plutil", Args: []string{"-extract", key, "raw", "-o", "-", plist}}, plist+" has no "+key)
	return strings.TrimSpace(res.Stdout), err
}

// CheckIdentifier refuses the app at app where its Info.plist names it other
// than want.
func CheckIdentifier(ctx context.Context, r runner.Runner, app, want string) error {
	got, err := Value(ctx, r, InfoPlist(app), "CFBundleIdentifier")
	if err != nil {
		return err
	}
	if got != want {
		return failure.Failf("%s's Info.plist names it %s, not %s, as .press.toml says", app, got, want)
	}
	return nil
}

// CheckVersion refuses the app at app where its CFBundleShortVersionString
// isn't v without its pre-release suffix, which no app carries.
func CheckVersion(ctx context.Context, r runner.Runner, app, v string) error {
	got, err := Value(ctx, r, InfoPlist(app), "CFBundleShortVersionString")
	if err != nil {
		return err
	}
	if want := version.Plain(v); got != want {
		return failure.Fail(fmt.Sprintf("%s's CFBundleShortVersionString is %s, not %s: an app carries its version without a pre-release suffix", app, got, want), "")
	}
	return nil
}
