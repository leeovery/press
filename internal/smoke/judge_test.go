//go:build smoke

package smoke_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/smoke"
)

// The link scripts/app lays out in Smoke.app, and where it leads.
const (
	cliLink   = "Contents/MacOS/smoke-cli"
	cliTarget = "../Resources/bin/smoke-cli"
)

// signed is a part of a release where it lies, and what .press.toml says
// it's signed as.
type signed struct {
	name, path string
	part       config.Part
	bundle     bool
}

// signedParts are the parts of p's release in the folder dir: each shipped
// app's parts, then the binary at binary.
func signedParts(p config.Project, dir, binary string) []signed {
	return append(appParts(p, dir), signed{name: binaryName, path: binary, part: config.Part{Identifier: p.Binary.Identifier}})
}

// appParts are the parts of each app p ships, in the folder dir: its
// inside parts, then the app.
func appParts(p config.Project, dir string) []signed {
	var parts []signed
	for _, app := range p.Shipped() {
		for _, in := range app.Inside {
			parts = append(parts, signed{name: app.Path + "/" + in.Path, path: filepath.Join(dir, app.Path, in.Path), part: in})
		}
		parts = append(parts, signed{name: app.Path, path: filepath.Join(dir, app.Path), part: app.Part, bundle: true})
	}
	return parts
}

// embeddedPart is the fixture's embedded app, at path.
func embeddedPart(p config.Project, path string) signed {
	app := p.Embedded()[0]
	return signed{name: app.Path, path: path, part: app.Part, bundle: true}
}

// eachPartSigned checks each part as the real codesign judges it: it
// verifies strictly, and it's signed as .press.toml says, with the
// timestamp ts.
func eachPartSigned(t *testing.T, m *mac, parts []signed, ts codesign.Timestamp) {
	t.Helper()
	for _, s := range parts {
		t.Run(s.name, func(t *testing.T) {
			verifiesStrictly(t, m, s)
			signedAs(t, m, s, ts)
		})
	}
}

// verifiesStrictly fails unless the real codesign verifies the part
// strictly, a bundle with all it holds.
func verifiesStrictly(t *testing.T, m *mac, s signed) {
	t.Helper()
	args := []string{"--verify", "--strict", "--verbose=2"}
	if s.bundle {
		args = append(args, "--deep")
	}
	m.run(t, runner.Command{Name: "codesign", Args: append(args, s.path)})
}

// signedAs fails unless the real codesign shows the part signed by the
// account's Developer ID, of its team, with the hardened runtime and the
// timestamp ts, as the identifier and with the entitlements .press.toml
// gives it.
func signedAs(t *testing.T, m *mac, s signed, ts codesign.Timestamp) {
	t.Helper()
	shown := m.run(t, runner.Command{Name: "codesign", Args: []string{"--display", "--verbose=4", s.path}}).Both()
	for _, want := range []string{"Identifier=" + s.part.Identifier, "TeamIdentifier=" + m.account.Team} {
		if !hasLine(shown, want) {
			t.Errorf("codesign shows no line %q:\n%s", want, shown)
		}
	}
	if want := "Authority=" + m.account.DeveloperID + ": "; !hasLinePrefix(shown, want) {
		t.Errorf("codesign shows no line starting %q:\n%s", want, shown)
	}
	if !hasRuntime(shown) {
		t.Errorf("codesign shows no hardened runtime:\n%s", shown)
	}
	switch timestamped := hasLinePrefix(shown, "Timestamp="); ts {
	case codesign.TimestampSecure:
		if !timestamped {
			t.Errorf("codesign shows no secure timestamp:\n%s", shown)
		}
	case codesign.TimestampNone:
		if timestamped {
			t.Errorf("codesign shows a secure timestamp, which --dev never asks for:\n%s", shown)
		}
	}
	entitledAs(t, m, s)
}

// entitledAs fails unless the part's signed entitlements are the file
// .press.toml names, compared as plutil reads each, or none where it names
// none.
func entitledAs(t *testing.T, m *mac, s signed) {
	t.Helper()
	signedXML := m.run(t, runner.Command{Name: "codesign", Args: []string{"--display", "--xml", "--entitlements", "-", s.path}}).Stdout
	if s.part.Entitlements == "" {
		if strings.TrimSpace(signedXML) != "" {
			t.Errorf("%s is signed with entitlements, and .press.toml gives it none:\n%s", s.name, signedXML)
		}
		return
	}
	got := plistJSON(t, m, runner.Command{Name: "plutil", Args: []string{"-convert", "json", "-o", "-", "-"}, Input: signedXML})
	want := plistJSON(t, m, runner.Command{Name: "plutil", Args: []string{"-convert", "json", "-o", "-", filepath.Join(m.fixture, s.part.Entitlements)}})
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s is signed with entitlements %v, want %s's, %v", s.name, got, s.part.Entitlements, want)
	}
}

// plistJSON is the property list c prints as JSON, read.
func plistJSON(t *testing.T, m *mac, c runner.Command) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(m.run(t, c).Stdout), &v); err != nil {
		t.Fatalf("read what %v printed: %v", c, err)
	}
	return v
}

// notarisedByApple fails unless the real codesign finds Apple's
// notarisation of the code at path, online: a bare binary carries no
// stapled ticket, so nothing else proves Apple took it.
func notarisedByApple(t *testing.T, m *mac, path string) {
	t.Helper()
	m.run(t, runner.Command{Name: "codesign", Args: []string{"--verify", "--check-notarization", "-R=notarized", "--verbose=2", path}})
}

// stapled fails unless the app at path carries Apple's ticket.
func stapled(t *testing.T, m *mac, path string) {
	t.Helper()
	m.run(t, runner.Command{Name: "xcrun", Args: []string{"stapler", "validate", path}})
}

// linkStays fails unless the app at app keeps its relative link to code.
func linkStays(t *testing.T, app string) {
	t.Helper()
	if got, err := os.Readlink(filepath.Join(app, cliLink)); err != nil || got != cliTarget {
		t.Errorf("%s leads to %q (%v), want %q", cliLink, got, err, cliTarget)
	}
}

// holdsExactly fails unless the archive at path holds exactly roots at its
// top, read in-process as written, and no Mac metadata.
func holdsExactly(t *testing.T, path string, roots ...string) {
	t.Helper()
	entries, err := smoke.Entries(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := smoke.Roots(entries); !slices.Equal(got, slices.Sorted(slices.Values(roots))) {
		t.Errorf("%s holds %q at its top, want %q", filepath.Base(path), got, roots)
	}
	if found := smoke.AppleDouble(entries); len(found) > 0 {
		t.Errorf("%s holds a Mac's metadata: %q", filepath.Base(path), found)
	}
}

// readFile is the file at path's text.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// hasLine reports whether text has the line want, their space aside.
func hasLine(text, want string) bool {
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) == strings.TrimSpace(want) {
			return true
		}
	}
	return false
}

// hasLinePrefix reports whether text has a line starting with prefix, its
// leading space aside.
func hasLinePrefix(text, prefix string) bool {
	for line := range strings.Lines(text) {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), prefix) {
			return true
		}
	}
	return false
}

// hasRuntime reports whether codesign's display shows the hardened runtime
// among the code directory's flags.
func hasRuntime(shown string) bool {
	for line := range strings.Lines(shown) {
		if strings.HasPrefix(line, "CodeDirectory ") && strings.Contains(line, "runtime") {
			return true
		}
	}
	return false
}
