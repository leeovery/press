package gatekeeper_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gatekeeper"
)

// downloadedAt is when each copy judged is quarantined as downloaded.
var downloadedAt = time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)

// signedApp lays an app out at path, signed as a release signs it.
func signedApp(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fakemac.WritePlist(filepath.Join(path, "Contents", "Info.plist"), map[string]any{"CFBundleIdentifier": "com.example.kit"}); err != nil {
		t.Fatal(err)
	}
	if err := fakemac.WriteBuilt(filepath.Join(path, "Contents", "MacOS", "kit"), fakemac.Built{Archs: []string{"arm64"}}); err != nil {
		t.Fatal(err)
	}
	sig := fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Runtime: true, Timestamp: true}
	if err := fakemac.Sign(path, sig); err != nil {
		t.Fatal(err)
	}
}

func TestGatekeeper_JudgesAQuarantinedCopy(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app, temp := filepath.Join(m.Home, "kit.app"), t.TempDir()
	signedApp(t, app)
	if err := m.Notary.Accept(app); err != nil {
		t.Fatal(err)
	}

	err := gatekeeper.Judge(t.Context(), m, app, gatekeeper.Quarantine{Temp: temp, At: downloadedAt})

	argvs := m.Argvs("")
	if err != nil || len(argvs) != 3 {
		t.Fatalf("Judge() = %v, running %q, want a copy made, quarantined and judged", err, argvs)
	}
	copied := argvs[0][2]
	want := [][]string{
		{"ditto", app, copied},
		{"xattr", "-w", "com.apple.quarantine", "0081;6b07fc18;Safari;", copied},
		{"spctl", "-a", "-vvv", "-t", "exec", copied},
	}
	if !slices.EqualFunc(argvs, want, slices.Equal) || filepath.Base(copied) != "kit.app" || !strings.HasPrefix(copied, filepath.Join(temp, "press-gatekeeper-")) {
		t.Errorf("Judge() ran\n%q\nwant\n%q\nits copy in a folder of its own in %s", argvs, want, temp)
	}
	if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
		t.Errorf("Judge() left %v in %s, %v, want its copy gone", entries, temp, err)
	}
}

func TestGatekeeper_RefusingFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app, temp := filepath.Join(m.Home, "kit.app"), t.TempDir()
	signedApp(t, app)

	err := gatekeeper.Judge(t.Context(), m, app, gatekeeper.Quarantine{Temp: temp, At: downloadedAt})

	judged := m.Argvs("spctl")
	if len(judged) != 1 {
		t.Fatalf("Judge() asked Gatekeeper %q, want once", judged)
	}
	copied := judged[0][len(judged[0])-1]
	e, ok := errors.AsType[*failure.Error](err)
	want := "Gatekeeper doesn't accept kit.app, quarantined, as notarised: " + copied + ": rejected\nsource=Unnotarized Developer ID\norigin=" + fakemac.DeveloperIDName
	if !ok || e.What != want {
		t.Errorf("Judge() of an app Apple hasn't notarised = %v, want %q", err, want)
	}
	if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
		t.Errorf("Judge() refusing left %v in %s, %v, want its copy gone", entries, temp, err)
	}
}

func TestStaple_StaplesApplesTicketToTheApp(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "kit.app")
	signedApp(t, app)
	if err := m.Notary.Accept(app); err != nil {
		t.Fatal(err)
	}

	stapled := gatekeeper.Staple(t.Context(), m, app)
	valid := gatekeeper.Validate(t.Context(), m, app)

	want := [][]string{{"xcrun", "stapler", "staple", app}, {"xcrun", "stapler", "validate", app}}
	if got := m.Argvs(""); stapled != nil || valid != nil || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Staple() = %v, then Validate() = %v, running %q, want %q", stapled, valid, got, want)
	}
}

func TestValidate_AnAppWithNoTicketFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "kit.app")
	signedApp(t, app)

	err := gatekeeper.Validate(t.Context(), m, app)

	e, ok := errors.AsType[*failure.Error](err)
	if want := app + " has no valid ticket stapled: Processing: " + app + "\n" + app + " does not have a ticket stapled to it."; !ok || e.What != want {
		t.Errorf("Validate() of an app with no ticket = %v, want %q", err, want)
	}
}
