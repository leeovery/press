package bundle_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/leeovery/press/internal/bundle"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
)

// app makes the bundle name in m's home, its Info.plist holding values.
func app(t *testing.T, m *fakemac.Mac, name string, values map[string]any) string {
	t.Helper()
	path := filepath.Join(m.Home, name)
	if err := os.MkdirAll(filepath.Join(path, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fakemac.WritePlist(bundle.InfoPlist(path), values); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIsBundle_AFolderWithAnInfoPlist(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	kit := app(t, m, "kit.app", map[string]any{})
	bare := filepath.Join(m.Home, "kit")
	if err := os.WriteFile(bare, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	if !bundle.IsBundle(kit) || bundle.IsBundle(bare) || bundle.IsBundle(filepath.Join(m.Home, "none.app")) {
		t.Errorf("IsBundle: kit.app %v, a bare binary %v, nothing %v, want true, false, false", bundle.IsBundle(kit), bundle.IsBundle(bare), bundle.IsBundle(filepath.Join(m.Home, "none.app")))
	}
}

func TestValue_ReadsAKeyThroughPlutil(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	kit := app(t, m, "kit.app", map[string]any{"CFBundleIdentifier": "com.example.kit"})

	got, err := bundle.Value(t.Context(), m, bundle.InfoPlist(kit), "CFBundleIdentifier")
	if err != nil || got != "com.example.kit" {
		t.Errorf("Value(CFBundleIdentifier) = %q, %v, want com.example.kit", got, err)
	}
	_, err = bundle.Value(t.Context(), m, bundle.InfoPlist(kit), "CFBundleVersion")
	if want := bundle.InfoPlist(kit) + " has no CFBundleVersion: Could not extract value, error: No value at that key path or invalid key path: CFBundleVersion"; err == nil || err.Error() != want {
		t.Errorf("Value(CFBundleVersion) error = %v, want %q", err, want)
	}
}

func TestCheckIdentifier_TheOneDotPressTomlNames(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	kit := app(t, m, "kit.app", map[string]any{"CFBundleIdentifier": "com.example.kit"})

	if err := bundle.CheckIdentifier(t.Context(), m, kit, "com.example.kit"); err != nil {
		t.Errorf("CheckIdentifier(com.example.kit) = %v, want nil", err)
	}
	err := bundle.CheckIdentifier(t.Context(), m, kit, "com.example.other")
	if _, isFailure := errors.AsType[*failure.Error](err); !isFailure || err.Error() != kit+"'s Info.plist names it com.example.kit, not com.example.other, as .press.toml says" {
		t.Errorf("CheckIdentifier(com.example.other) = %v", err)
	}
}

func TestCheckVersion_ThePlainVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		version string
		want    string
	}{
		{name: "a release", version: "1.2.3"},
		{name: "a pre-release, which the app carries plain", version: "1.2.3-rc.1"},
		{name: "another version", version: "1.2.4", want: "'s CFBundleShortVersionString is 1.2.3, not 1.2.4: an app carries its version without a pre-release suffix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			kit := app(t, m, "kit.app", map[string]any{"CFBundleShortVersionString": "1.2.3"})

			err := bundle.CheckVersion(t.Context(), m, kit, tt.version)

			switch {
			case tt.want == "" && err != nil:
				t.Errorf("CheckVersion(%s) = %v, want nil", tt.version, err)
			case tt.want != "" && (err == nil || err.Error() != kit+tt.want):
				t.Errorf("CheckVersion(%s) = %v, want %q", tt.version, err, kit+tt.want)
			}
		})
	}
}
