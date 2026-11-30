package xcode_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
	"github.com/leeovery/press/internal/xcode"
)

const repo = "/Users/someone/Code/ferry"

var key = config.ASCKey{KeyID: "KEY1234567", Issuer: "00000000-0000-0000-0000-000000000000", Path: "/Users/someone/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8"}

// auth are xcodebuild's arguments signing in with key.
var auth = []string{
	"-allowProvisioningUpdates",
	"-authenticationKeyPath", "/Users/someone/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8",
	"-authenticationKeyID", "KEY1234567",
	"-authenticationKeyIssuerID", "00000000-0000-0000-0000-000000000000",
}

func xcodebuild(args ...string) []string { return append([]string{"xcodebuild"}, args...) }

func TestExport_Options(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		o    xcode.Options
		want string
	}{
		{
			name: "an .ipa for internal testing",
			o:    xcode.Options{Team: "ABCDE12345", InternalOnly: true, Destination: xcode.DestinationExport},
			want: `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>destination</key>
	<string>export</string>
	<key>manageAppVersionAndBuildNumber</key>
	<false/>
	<key>method</key>
	<string>app-store-connect</string>
	<key>signingStyle</key>
	<string>automatic</string>
	<key>teamID</key>
	<string>ABCDE12345</string>
	<key>testFlightInternalTestingOnly</key>
	<true/>
	<key>uploadSymbols</key>
	<true/>
</dict>
</plist>
`,
		},
		{
			name: "an upload any tester can have",
			o:    xcode.Options{Team: "ABCDE12345", Destination: xcode.DestinationUpload},
			want: `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>destination</key>
	<string>upload</string>
	<key>manageAppVersionAndBuildNumber</key>
	<false/>
	<key>method</key>
	<string>app-store-connect</string>
	<key>signingStyle</key>
	<string>automatic</string>
	<key>teamID</key>
	<string>ABCDE12345</string>
	<key>testFlightInternalTestingOnly</key>
	<false/>
	<key>uploadSymbols</key>
	<true/>
</dict>
</plist>
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := string(tt.o.Plist()); got != tt.want {
				t.Errorf("Options%+v.Plist() =\n%s\nwant\n%s", tt.o, got, tt.want)
			}
		})
	}
}

func TestExport_OptionsAreSaidAsThePlistHasThem(t *testing.T) {
	t.Parallel()
	o := xcode.Options{Team: "ABCDE12345", InternalOnly: true, Destination: xcode.DestinationUpload}

	want := "destination upload, manageAppVersionAndBuildNumber false, method app-store-connect, signingStyle automatic, teamID ABCDE12345, testFlightInternalTestingOnly true, uploadSymbols true"
	if got := o.String(); got != want {
		t.Errorf("Options.String() = %q, want %q", got, want)
	}
}

func TestExport_ApplesToolsComeFirstOnXcodebuildsPath(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv: xcodebuild(append([]string{"-exportArchive", "-archivePath", "Ferry.xcarchive", "-exportOptionsPlist", "options.plist", "-exportPath", "out"}, auth...)...),
	})
	x := xcode.Tool{R: f, PATH: "/opt/homebrew/bin:/usr/bin:/Users/someone/bin::/bin", Dir: repo}

	if err := x.Export(t.Context(), xcode.ExportArgs{Archive: "Ferry.xcarchive", Options: "options.plist", Out: "out", Key: key}); err != nil {
		t.Fatalf("Export() error = %v", err)
	}

	c := f.Ran()[0]
	if want := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/Users/someone/bin"}; !slices.Equal(c.Env, want) || c.CleanEnv || c.Dir != repo {
		t.Errorf("Export() ran in %s with %q, clean %v, want %s with %q added", c.Dir, c.Env, c.CleanEnv, repo, want)
	}
}

func TestIsApples_OnlyApplesFolders(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path string
		want bool
	}{
		{"/usr/bin/rsync", true},
		{"/bin/rsync", true},
		{"/usr/sbin/rsync", true},
		{"/sbin/rsync", true},
		{"/opt/homebrew/bin/rsync", false},
		{"/usr/local/bin/rsync", false},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			if got := xcode.IsApples(tt.path); got != tt.want {
				t.Errorf("IsApples(%s) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestExport_ArchiveAndExportSignWithTheKeyAndMayUpdateProfiles(t *testing.T) {
	t.Parallel()
	archive := xcodebuild(append([]string{
		"archive",
		"-project", "Ferry.xcodeproj",
		"-scheme", "Ferry",
		"-configuration", "Release",
		"-destination", "generic/platform=iOS",
		"-archivePath", "/cache/Ferry/work/dist/Ferry.xcarchive",
		"-derivedDataPath", "/cache/Ferry/work/derived",
		"-clonedSourcePackagesDirPath", "/cache/Ferry/packages",
		"MARKETING_VERSION=1.2.3",
		"CURRENT_PROJECT_VERSION=2611260930",
		"OTHER_CODE_SIGN_FLAGS=$(inherited) --keychain '/Users/someone/Library/Keychains/a signing.keychain-db'",
	}, append(auth, "-quiet")...)...)
	export := xcodebuild(append([]string{"-exportArchive", "-archivePath", "/cache/Ferry/work/dist/Ferry.xcarchive", "-exportOptionsPlist", "/tmp/options.plist", "-exportPath", "/tmp/out"}, auth...)...)
	f := runnertest.New(t, runnertest.Answer{Argv: archive}, runnertest.Answer{Argv: export})
	x := xcode.Tool{R: f, PATH: "/usr/bin:/bin", Dir: repo}

	err := x.Archive(t.Context(), xcode.ArchiveArgs{
		Project: "Ferry.xcodeproj", Scheme: "Ferry",
		Path:        "/cache/Ferry/work/dist/Ferry.xcarchive",
		DerivedData: "/cache/Ferry/work/derived", Packages: "/cache/Ferry/packages",
		Version: "1.2.3", Build: "2611260930",
		Keychain: "/Users/someone/Library/Keychains/a signing.keychain-db",
		Key:      key,
	})
	if err != nil {
		t.Fatalf("Archive() error = %v", err)
	}
	if err := x.Export(t.Context(), xcode.ExportArgs{Archive: "/cache/Ferry/work/dist/Ferry.xcarchive", Options: "/tmp/options.plist", Out: "/tmp/out", Key: key}); err != nil {
		t.Fatalf("Export() error = %v", err)
	}

	if !f.Ran()[0].Stream {
		t.Error("Archive() didn't stream what xcodebuild says to the log")
	}
}

func TestTool_AFailureSaysWhatXcodebuildSaid(t *testing.T) {
	t.Parallel()
	exportArgv := xcodebuild(append([]string{"-exportArchive", "-archivePath", "Ferry.xcarchive", "-exportOptionsPlist", "options.plist", "-exportPath", "out"}, auth...)...)
	const (
		why    = "uploading Ferry 1.2.3, build 2611260930 failed: "
		again  = "press testflight 1.2.3, run again, finishes it"
		reused = "press run prepare 1.2.3 archives it again under a new build number"
	)
	tests := []struct {
		name    string
		said    string
		wantFix string
	}{
		{
			name:    "an upload that didn't finish",
			said:    "error: exportArchive: The network connection was lost.",
			wantFix: again,
		},
		{
			name:    "cloud signing without Admin access",
			said:    "error: exportArchive: Cloud signing permission error",
			wantFix: "Xcode's cloud signing makes the distribution certificate, which needs the App Store Connect key to have Admin access: App Manager isn't enough",
		},
		{
			name:    "ITMS-4238, a build number Apple has already",
			said:    "error: exportArchive: ERROR ITMS-4238: \"Redundant Binary Upload. You've already uploaded a build with build number '2611260930' for version number '1.2.3'. Make sure you increment the build number string in your Info.plist and try again.\"",
			wantFix: reused,
		},
		{
			name:    "ITMS-90189, a build number Apple has already",
			said:    "error: exportArchive: ERROR ITMS-90189: \"Redundant Binary Upload. There already exists a binary upload with build version '2611260930' for train '1.2.3'\"",
			wantFix: reused,
		},
		{
			name:    "ITMS-90062, a build number not above Apple's last",
			said:    "error: exportArchive: ERROR ITMS-90062: \"This bundle is invalid. The value for key CFBundleVersion [2611260930] in the Info.plist file must contain a higher version than that of the previously uploaded version [2611260930].\"",
			wantFix: reused,
		},
		{
			name:    "the content delivery's 409, a value used already",
			said:    "error: exportArchive: The provided entity includes an attribute with a value that has already been used (-19232)",
			wantFix: reused,
		},
		{
			name:    "the content delivery's 409, a bundle version not above the last",
			said:    "error: exportArchive: The bundle version must be higher than the previously uploaded version: '2611260930'. (ID: 00000000-0000-0000-0000-000000000000)",
			wantFix: reused,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := runnertest.New(t, runnertest.Answer{Argv: exportArgv, Result: runner.Result{Code: 70, Stderr: tt.said}})
			x := xcode.Tool{R: f, PATH: "/usr/bin", Dir: repo}

			err := x.Export(t.Context(), xcode.ExportArgs{
				Archive: "Ferry.xcarchive", Options: "options.plist", Out: "out", Key: key,
				Why: "uploading Ferry 1.2.3, build 2611260930 failed", Fix: again, Reused: reused,
			})

			refusedWith(t, err, why+tt.said, tt.wantFix)
		})
	}
}

func TestVersion_SaysEachLine(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{Argv: xcodebuild("-version"), Result: runner.Result{Stdout: "Xcode 26.1\nBuild version 17B55\n"}})

	got, err := xcode.Tool{R: f, PATH: "/usr/bin"}.Version(t.Context())

	if want := []string{"Xcode 26.1", "Build version 17B55"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Version() = %q, %v, want %q", got, err, want)
	}
}

func TestSettings_TheOneAppTheSchemeBuilds(t *testing.T) {
	t.Parallel()
	argv := xcodebuild("-showBuildSettings", "-json", "-project", "Ferry.xcodeproj", "-scheme", "Ferry", "-configuration", "Release")
	f := runnertest.New(t, runnertest.Answer{Argv: argv, Result: runner.Result{Stdout: `[
  {"action": "build", "target": "FerryTests", "buildSettings": {"PRODUCT_TYPE": "com.apple.product-type.bundle.unit-test", "PRODUCT_BUNDLE_IDENTIFIER": "com.example.ferry.tests"}},
  {"action": "build", "target": "Ferry", "buildSettings": {"PRODUCT_TYPE": "com.apple.product-type.application", "PRODUCT_BUNDLE_IDENTIFIER": "com.example.ferry", "DEVELOPMENT_TEAM": "ABCDE12345"}}
]`}})

	got, err := xcode.Tool{R: f, PATH: "/usr/bin", Dir: repo}.Settings(t.Context(), "Ferry.xcodeproj", "Ferry")

	if err != nil || got["PRODUCT_BUNDLE_IDENTIFIER"] != "com.example.ferry" || got["DEVELOPMENT_TEAM"] != "ABCDE12345" {
		t.Errorf("Settings() = %v, %v, want the app's, com.example.ferry of ABCDE12345", got, err)
	}
}

func TestSettings_RefusesASchemeBuildingOtherThanOneApp(t *testing.T) {
	t.Parallel()
	argv := xcodebuild("-showBuildSettings", "-json", "-project", "Ferry.xcodeproj", "-scheme", "Ferry", "-configuration", "Release")
	app := `{"target": "Ferry", "buildSettings": {"PRODUCT_TYPE": "com.apple.product-type.application"}}`
	f := runnertest.New(t, runnertest.Answer{Argv: argv, Result: runner.Result{Stdout: "[" + app + "," + app + "]"}})

	_, err := xcode.Tool{R: f, PATH: "/usr/bin", Dir: repo}.Settings(t.Context(), "Ferry.xcodeproj", "Ferry")

	refusedWith(t, err, "Ferry.xcodeproj's scheme Ferry builds 2 apps, and press archives one", "name a scheme that builds one app in .press.toml")
}

func TestSchemes_AreTheProjectsList(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   xcodebuild("-list", "-json", "-project", "Ferry.xcodeproj"),
		Result: runner.Result{Stdout: `{"project": {"configurations": ["Debug", "Release"], "name": "Ferry", "schemes": ["Ferry", "FerryUITests"], "targets": ["Ferry"]}}`},
	})

	got, err := xcode.Tool{R: f, PATH: "/usr/bin", Dir: repo}.Schemes(t.Context(), "Ferry.xcodeproj")

	if want := []string{"Ferry", "FerryUITests"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Schemes() = %q, %v, want %q", got, err, want)
	}
}

func refusedWith(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}
