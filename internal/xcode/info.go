package xcode

import (
	"cmp"
	"context"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// Info is what an .xcarchive's Info.plist says it holds.
type Info struct {
	// App is the app it holds, as its ApplicationProperties say.
	App App
	// Distributions are what Xcode has made of it since, each export and
	// upload.
	Distributions []Distribution
}

// App is an archived app: its path in the archive's Products, its bundle
// identifier, version and build number, and the team and identity it's
// signed with.
type App struct {
	Path, BundleID, Version, Build, Team, SigningIdentity string
}

// Distribution is one of Xcode's distributions of an archive: where it
// went, how that ended and when, and the build number it went up as.
type Distribution struct {
	Destination, State, Date, Build string
}

// ReadInfo reads what the archive at path says it holds, through plutil,
// which reads any form of property list.
func ReadInfo(ctx context.Context, r runner.Runner, path string) (Info, error) {
	v, err := readFile(ctx, r, filepath.Join(path, "Info.plist"), path+" has no Info.plist saying what it holds")
	if err != nil {
		return Info{}, err
	}
	return infoOf(v), nil
}

// Platform is the platform the app at app, an .app bundle, is built for,
// as Xcode records its SDK's in the app's Info.plist: DTPlatformName, as
// iphoneos. A Mac app's Info.plist is in its Contents.
func Platform(ctx context.Context, r runner.Runner, app string) (string, error) {
	plist := filepath.Join(app, "Info.plist")
	if _, err := os.Stat(plist); err != nil {
		plist = filepath.Join(app, "Contents", "Info.plist")
	}
	v, err := readFile(ctx, r, plist, app+" has no Info.plist saying what it's built for")
	if err != nil {
		return "", err
	}
	return text(dict(v)["DTPlatformName"]), nil
}

// readFile reads the property list at plist, through plutil, which reads
// any form of one; why says what a plist plutil can't read means.
func readFile(ctx context.Context, r runner.Runner, plist, why string) (any, error) {
	c := runner.Command{Name: "plutil", Args: []string{"-convert", "xml1", "-o", "-", plist}}
	res, err := runner.Must(ctx, r, c, why)
	if err != nil {
		return nil, err
	}
	v, err := readPlist([]byte(res.Stdout))
	if err != nil {
		return nil, failure.Failf("%s can't be read: %w", plist, err)
	}
	return v, nil
}

// infoOf is the Info a property list read says, what it doesn't say empty.
func infoOf(v any) Info {
	top := dict(v)
	props := dict(top["ApplicationProperties"])
	info := Info{App: App{
		Path:            text(props["ApplicationPath"]),
		BundleID:        text(props["CFBundleIdentifier"]),
		Version:         text(props["CFBundleShortVersionString"]),
		Build:           text(props["CFBundleVersion"]),
		Team:            text(props["Team"]),
		SigningIdentity: text(props["SigningIdentity"]),
	}}
	list, _ := top["Distributions"].([]any)
	for _, item := range list {
		d := dict(item)
		event := dict(d["uploadEvent"])
		info.Distributions = append(info.Distributions, Distribution{
			Destination: text(d["destination"]),
			State:       text(event["state"]),
			Date:        text(event["date"]),
			Build:       text(d["uploadedBuildNumber"]),
		})
	}
	return info
}

// UploadedAt is when Xcode uploaded the archive's build number, as it
// records it in the archive, and whether it has.
func (i Info) UploadedAt(number string) (string, bool) {
	for _, d := range i.Distributions {
		if d.Destination == string(DestinationUpload) && d.State == "success" && d.Build == number {
			return cmp.Or(d.Date, "a time it doesn't say"), true
		}
	}
	return "", false
}

// dict is v as a dict, empty where it's none.
func dict(v any) map[string]any {
	d, _ := v.(map[string]any)
	return d
}

// text is v as a string, "" where it's none.
func text(v any) string {
	s, _ := v.(string)
	return s
}
