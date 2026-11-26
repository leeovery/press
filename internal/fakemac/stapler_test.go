package fakemac_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
)

// releaseApp lays an app out at path and signs it as a release does.
func releaseApp(t *testing.T, path string) {
	t.Helper()
	appAt(t, path)
	if err := fakemac.Sign(path, releaseSignature()); err != nil {
		t.Fatal(err)
	}
}

func TestStapler_StaplesATicketToWhatAppleNotarisedAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "kit.app")
	releaseApp(t, app)

	unnotarised := run(t, m, "xcrun", "stapler", "staple", app)
	if err := m.Notary.Accept(app); err != nil {
		t.Fatal(err)
	}
	stapled := run(t, m, "xcrun", "stapler", "staple", app)

	if want := "Processing: " + app + "\nCloudKit query for kit.app failed due to \"Record not found\".\nThe staple and validate action failed! Error 65."; unnotarised.Code != 65 || unnotarised.Stderr != want {
		t.Errorf("stapler staple before Apple notarised it = %+v, want 65 and %q", unnotarised, want)
	}
	if !stapled.OK() || stapled.Stdout != "Processing: "+app+"\nThe staple and validate action worked!\n" {
		t.Errorf("stapler staple once Apple notarised it = %+v", stapled)
	}
	verifiesDeep(t, m, app)
}

func TestStapler_ValidatesATicketForTheSignatureAsItIsNow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// change changes the app at app, notarised and stapled, and is where
		// to validate it.
		change func(t *testing.T, m *fakemac.Mac, app string) string
		wantOK bool
	}{
		{name: "as stapled", change: func(_ *testing.T, _ *fakemac.Mac, app string) string { return app }, wantOK: true},
		{
			name: "a copy",
			change: func(t *testing.T, m *fakemac.Mac, app string) string {
				t.Helper()
				copied := filepath.Join(m.Home, "copy", "kit.app")
				if res := run(t, m, "ditto", app, copied); !res.OK() {
					t.Fatal(res)
				}
				return copied
			},
			wantOK: true,
		},
		{
			name: "signed again",
			change: func(t *testing.T, _ *fakemac.Mac, app string) string {
				t.Helper()
				if err := fakemac.Sign(app, releaseSignature()); err != nil {
					t.Fatal(err)
				}
				return app
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "kit.app")
			releaseApp(t, app)
			if err := m.Notary.Accept(app); err != nil {
				t.Fatal(err)
			}
			if res := run(t, m, "xcrun", "stapler", "staple", app); !res.OK() {
				t.Fatal(res)
			}
			at := tt.change(t, m, app)

			res := run(t, m, "xcrun", "stapler", "validate", at)

			if !tt.wantOK && (res.Code != 65 || res.Stderr != "Processing: "+at+"\n"+at+" does not have a ticket stapled to it.") {
				t.Errorf("stapler validate of an app %s = %+v, want 65 saying it has no ticket", tt.name, res)
			}
			if tt.wantOK && (!res.OK() || res.Stdout != "Processing: "+at+"\nThe validate action worked!\n") {
				t.Errorf("stapler validate of an app %s = %+v, want it valid", tt.name, res)
			}
		})
	}
}

func TestStapler_ABareBinaryHoldsNoTicket(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	code(t, bin)
	if err := fakemac.Sign(bin, releaseSignature()); err != nil {
		t.Fatal(err)
	}

	res := run(t, m, "xcrun", "stapler", "staple", bin)

	if want := "Processing: " + bin + "\n" + bin + " isn't a bundle stapler can staple: a bare binary can't hold a ticket."; res.Code != 68 || res.Stderr != want {
		t.Errorf("stapler staple of a bare binary = %+v, want 68 and %q", res, want)
	}
}

func TestSpctl_AcceptsAsNotarisedOnlyWhatAppleNotarised(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// arrange leaves what's at path for Gatekeeper to judge, on m.
		arrange    func(t *testing.T, m *fakemac.Mac, path string)
		wantCode   int
		wantStderr func(path string) string
	}{
		{
			name: "notarised",
			arrange: func(t *testing.T, m *fakemac.Mac, path string) {
				t.Helper()
				releaseApp(t, path)
				if err := m.Notary.Accept(path); err != nil {
					t.Fatal(err)
				}
			},
			wantStderr: func(path string) string {
				return path + ": accepted\nsource=Notarized Developer ID\norigin=" + fakemac.DeveloperIDName + "\n"
			},
		},
		{
			name:     "not notarised",
			arrange:  func(t *testing.T, _ *fakemac.Mac, path string) { t.Helper(); releaseApp(t, path) },
			wantCode: 3,
			wantStderr: func(path string) string {
				return path + ": rejected\nsource=Unnotarized Developer ID\norigin=" + fakemac.DeveloperIDName
			},
		},
		{
			name: "signed for development",
			arrange: func(t *testing.T, _ *fakemac.Mac, path string) {
				t.Helper()
				appAt(t, path)
				if err := fakemac.Sign(path, fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DevelopmentName, Team: fakemac.Team}); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: 3,
			wantStderr: func(path string) string {
				return path + ": rejected\nsource=Apple Development\norigin=" + fakemac.DevelopmentName
			},
		},
		{
			name:       "unsigned",
			arrange:    func(t *testing.T, _ *fakemac.Mac, path string) { t.Helper(); appAt(t, path) },
			wantCode:   3,
			wantStderr: func(path string) string { return path + ": code object is not signed at all" },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "kit.app")
			tt.arrange(t, m, app)

			res := run(t, m, "spctl", "-a", "-vvv", "-t", "exec", app)

			if want := tt.wantStderr(app); res.Code != tt.wantCode || res.Stderr != want {
				t.Errorf("spctl of an app %s = %+v, want %d and %q", tt.name, res, tt.wantCode, want)
			}
		})
	}
}

func TestSpctl_ABareBinaryIsNoApp(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	code(t, bin)
	if err := fakemac.Sign(bin, releaseSignature()); err != nil {
		t.Fatal(err)
	}

	res := run(t, m, "spctl", "-a", "-vvv", "-t", "exec", bin)

	if want := bin + ": rejected (the code is valid but does not seem to be an app)\norigin=" + fakemac.DeveloperIDName; res.Code != 3 || res.Stderr != want {
		t.Errorf("spctl of a bare binary = %+v, want 3 and %q", res, want)
	}
}

func TestXattr_RefusesAPathThatIsntThere(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "kit.app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}

	there := run(t, m, "xattr", "-w", "com.apple.quarantine", "0081;6a1d3b00;Safari;", app)
	gone := run(t, m, "xattr", "-w", "com.apple.quarantine", "0081;6a1d3b00;Safari;", app+".gone")

	if !there.OK() || gone.OK() || gone.Stderr != "xattr: No such file: "+app+".gone" {
		t.Errorf("xattr -w on a path there = %+v, on one that isn't = %+v", there, gone)
	}
}
