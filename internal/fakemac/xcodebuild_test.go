package fakemac_test

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

// ferry is a fake Mac whose repository holds Ferry's project, its team set
// in its gitignored Config/Local.xcconfig, and an App Store Connect key.
func ferry(t *testing.T) (m *fakemac.Mac, key string) {
	t.Helper()
	m = fakemac.New(t, t.TempDir())
	m.Repo.Track("Ferry.xcodeproj/project.pbxproj", "// made up\n")
	m.Repo.Untracked("Config/Local.xcconfig", "DEVELOPMENT_TEAM = ABCDE12345\n")
	key = filepath.Join(m.Home, "AuthKey_KEY1234567.p8")
	if err := os.WriteFile(key, []byte("made-up key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return m, key
}

// xcodebuild runs xcodebuild with args in the repository, Apple's folders
// first on its PATH.
func xcodebuild(t *testing.T, m *fakemac.Mac, args ...string) runner.Result {
	t.Helper()
	return m.Run(t.Context(), runner.Command{Name: "xcodebuild", Args: args, Dir: m.Repo.Root, Env: []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"}})
}

func auth(key string) []string {
	return []string{"-allowProvisioningUpdates", "-authenticationKeyPath", key, "-authenticationKeyID", "KEY1234567", "-authenticationKeyIssuerID", "00000000-0000-0000-0000-000000000000"}
}

// archive archives Ferry 1.2.3, build 2611260930, at path, signed from the
// signing keychain.
func archive(t *testing.T, m *fakemac.Mac, key, path string) runner.Result {
	t.Helper()
	args := []string{
		"archive", "-project", "Ferry.xcodeproj", "-scheme", "Ferry", "-configuration", "Release",
		"-destination", "generic/platform=iOS", "-archivePath", path,
		"-derivedDataPath", filepath.Join(m.Home, "derived"), "-clonedSourcePackagesDirPath", filepath.Join(m.Home, "packages"),
		"MARKETING_VERSION=1.2.3", "CURRENT_PROJECT_VERSION=2611260930",
		"OTHER_CODE_SIGN_FLAGS=$(inherited) --keychain " + m.Keychain.Path,
	}
	return xcodebuild(t, m, append(append(args, auth(key)...), "-quiet")...)
}

// leafSHA1 is the SHA-1 of the certificate codesign extracts first from
// the app at app.
func leafSHA1(t *testing.T, m *fakemac.Mac, app string) string {
	t.Helper()
	prefix := filepath.Join(t.TempDir(), "cert")
	if res := m.Run(t.Context(), runner.Command{Name: "codesign", Args: []string{"-d", "--extract-certificates=" + prefix, app}}); !res.OK() {
		t.Fatalf("codesign --extract-certificates = %+v, want it to extract them", res)
	}
	leaf, err := os.ReadFile(prefix + "0")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(leaf)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func TestXcodebuild_TheCommandLineToolsAloneCantRunIt(t *testing.T) {
	t.Parallel()
	m, _ := ferry(t)
	m.Xcode.Version = ""

	res := xcodebuild(t, m, "-version")

	if want := "xcode-select: error: tool 'xcodebuild' requires Xcode, but active developer directory '/Library/Developer/CommandLineTools' is a command line tools instance"; res.Code != 1 || res.Stderr != want {
		t.Errorf("xcodebuild -version = %+v, want exit 1 saying %q", res, want)
	}
}

func TestXcodebuild_TheTeamIsTheFilesWhereItRuns(t *testing.T) {
	t.Parallel()
	m, _ := ferry(t)
	settings := []string{"-showBuildSettings", "-json", "-project", "Ferry.xcodeproj", "-scheme", "Ferry", "-configuration", "Release"}

	with := xcodebuild(t, m, settings...)
	if err := os.Remove(filepath.Join(m.Repo.Root, "Config", "Local.xcconfig")); err != nil {
		t.Fatal(err)
	}
	without := xcodebuild(t, m, settings...)

	if !strings.Contains(with.Stdout, `"DEVELOPMENT_TEAM": "ABCDE12345"`) || !strings.Contains(without.Stdout, `"DEVELOPMENT_TEAM": ""`) {
		t.Errorf("settings with Config/Local.xcconfig =\n%s\nand without =\n%s\nwant the file's team, then none", with.Stdout, without.Stdout)
	}
}

func TestXcodebuild_ARunWhereTheProjectIsntFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())

	res := xcodebuild(t, m, "-list", "-json", "-project", "Ferry.xcodeproj")

	if res.Code != 66 || res.Stderr != "xcodebuild: error: 'Ferry.xcodeproj' does not exist." {
		t.Errorf("xcodebuild -list without the project = %+v, want exit 66 saying it doesn't exist", res)
	}
}

func TestXcodebuild_AnArchiveIsSignedByTheKeychainsAppleDevelopmentIdentity(t *testing.T) {
	t.Parallel()
	m, key := ferry(t)
	path := filepath.Join(m.Home, "Ferry.xcarchive")

	if res := archive(t, m, key, path); !res.OK() {
		t.Fatalf("xcodebuild archive = %+v, want it archived", res)
	}

	if got := leafSHA1(t, m, filepath.Join(path, "Products", "Applications", "Ferry.app")); got != fakemac.DevelopmentSHA1 {
		t.Errorf("the archived app's leaf certificate is %s, want the Apple Development identity's, %s", got, fakemac.DevelopmentSHA1)
	}
}

func TestXcodebuild_ASignerSetSignsInTheKeychainsPlace(t *testing.T) {
	t.Parallel()
	m, key := ferry(t)
	m.Xcode.Signer = &fakemac.Identity{SHA1: fakemac.LoginDevelopmentSHA1, Name: fakemac.DevelopmentName, Team: fakemac.Team}
	path := filepath.Join(m.Home, "Ferry.xcarchive")

	if res := archive(t, m, key, path); !res.OK() {
		t.Fatalf("xcodebuild archive = %+v, want it archived", res)
	}

	if got := leafSHA1(t, m, filepath.Join(path, "Products", "Applications", "Ferry.app")); got != fakemac.LoginDevelopmentSHA1 {
		t.Errorf("the archived app's leaf certificate is %s, want the namesake's, %s", got, fakemac.LoginDevelopmentSHA1)
	}
}

func TestXcodebuild_NoAppleDevelopmentIdentityOfTheTeamCantArchive(t *testing.T) {
	t.Parallel()
	m, key := ferry(t)
	m.Keychain.Identities = []fakemac.Identity{{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Team: fakemac.Team}}

	res := archive(t, m, key, filepath.Join(m.Home, "Ferry.xcarchive"))

	if !strings.Contains(res.Stderr, `No "iOS Development" signing certificate matching team ID "ABCDE12345"`) {
		t.Errorf("xcodebuild archive with no Apple Development identity = %+v, want it refused", res)
	}
}

func TestXcodebuild_AnExportWritesAnIPAAndAnUploadIsRecorded(t *testing.T) {
	t.Parallel()
	m, key := ferry(t)
	path := filepath.Join(m.Home, "Ferry.xcarchive")
	if res := archive(t, m, key, path); !res.OK() {
		t.Fatalf("xcodebuild archive = %+v", res)
	}
	export := func(destination string) runner.Result {
		options := filepath.Join(t.TempDir(), "options.plist")
		plist := `<plist version="1.0"><dict><key>destination</key><string>` + destination + `</string><key>method</key><string>app-store-connect</string><key>testFlightInternalTestingOnly</key><true/></dict></plist>`
		if err := os.WriteFile(options, []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
		return xcodebuild(t, m, append([]string{"-exportArchive", "-archivePath", path, "-exportOptionsPlist", options, "-exportPath", filepath.Join(m.Home, destination)}, auth(key)...)...)
	}

	exported, uploaded := export("export"), export("upload")

	if !exported.OK() || !uploaded.OK() {
		t.Fatalf("export = %+v, upload = %+v, want both done", exported, uploaded)
	}
	if _, err := os.Stat(filepath.Join(m.Home, "export", "Ferry.ipa")); err != nil {
		t.Errorf("an export wrote no Ferry.ipa: %v", err)
	}
	if want := []fakemac.Upload{{BundleID: "com.example.ferry", Version: "1.2.3", Build: "2611260930", InternalOnly: true}}; !slices.Equal(m.Xcode.Uploads, want) {
		t.Errorf("Uploads = %+v, want %+v", m.Xcode.Uploads, want)
	}
	plist, err := os.ReadFile(filepath.Join(path, "Info.plist"))
	if err != nil || !strings.Contains(string(plist), `"uploadedBuildNumber":"2611260930"`) {
		t.Errorf("the archive's Info.plist after the upload = %s, %v, want the upload recorded", plist, err)
	}
}

func TestXcodebuild_AnExportFindingAnotherRsyncFails(t *testing.T) {
	t.Parallel()
	m, key := ferry(t)
	path := filepath.Join(m.Home, "Ferry.xcarchive")
	if res := archive(t, m, key, path); !res.OK() {
		t.Fatalf("xcodebuild archive = %+v", res)
	}
	m.Found["rsync"] = "/opt/homebrew/bin/rsync"
	options := filepath.Join(m.Home, "options.plist")
	if err := os.WriteFile(options, []byte(`{"destination": "export", "method": "app-store-connect"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	res := m.Run(t.Context(), runner.Command{
		Name: "xcodebuild",
		Args: append([]string{"-exportArchive", "-archivePath", path, "-exportOptionsPlist", options, "-exportPath", filepath.Join(m.Home, "out")}, auth(key)...),
		Env:  []string{"PATH=/opt/homebrew/bin:/usr/bin"},
	})

	if res.Code != 70 || res.Stderr != "error: exportArchive: Copy failed" {
		t.Errorf("an export finding Homebrew's rsync = %+v, want exit 70, Copy failed", res)
	}
}

func TestCodesign_ExtractsTheCertificateAMacPartWasSignedWith(t *testing.T) {
	t.Parallel()
	m, _ := ferry(t)
	if res := m.Run(t.Context(), runner.Command{Name: "security", Args: []string{"unlock-keychain", "-p", fakemac.Password, m.Keychain.Path}}); !res.OK() {
		t.Fatalf("security unlock-keychain = %+v", res)
	}
	app := filepath.Join(m.Home, "kit.app")
	if err := fakemac.WriteApp(app, fakemac.App{Identifier: "com.example.kit", Version: "1.2.3"}); err != nil {
		t.Fatal(err)
	}
	sign := []string{"--force", "--options", "runtime", "--timestamp", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, app}
	if res := m.Run(t.Context(), runner.Command{Name: "codesign", Args: sign}); !res.OK() {
		t.Fatalf("codesign --sign = %+v", res)
	}

	if got := leafSHA1(t, m, app); got != fakemac.DeveloperIDSHA1 {
		t.Errorf("the certificate kit.app was signed with has SHA-1 %s, want the Developer ID identity's, %s", got, fakemac.DeveloperIDSHA1)
	}
}

func TestCodesign_SaysItDoesntModelTheCertificatesOfASignatureSealedWithNone(t *testing.T) {
	t.Parallel()
	m, _ := ferry(t)
	bin := filepath.Join(m.Home, "kit")
	if err := fakemac.WriteBuilt(bin, fakemac.Built{Archs: []string{"arm64"}}); err != nil {
		t.Fatal(err)
	}
	if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team}); err != nil {
		t.Fatal(err)
	}

	res := m.Run(t.Context(), runner.Command{Name: "codesign", Args: []string{"-d", "--extract-certificates=" + filepath.Join(t.TempDir(), "cert"), bin}})

	if want := "fakemac doesn't model " + bin + ": a signature sealed with no certificate's SHA-1 carries no certificates it knows"; res.Code != 1 || res.Stderr != want {
		t.Errorf("codesign --extract-certificates of a signature sealed with no SHA-1 = %+v, want exit 1 saying %q", res, want)
	}
}
