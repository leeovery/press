package fakemac_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

// entitlementsXML is an entitlements file as plutil lays one out.
const entitlementsXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>com.apple.security.cs.allow-jit</key>
	<true/>
</dict>
</plist>
`

// signArgv is codesign's argv as press signs path for a release, with
// extra before the path.
func signArgv(m *fakemac.Mac, path string, extra ...string) []string {
	argv := []string{"codesign", "--force", "--options", "runtime", "--timestamp", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1}
	return append(append(argv, extra...), path)
}

// unlocked is a Mac whose signing keychain security has unlocked, so its
// codesign can use the keychain's key.
func unlocked(t *testing.T) *fakemac.Mac {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	if res := run(t, m, "security", "unlock-keychain", "-p", fakemac.Password, m.Keychain.Path); !res.OK() {
		t.Fatalf("security unlock-keychain = %+v", res)
	}
	return m
}

func TestCodesignSign_ALockedKeychainsKeySignsNothing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	code(t, bin)
	argv := signArgv(m, bin, "--identifier", "com.example.kit.cli")

	locked := run(t, m, argv...)
	run(t, m, "security", "unlock-keychain", "-p", "nope", m.Keychain.Path)
	wrongPassword := run(t, m, argv...)
	run(t, m, "security", "unlock-keychain", "-p", fakemac.Password, m.Keychain.Path)
	opened := run(t, m, argv...)

	want := runner.Result{Code: 1, Stderr: bin + ": errSecInternalComponent"}
	if locked != want || wrongPassword != want || !opened.OK() {
		t.Errorf("codesign --sign locked = %+v, after a wrong password = %+v, once unlocked = %+v, want %+v twice, then signed", locked, wrongPassword, opened, want)
	}
}

func TestCodesignSign_ReSigningWithTheKeychainLockedSaysItsReplacingFirst(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	code(t, bin)
	signed(t, bin)

	res := run(t, m, signArgv(m, bin, "--identifier", "com.example.kit.cli")...)

	want := runner.Result{Code: 1, Stderr: bin + ": replacing existing signature\n" + bin + ": errSecInternalComponent"}
	if res != want {
		t.Errorf("codesign --sign of what's signed, the keychain locked = %+v, want %+v", res, want)
	}
}

func TestCodesignSign_SignsWithTheKeychainsIdentityByItsSHA1(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		flags []string
		want  []string
	}{
		{
			name:  "a release's",
			flags: []string{"--force", "--options", "runtime", "--timestamp"},
			want:  []string{"Identifier=com.example.kit.cli", "Authority=" + fakemac.DeveloperIDName, "TeamIdentifier=ABCDE12345", "CodeDirectory v=20500 size=1 flags=0x10000(runtime) hashes=1+7 location=embedded", "Timestamp=20 Nov 2026 at 10:00:00"},
		},
		{
			name:  "--dev's, with no timestamp",
			flags: []string{"--force", "--options", "runtime", "--timestamp=none"},
			want:  []string{"CodeDirectory v=20500 size=1 flags=0x10000(runtime) hashes=1+7 location=embedded", "Signed Time=20 Nov 2026 at 10:00:00"},
		},
		{
			name:  "a trial's, with no hardened runtime",
			flags: []string{"--force", "--timestamp=none"},
			want:  []string{"CodeDirectory v=20500 size=1 flags=0x0(none) hashes=1+7 location=embedded"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := unlocked(t)
			bin := filepath.Join(m.Home, "kit")
			code(t, bin)
			argv := append(append([]string{"codesign"}, tt.flags...), "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, "--identifier", "com.example.kit.cli", bin)

			signedRes := run(t, m, argv...)
			shown := run(t, m, "codesign", "-dvv", bin)

			lines := strings.Split(shown.Stderr, "\n")
			for _, want := range tt.want {
				if !signedRes.OK() || !slices.Contains(lines, want) {
					t.Errorf("%s, then -dvv = %+v, then %q, want the line %q", strings.Join(argv, " "), signedRes, shown.Stderr, want)
				}
			}
			if res := run(t, m, "codesign", "--verify", "--strict", bin); !res.OK() {
				t.Errorf("codesign --verify of what it signed = %+v", res)
			}
		})
	}
}

func TestCodesignSign_ABundleIsSignedAsItsInfoPlistNamesIt(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	app := filepath.Join(m.Home, "kit.app")
	appAt(t, app)
	write(t, filepath.Join(app, "Contents", "Info.plist"), `{"CFBundleIdentifier": "com.example.kit"}`)

	signedRes := run(t, m, signArgv(m, app)...)
	shown := run(t, m, "codesign", "-dvv", app)

	if !signedRes.OK() || !strings.Contains(shown.Stderr, "\nIdentifier=com.example.kit\n") {
		t.Errorf("codesign --sign of an app = %+v, then -dvv %q, want it signed as its Info.plist names it", signedRes, shown.Stderr)
	}
}

func TestCodesignSign_SigningAgainSaysItReplacesTheSignature(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	bin := filepath.Join(m.Home, "kit")
	code(t, bin)
	first := run(t, m, signArgv(m, bin, "--identifier", "com.example.kit.cli")...)

	again := run(t, m, signArgv(m, bin, "--identifier", "com.example.kit.cli")...)

	if !first.OK() || first.Stderr != "" || !again.OK() || again.Stderr != bin+": replacing existing signature\n" {
		t.Errorf("codesign --sign = %+v, then again = %+v", first, again)
	}
}

func TestCodesignSign_EntitlementsPrintOnOneLineAsCodesignLaysThemOut(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	bin, entitlements := filepath.Join(m.Home, "kit"), filepath.Join(m.Home, "kit.entitlements")
	code(t, bin)
	write(t, entitlements, entitlementsXML)
	if res := run(t, m, signArgv(m, bin, "--identifier", "com.example.kit.cli", "--entitlements", entitlements)...); !res.OK() {
		t.Fatalf("codesign --sign with entitlements = %+v", res)
	}

	shown := run(t, m, "codesign", "-d", "--entitlements", "-", "--xml", bin)
	laidOut := m.Run(t.Context(), runner.Command{Name: "plutil", Args: []string{"-convert", "xml1", "-o", "-", "-"}, Input: shown.Stdout})

	if shown.Stdout == entitlementsXML || strings.Contains(shown.Stdout, "\n") {
		t.Errorf("codesign -d --entitlements printed %q, want them on one line, unlike the file", shown.Stdout)
	}
	if laidOut.Stdout != entitlementsXML {
		t.Errorf("plutil -convert xml1 of what codesign printed = %q, want the file's %q", laidOut.Stdout, entitlementsXML)
	}
}

func TestCodesignSign_RefusesWhatCodesignWould(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// argv signs path on the Mac m, whose home holds kit.entitlements
		// where entitlements is given.
		argv         func(m *fakemac.Mac, path string) []string
		entitlements string
		wantStderr   func(home string) string
	}{
		{
			name: "an identity the keychain doesn't hold",
			argv: func(m *fakemac.Mac, path string) []string {
				return []string{"codesign", "--force", "--options", "runtime", "--timestamp", "--keychain", m.Keychain.Path, "--sign", strings.Repeat("9", 40), "--identifier", "com.example.kit.cli", path}
			},
			wantStderr: func(string) string { return "error: The specified item could not be found in the keychain." },
		},
		{
			name: "entitlements in JSON",
			argv: func(m *fakemac.Mac, path string) []string {
				return signArgv(m, path, "--identifier", "com.example.kit.cli", "--entitlements", filepath.Join(m.Home, "kit.entitlements"))
			},
			entitlements: `{"com.apple.security.cs.allow-jit": true}`,
			wantStderr: func(string) string {
				return "Failed to parse entitlements: AMFIUnserializeXML: syntax error near line 1"
			},
		},
		{
			name: "entitlements that aren't there",
			argv: func(m *fakemac.Mac, path string) []string {
				return signArgv(m, path, "--identifier", "com.example.kit.cli", "--entitlements", filepath.Join(m.Home, "missing.entitlements"))
			},
			wantStderr: func(home string) string {
				return filepath.Join(home, "missing.entitlements") + ": cannot read entitlement data"
			},
		},
		{
			name: "a path that isn't there",
			argv: func(m *fakemac.Mac, _ string) []string {
				return signArgv(m, filepath.Join(m.Home, "gone"), "--identifier", "com.example.kit.cli")
			},
			wantStderr: func(home string) string { return filepath.Join(home, "gone") + ": No such file or directory" },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			bin := filepath.Join(m.Home, "kit")
			code(t, bin)
			if tt.entitlements != "" {
				write(t, filepath.Join(m.Home, "kit.entitlements"), tt.entitlements)
			}

			res := run(t, m, tt.argv(m, bin)...)

			if want := tt.wantStderr(m.Home); res.OK() || res.Stderr != want {
				t.Errorf("codesign --sign with %s = %+v, want stderr %q", tt.name, res, want)
			}
			if built, err := fakemac.ReadBuilt(bin); err != nil || built.Signature != nil {
				t.Errorf("codesign --sign with %s left %+v, %v, want it unsigned", tt.name, built.Signature, err)
			}
		})
	}
}

func TestCodesignSign_RefusesWithoutForceWhatsSigned(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	code(t, bin)
	signed(t, bin)

	res := run(t, m, "codesign", "--options", "runtime", "--timestamp", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, bin)

	if res.OK() || res.Stderr != bin+": is already signed" {
		t.Errorf("codesign --sign without --force of what's signed = %+v", res)
	}
}

func TestCodesignSign_RefusesABundleHoldingUnsignedCode(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "kit.app")
	helper := filepath.Join(app, "Contents", "Helpers", "kit-helper")
	appAt(t, app)
	code(t, helper)

	res := run(t, m, signArgv(m, app)...)

	if want := app + ": code object is not signed at all\nIn subcomponent: " + helper; res.OK() || res.Stderr != want {
		t.Errorf("codesign --sign of an app holding an unsigned helper = %+v, want stderr %q", res, want)
	}
}

func TestCodesignSign_ArgumentsPressDoesntGiveFailTheTest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		flags []string
	}{
		{name: "no timestamp asked", flags: []string{"--force", "--options", "runtime"}},
		{name: "two timestamps", flags: []string{"--force", "--timestamp", "--timestamp=none"}},
		{name: "options but the runtime", flags: []string{"--force", "--options", "library", "--timestamp"}},
		{name: "--deep", flags: []string{"--force", "--deep", "--timestamp"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{TB: t}
			m := fakemac.New(rec, t.TempDir())
			bin := filepath.Join(m.Home, "kit")
			code(t, bin)
			argv := append(append(tt.flags, "--sign", fakemac.DeveloperIDSHA1), bin)

			res := m.Run(t.Context(), runner.Command{Name: "codesign", Args: argv})

			if res.OK() || len(rec.errors) != 1 || !strings.HasPrefix(rec.errors[0], "fakemac: unexpected command codesign") {
				t.Errorf("codesign %q = %+v, failing the test with %q, want it unexpected", argv, res, rec.errors)
			}
		})
	}
}
