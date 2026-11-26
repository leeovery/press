// Package xcode is press's xcodebuild: Xcode's version, a project's schemes
// and build settings, archiving and exporting, each run with Apple's folders
// first on its PATH; the ExportOptions an export reads; and what an
// archive's Info.plist says it holds.
package xcode

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// cloudSigning is what xcodebuild says where Xcode's cloud signing can't make
// the distribution certificate.
const cloudSigning = "Cloud signing permission error"

// cloudSigningFix is how the App Store Connect key lets cloud signing make
// it.
const cloudSigningFix = "Xcode's cloud signing makes the distribution certificate, which needs the App Store Connect key to have Admin access: App Manager isn't enough"

// numberUsed are what Apple says, through xcodebuild, in each of its
// wordings, refusing an upload of a build number it has already: ITMS-4238
// and ITMS-90189, ITMS-90062, and the content delivery's 409 since Xcode 15.
var numberUsed = []string{
	"Redundant Binary Upload",
	"must contain a higher version",
	"already been used",
	"must be higher than the previously uploaded",
}

// knownFailure is a failure xcodebuild says, by what it says, and how to put
// it right.
type knownFailure struct{ says, fix string }

// applicationType is the product type of an app target, as its build
// settings name it.
const applicationType = "com.apple.product-type.application"

// AppleFolders are where Apple's own tools are, first on xcodebuild's PATH:
// with Homebrew's rsync found first, an export fails, "Copy failed".
func AppleFolders() []string { return []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"} }

// Path is path, a PATH's value, with Apple's folders first, and the rest
// after them as they were.
func Path(path string) string {
	apple := AppleFolders()
	folders := slices.Clone(apple)
	for _, dir := range filepath.SplitList(path) {
		if dir != "" && !slices.Contains(apple, dir) {
			folders = append(folders, dir)
		}
	}
	return strings.Join(folders, string(filepath.ListSeparator))
}

// IsApples reports whether the program at path is in one of Apple's
// folders.
func IsApples(path string) bool { return slices.Contains(AppleFolders(), filepath.Dir(path)) }

// Env is the environment xcodebuild runs with: press's, its PATH, path,
// with Apple's folders first.
func Env(path string) []string { return []string{"PATH=" + Path(path)} }

// Tool runs xcodebuild in Dir, with Apple's folders first on the PATH.
type Tool struct {
	R runner.Runner
	// PATH is press's PATH, which xcodebuild runs with, Apple's folders put
	// first.
	PATH string
	// Dir is where it runs: the checkout or the worktree a project is in.
	Dir string
}

// command is xcodebuild run with args.
func (x Tool) command(args ...string) runner.Command {
	return runner.Command{Name: "xcodebuild", Args: args, Dir: x.Dir, Env: Env(x.PATH)}
}

// must runs c, failing with why and what xcodebuild said where it fails,
// the fix the cloud signing's where that's what failed, or the fix of a
// failure known that it says, else fix.
func (x Tool) must(ctx context.Context, c runner.Command, why, fix string, known ...knownFailure) (runner.Result, error) {
	res := x.R.Run(ctx, c)
	if err := ctx.Err(); err != nil {
		return res, fmt.Errorf("%s: %w", why, err)
	}
	if res.OK() {
		return res, nil
	}
	said := res.Both()
	for _, k := range append([]knownFailure{{cloudSigning, cloudSigningFix}}, known...) {
		if strings.Contains(said, k.says) {
			fix = k.fix
			break
		}
	}
	if said == "" {
		said = fmt.Sprintf("it exited %d", res.Code)
	}
	return res, failure.Fail(why+": "+said, fix)
}

// Version is what xcodebuild -version says, a line each: refused where only
// the Command Line Tools are installed, which can't archive.
func (x Tool) Version(ctx context.Context) ([]string, error) {
	res, err := x.must(ctx, x.command("-version"), "xcodebuild can't run",
		"an App Store build needs Xcode, not only the Command Line Tools: install it, then sudo xcode-select -s /Applications/Xcode.app")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(res.Stdout), "\n"), nil
}

// listing is what xcodebuild -list -json says of a project.
type listing struct {
	Project struct {
		Schemes []string `json:"schemes"`
	} `json:"project"`
}

// Schemes are the project's schemes.
func (x Tool) Schemes(ctx context.Context, project string) ([]string, error) {
	res, err := x.must(ctx, x.command("-list", "-json", "-project", project), "xcodebuild can't list "+project+"'s schemes", "")
	if err != nil {
		return nil, err
	}
	var l listing
	if err := json.Unmarshal([]byte(res.Stdout), &l); err != nil {
		return nil, failure.Failf("xcodebuild's list of %s's schemes can't be read: %w", project, err)
	}
	return l.Project.Schemes, nil
}

// target is a target's build settings, as xcodebuild -showBuildSettings
// -json lists them.
type target struct {
	BuildSettings map[string]string `json:"buildSettings"`
}

// Settings are the Release build settings of the one app the project's
// scheme builds, refused where it builds none or more than one.
func (x Tool) Settings(ctx context.Context, project, scheme string) (map[string]string, error) {
	c := x.command("-showBuildSettings", "-json", "-project", project, "-scheme", scheme, "-configuration", "Release")
	res, err := x.must(ctx, c, "xcodebuild can't read the build settings of "+project+"'s scheme "+scheme, "")
	if err != nil {
		return nil, err
	}
	var targets []target
	if err := json.Unmarshal([]byte(res.Stdout), &targets); err != nil {
		return nil, failure.Failf("xcodebuild's build settings of %s's scheme %s can't be read: %w", project, scheme, err)
	}
	var apps []map[string]string
	for _, t := range targets {
		if t.BuildSettings["PRODUCT_TYPE"] == applicationType {
			apps = append(apps, t.BuildSettings)
		}
	}
	if len(apps) != 1 {
		return nil, failure.Fail(fmt.Sprintf("%s's scheme %s builds %d apps, and press archives one", project, scheme, len(apps)), "name a scheme that builds one app in .press.toml")
	}
	return apps[0], nil
}
