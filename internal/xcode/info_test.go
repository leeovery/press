package xcode_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
	"github.com/leeovery/press/internal/xcode"
)

// archived is an archive's Info.plist as plutil -convert xml1 writes it,
// once Xcode has uploaded its build 2611260930 and failed to upload 2611260900.
const archived = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>ApplicationProperties</key>
	<dict>
		<key>ApplicationPath</key>
		<string>Applications/Ferry.app</string>
		<key>Architectures</key>
		<array>
			<string>arm64</string>
		</array>
		<key>CFBundleIdentifier</key>
		<string>com.example.ferry</string>
		<key>CFBundleShortVersionString</key>
		<string>1.2.3</string>
		<key>CFBundleVersion</key>
		<string>2611260930</string>
		<key>SigningIdentity</key>
		<string>Apple Development: Someone (FGHIJ67890)</string>
		<key>Team</key>
		<string>ABCDE12345</string>
	</dict>
	<key>ArchiveVersion</key>
	<integer>2</integer>
	<key>CreationDate</key>
	<date>2026-11-26T09:30:00Z</date>
	<key>Distributions</key>
	<array>
		<dict>
			<key>destination</key>
			<string>upload</string>
			<key>uploadEvent</key>
			<dict>
				<key>date</key>
				<date>2026-11-26T08:00:00Z</date>
				<key>state</key>
				<string>failure</string>
			</dict>
			<key>uploadedBuildNumber</key>
			<string>2611260900</string>
		</dict>
		<dict>
			<key>destination</key>
			<string>export</string>
		</dict>
		<dict>
			<key>destination</key>
			<string>upload</string>
			<key>uploadEvent</key>
			<dict>
				<key>date</key>
				<date>2026-11-26T09:45:00Z</date>
				<key>state</key>
				<string>success</string>
			</dict>
			<key>uploadedBuildNumber</key>
			<string>2611260930</string>
		</dict>
	</array>
	<key>Name</key>
	<string>Ferry</string>
	<key>SchemeName</key>
	<string>Ferry</string>
	<key>Valid</key>
	<true/>
</dict>
</plist>
`

func readInfo(t *testing.T, plist string) xcode.Info {
	t.Helper()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"plutil", "-convert", "xml1", "-o", "-", "/kept/Ferry.xcarchive/Info.plist"},
		Result: runner.Result{Stdout: plist},
	})
	info, err := xcode.ReadInfo(t.Context(), f, "/kept/Ferry.xcarchive")
	if err != nil {
		t.Fatalf("ReadInfo() error = %v", err)
	}
	return info
}

func TestReadInfo_TheAppAndItsDistributions(t *testing.T) {
	t.Parallel()

	got := readInfo(t, archived)

	want := xcode.Info{
		App: xcode.App{
			Path: "Applications/Ferry.app", BundleID: "com.example.ferry", Version: "1.2.3", Build: "2611260930",
			Team: "ABCDE12345", SigningIdentity: "Apple Development: Someone (FGHIJ67890)",
		},
		Distributions: []xcode.Distribution{
			{Destination: "upload", State: "failure", Date: "2026-11-26T08:00:00Z", Build: "2611260900"},
			{Destination: "export"},
			{Destination: "upload", State: "success", Date: "2026-11-26T09:45:00Z", Build: "2611260930"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadInfo() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestReadInfo_UploadedAtOnlyASuccessfulUploadOfTheBuild(t *testing.T) {
	t.Parallel()
	info := readInfo(t, archived)
	tests := []struct {
		number   string
		wantAt   string
		wantSent bool
	}{
		{number: "2611260930", wantAt: "2026-11-26T09:45:00Z", wantSent: true},
		{number: "2611260900"},
		{number: "2611261000"},
	}
	for _, tt := range tests {
		t.Run(tt.number, func(t *testing.T) {
			t.Parallel()
			if at, sent := info.UploadedAt(tt.number); at != tt.wantAt || sent != tt.wantSent {
				t.Errorf("UploadedAt(%s) = %q, %v, want %q, %v", tt.number, at, sent, tt.wantAt, tt.wantSent)
			}
		})
	}
}

func TestReadInfo_AnArchiveWithoutItsPlistSaysSo(t *testing.T) {
	t.Parallel()
	f := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"plutil", "-convert", "xml1", "-o", "-", "/kept/Ferry.xcarchive/Info.plist"},
		Result: runner.Result{Code: 1, Stderr: "/kept/Ferry.xcarchive/Info.plist: file does not exist or is not readable or is not a regular file"},
	})

	_, err := xcode.ReadInfo(t.Context(), f, "/kept/Ferry.xcarchive")

	refusedWith(t, err, "/kept/Ferry.xcarchive has no Info.plist saying what it holds: /kept/Ferry.xcarchive/Info.plist: file does not exist or is not readable or is not a regular file", "")
}

func TestPlatform_IsTheSDKXcodeRecordsInTheApp(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		plist string
		says  string
		want  string
	}{
		{name: "an iOS app, flat", plist: "Info.plist", says: "<key>DTPlatformName</key><string>iphoneos</string>", want: "iphoneos"},
		{name: "a Mac app, its Info.plist in its Contents", plist: "Contents/Info.plist", says: "<key>DTPlatformName</key><string>macosx</string>", want: "macosx"},
		{name: "an app that doesn't say", plist: "Info.plist"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			app := filepath.Join(t.TempDir(), "Ferry.app")
			plist := filepath.Join(app, tt.plist)
			if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(plist, []byte("a binary plist\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			f := runnertest.New(t, runnertest.Answer{
				Argv:   []string{"plutil", "-convert", "xml1", "-o", "-", plist},
				Result: runner.Result{Stdout: `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.ferry</string>` + tt.says + `</dict></plist>`},
			})

			got, err := xcode.Platform(t.Context(), f, app)

			if err != nil || got != tt.want {
				t.Errorf("Platform() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestReadPlist_RefusesWhatIsntAPropertyList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, text string
	}{
		{name: "no plist", text: `<?xml version="1.0"?><dict/>`},
		{name: "an unknown value", text: `<plist><dict><key>a</key><thing/></dict></plist>`},
		{name: "a key with no value", text: `<plist><dict><key>a</key></dict></plist>`},
		{name: "a value where a key should be", text: `<plist><dict><string>a</string></dict></plist>`},
		{name: "cut short", text: `<plist><dict><key>a</key>`},
		{name: "nothing", text: ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if v, err := xcode.ReadPlist([]byte(tt.text)); err == nil {
				t.Errorf("ReadPlist(%q) = %v, want it refused", tt.text, v)
			}
		})
	}
}

func FuzzReadPlist(f *testing.F) {
	f.Add([]byte(archived))
	f.Add([]byte(`<plist><array><true/><false/><integer>1</integer><data>AA==</data></array></plist>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = xcode.ReadPlist(data)
	})
}
