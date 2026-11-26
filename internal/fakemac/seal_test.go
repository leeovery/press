package fakemac_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
)

// signature is how each test signs what it signs.
func signature() fakemac.Signature {
	return fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Runtime: true}
}

// code writes a binary built for a chip at path, unsigned.
func code(t *testing.T, path string) {
	t.Helper()
	if err := fakemac.WriteBuilt(path, fakemac.Built{Archs: []string{"arm64"}}); err != nil {
		t.Fatal(err)
	}
}

// appAt lays an app out at path, unsigned: its Info.plist, and its main
// executable named as the app.
func appAt(t *testing.T, path string) {
	t.Helper()
	write(t, filepath.Join(path, "Contents", "Info.plist"), "{}")
	code(t, filepath.Join(path, "Contents", "MacOS", strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))))
}

// frameworkAt lays a framework out at path, unsigned: version A, holding
// its main executable and its Resources, which Versions/Current and the
// links at its top lead to.
func frameworkAt(t *testing.T, path string) {
	t.Helper()
	name := strings.TrimSuffix(filepath.Base(path), ".framework")
	write(t, filepath.Join(path, "Versions", "A", "Resources", "Info.plist"), "{}")
	code(t, filepath.Join(path, "Versions", "A", name))
	symlink(t, "A", filepath.Join(path, "Versions", "Current"))
	symlink(t, filepath.Join("Versions", "Current", name), filepath.Join(path, name))
	symlink(t, filepath.Join("Versions", "Current", "Resources"), filepath.Join(path, "Resources"))
}

func signed(t *testing.T, path string) {
	t.Helper()
	if err := fakemac.Sign(path, signature()); err != nil {
		t.Fatalf("Sign(%s) error = %v", path, err)
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// refused checks Sign refuses path with want, and, sealed regardless,
// codesign --verify --strict --deep says it.
func refused(t *testing.T, m *fakemac.Mac, path, want string) {
	t.Helper()
	if err := fakemac.Sign(path, signature()); err == nil || err.Error() != want {
		t.Errorf("Sign(%s) = %v, want %q", path, err, want)
	}
	if err := fakemac.Seal(path, signature()); err != nil {
		t.Fatal(err)
	}
	if res := run(t, m, "codesign", "--verify", "--strict", "--deep", path); res.OK() || res.Stderr != want {
		t.Errorf("codesign --verify --deep of %s, sealed regardless = %+v, want stderr %q", path, res, want)
	}
}

// verifiesDeep checks codesign --verify --strict --deep passes path.
func verifiesDeep(t *testing.T, m *fakemac.Mac, path string) {
	t.Helper()
	if res := run(t, m, "codesign", "--verify", "--strict", "--deep", path); !res.OK() {
		t.Errorf("codesign --verify --deep %s = %+v, want it verified", path, res)
	}
}

func TestSign_AnAppHoldingAnAppSignedOfItsOwnSigns(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.app")
	helper := filepath.Join(app, "Contents", "Helpers", "Bar.app")
	appAt(t, app)
	appAt(t, helper)
	signed(t, helper)

	signed(t, app)

	verifiesDeep(t, m, app)
}

func TestSign_RefusesAnAppHoldingAnUnsignedApp(t *testing.T) {
	t.Parallel()
	for _, folder := range []string{"Helpers", filepath.Join("Library", "LoginItems"), "Frameworks"} {
		t.Run(folder, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "Kit.app")
			helper := filepath.Join(app, "Contents", folder, "Bar.app")
			appAt(t, app)
			appAt(t, helper)

			refused(t, m, app, app+": code object is not signed at all\nIn subcomponent: "+helper)
		})
	}
}

func TestSign_AnAppsMainExecutableIsTheOneItsInfoPlistNames(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.app")
	write(t, filepath.Join(app, "Contents", "Info.plist"), `{"CFBundleExecutable": "kit-main"}`)
	code(t, filepath.Join(app, "Contents", "MacOS", "kit-main"))

	signed(t, app)
	verifiesDeep(t, m, app)

	named := filepath.Join(app, "Contents", "MacOS", "Kit")
	code(t, named)
	if err := fakemac.Sign(app, signature()); err == nil || err.Error() != app+": code object is not signed at all\nIn subcomponent: "+named {
		t.Errorf("Sign() of an app holding unsigned code named as the app, not its CFBundleExecutable = %v, want it refused", err)
	}
}

func TestSign_AFrameworkSigns(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	kit := filepath.Join(m.Home, "Kit.framework")
	frameworkAt(t, kit)

	signed(t, kit)

	verifiesDeep(t, m, kit)
	if _, err := os.Stat(filepath.Join(kit, "Versions", "A", "_CodeSignature", "fake.json")); err != nil {
		t.Errorf("a signed framework's record isn't in its current version: %v", err)
	}
	shown := run(t, m, "codesign", "-dvv", kit)
	if !strings.Contains(shown.Stderr, "Identifier=com.example.kit\n") {
		t.Errorf("codesign -dvv of a signed framework = %+v, want its signature", shown)
	}
}

func TestSign_AnAppHoldingASignedFrameworkSigns(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.app")
	kit := filepath.Join(app, "Contents", "Frameworks", "Kit.framework")
	appAt(t, app)
	frameworkAt(t, kit)
	signed(t, kit)

	signed(t, app)

	verifiesDeep(t, m, app)
}

func TestSign_RefusesAnAppHoldingAnUnsignedFramework(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.app")
	kit := filepath.Join(app, "Contents", "Frameworks", "Kit.framework")
	appAt(t, app)
	frameworkAt(t, kit)

	err := fakemac.Sign(app, signature())

	if want := app + ": code object is not signed at all\nIn subcomponent: " + kit; err == nil || err.Error() != want {
		t.Errorf("Sign() of an app holding an unsigned framework = %v, want %q", err, want)
	}
}

func TestSign_ALinkToCodeIsSealedAsALink(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.app")
	appAt(t, app)
	link := filepath.Join(app, "Contents", "Resources", "bin", "kit")
	symlink(t, filepath.Join("..", "..", "MacOS", "Kit"), link)

	signed(t, app)
	verifiesDeep(t, m, app)

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join("..", "..", "MacOS", "Other"), link)
	if res := run(t, m, "codesign", "--verify", "--strict", app); res.OK() || res.Stderr != app+": a sealed resource is missing or invalid" {
		t.Errorf("codesign --verify of an app whose link leads elsewhere since = %+v, want its seal broken", res)
	}
}

func TestSign_TheSitRepShape(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "SitRep.app")
	cli := filepath.Join(app, "Contents", "Resources", "Plugin", "bin", "sitrep")
	notices := filepath.Join(app, "Contents", "Helpers", "SitRepNotices.app")
	appAt(t, app)
	code(t, cli)
	appAt(t, notices)

	unsignedNotices := fakemac.Sign(app, signature())
	signed(t, notices)
	unsignedCLI := fakemac.Sign(app, signature())
	signed(t, cli)
	signed(t, app)

	verifiesDeep(t, m, app)
	if want := "unsigned code at " + cli + ": Apple's notary service refuses it"; unsignedCLI == nil || unsignedCLI.Error() != want {
		t.Errorf("Sign() of SitRep.app before its CLI is signed = %v, want %q", unsignedCLI, want)
	}
	if want := app + ": code object is not signed at all\nIn subcomponent: " + notices; unsignedNotices == nil || unsignedNotices.Error() != want {
		t.Errorf("Sign() of SitRep.app before SitRepNotices.app is signed = %v, want %q", unsignedNotices, want)
	}
}

func TestCodesign_VerifyDeepChecksWhatANestedAppHolds(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.app")
	helper := filepath.Join(app, "Contents", "Helpers", "Bar.app")
	inner := filepath.Join(helper, "Contents", "Helpers", "bar-tool")
	appAt(t, app)
	appAt(t, helper)
	code(t, inner)
	if err := fakemac.Seal(helper, signature()); err != nil {
		t.Fatal(err)
	}
	signed(t, app)

	deep := run(t, m, "codesign", "--verify", "--strict", "--deep", app)

	if want := app + ": code object is not signed at all\nIn subcomponent: " + inner; deep.OK() || deep.Stderr != want {
		t.Errorf("codesign --verify --deep of an app holding an app sealed over unsigned code = %+v, want stderr %q", deep, want)
	}
}

func TestSign_RefusesAShapeTheMacDoesntModel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		arrange func(t *testing.T, home string) (signs string)
		want    func(home string) string
	}{
		{
			name: "an app without Contents",
			arrange: func(t *testing.T, home string) string {
				t.Helper()
				code(t, filepath.Join(home, "Kit.app", "MacOS", "Kit"))
				return filepath.Join(home, "Kit.app")
			},
			want: func(home string) string {
				return "fakemac doesn't model " + filepath.Join(home, "Kit.app") + ": a bundle without a Contents folder"
			},
		},
		{
			name: "a framework without versions",
			arrange: func(t *testing.T, home string) string {
				t.Helper()
				code(t, filepath.Join(home, "Kit.framework", "Kit"))
				return filepath.Join(home, "Kit.framework")
			},
			want: func(home string) string {
				return "fakemac doesn't model " + filepath.Join(home, "Kit.framework") + ": a framework without a Versions/Current link to a version's name"
			},
		},
		{
			name: "a plug-in inside an app",
			arrange: func(t *testing.T, home string) string {
				t.Helper()
				appAt(t, filepath.Join(home, "Kit.app"))
				write(t, filepath.Join(home, "Kit.app", "Contents", "PlugIns", "Kit.plugin", "Contents", "Info.plist"), "{}")
				return filepath.Join(home, "Kit.app")
			},
			want: func(home string) string {
				return "fakemac doesn't model " + filepath.Join(home, "Kit.app", "Contents", "PlugIns", "Kit.plugin") + ": a kind of bundle it doesn't simulate"
			},
		},
		{
			name: "a folder that's no bundle",
			arrange: func(t *testing.T, home string) string {
				t.Helper()
				code(t, filepath.Join(home, "build", "kit"))
				return filepath.Join(home, "build")
			},
			want: func(home string) string {
				return "fakemac doesn't model " + filepath.Join(home, "build") + ": a folder that's no bundle"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			path := tt.arrange(t, home)

			err := fakemac.Sign(path, signature())

			if err == nil || err.Error() != tt.want(home) {
				t.Errorf("Sign() of %s = %v, want %q", tt.name, err, tt.want(home))
			}
		})
	}
}

func TestCodesign_RefusesAPathThatIsntThere(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	missing := filepath.Join(m.Home, "Kit.app")
	want := missing + ": No such file or directory"

	err := fakemac.Sign(missing, signature())
	verified := run(t, m, "codesign", "--verify", "--strict", missing)

	if err == nil || err.Error() != want {
		t.Errorf("Sign() of a path that isn't there = %v, want %q", err, want)
	}
	if _, err := os.Lstat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused Sign() made %s: %v", missing, err)
	}
	if verified.OK() || verified.Stderr != want {
		t.Errorf("codesign --verify of a path that isn't there = %+v, want stderr %q", verified, want)
	}
}

func TestSign_RefusesAFileThatsNoBinary(t *testing.T) {
	t.Parallel()
	script := filepath.Join(t.TempDir(), "run.sh")
	write(t, script, "echo hi\n")

	err := fakemac.Sign(script, signature())

	if want := "fakemac doesn't model " + script + ": a file that's no binary, and press signs binaries and bundles"; err == nil || err.Error() != want {
		t.Errorf("Sign() of a script = %v, want %q", err, want)
	}
	if got := read(t, script); got != "echo hi\n" {
		t.Errorf("a script Sign() refused = %q, want it left alone", got)
	}
}

func TestSign_RefusesABundlesMainExecutableSignedByItself(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	app, kit := filepath.Join(home, "Kit.app"), filepath.Join(home, "Kit.framework")
	appAt(t, app)
	frameworkAt(t, kit)

	for _, main := range []string{filepath.Join(app, "Contents", "MacOS", "Kit"), filepath.Join(kit, "Versions", "A", "Kit")} {
		err := fakemac.Sign(main, signature())

		if want := "fakemac doesn't model " + main + ": sign the bundle, not its main executable"; err == nil || err.Error() != want {
			t.Errorf("Sign() of a main executable by itself = %v, want %q", err, want)
		}
	}
}

func TestCodesign_APartSignedAgainAfterTheAppBreaksItsSeal(t *testing.T) {
	t.Parallel()
	for _, part := range []string{filepath.Join("Helpers", "Bar.app"), filepath.Join("Helpers", "bar-tool")} {
		t.Run(part, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "Kit.app")
			nested := filepath.Join(app, "Contents", part)
			appAt(t, app)
			if filepath.Ext(nested) == ".app" {
				appAt(t, nested)
			} else {
				code(t, nested)
			}
			signed(t, nested)
			signed(t, app)

			signed(t, nested)

			want := app + ": nested code is modified or invalid"
			for _, argv := range [][]string{{"codesign", "--verify", app}, {"codesign", "--verify", "--strict", "--deep", app}} {
				if res := run(t, m, argv...); res.OK() || res.Stderr != want {
					t.Errorf("%s after %s was signed again, alike = %+v, want stderr %q", strings.Join(argv[:len(argv)-1], " "), part, res, want)
				}
			}
		})
	}
}

func TestSign_RefusesAnyUnsignedFileInACodeFolder(t *testing.T) {
	t.Parallel()
	for _, file := range []string{
		filepath.Join("MacOS", "run.sh"),
		filepath.Join("Helpers", "notes.txt"),
		filepath.Join("Frameworks", "libkit.dylib"),
		filepath.Join("PlugIns", "kit-plugin"),
		filepath.Join("XPCServices", "kit-service"),
		filepath.Join("Library", "LoginItems", "kit-login"),
	} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "Kit.app")
			appAt(t, app)
			write(t, filepath.Join(app, "Contents", file), "not code\n")

			refused(t, m, app, app+": code object is not signed at all\nIn subcomponent: "+filepath.Join(app, "Contents", file))
		})
	}
}

func TestSign_RefusesUnsignedCodeTheNotaryServiceWould(t *testing.T) {
	t.Parallel()
	for _, part := range []string{
		filepath.Join("Resources", "bin", "kit"),
		filepath.Join("SharedSupport", "kit"),
		filepath.Join("Library", "Tools", "kit"),
		filepath.Join("Resources", "Bar.app"),
	} {
		t.Run(part, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "Kit.app")
			nested := filepath.Join(app, "Contents", part)
			appAt(t, app)
			if filepath.Ext(nested) == ".app" {
				appAt(t, nested)
			} else {
				code(t, nested)
			}

			refused(t, m, app, "unsigned code at "+nested+": Apple's notary service refuses it")
		})
	}
}

func TestCodesign_RefusesABundleRootHoldingWhatItsSealLeavesOut(t *testing.T) {
	t.Parallel()
	t.Run("an app", func(t *testing.T) {
		t.Parallel()
		m := fakemac.New(t, t.TempDir())
		app := filepath.Join(m.Home, "Kit.app")
		appAt(t, app)
		write(t, filepath.Join(app, "extra"), "x")
		want := app + ": unsealed contents present in the bundle root"

		if err := fakemac.Sign(app, signature()); err == nil || err.Error() != want {
			t.Errorf("Sign() of an app whose root holds a file = %v, want %q", err, want)
		}
		if err := os.Remove(filepath.Join(app, "extra")); err != nil {
			t.Fatal(err)
		}
		signed(t, app)
		write(t, filepath.Join(app, "extra"), "x")
		for _, argv := range [][]string{{"codesign", "--verify", app}, {"codesign", "--verify", "--strict", app}} {
			if res := run(t, m, argv...); res.OK() || res.Stderr != want {
				t.Errorf("%s once its root holds a file = %+v, want stderr %q", strings.Join(argv[:len(argv)-1], " "), res, want)
			}
		}
	})
	t.Run("a framework", func(t *testing.T) {
		t.Parallel()
		m := fakemac.New(t, t.TempDir())
		app := filepath.Join(m.Home, "Kit.app")
		kit := filepath.Join(app, "Contents", "Frameworks", "Kit.framework")
		appAt(t, app)
		frameworkAt(t, kit)
		signed(t, kit)
		write(t, filepath.Join(kit, "extra"), "x")

		err := fakemac.Sign(kit, signature())

		if want := kit + ": unsealed contents present in the root directory of an embedded framework"; err == nil || err.Error() != want {
			t.Errorf("Sign() of a framework whose top holds a file = %v, want %q", err, want)
		}
		refused(t, m, app, app+": unsealed contents present in the root directory of an embedded framework\nIn subcomponent: "+kit)
	})
}

func TestCodesign_StrictRefusesALinkOutOfTheBundleOrNowhere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		target string
		want   string
	}{
		{name: "absolute", target: "/usr/bin/true", want: "invalid destination for symbolic link in bundle"},
		{name: "out of the bundle", target: filepath.Join("..", "..", "..", "outside"), want: "invalid destination for symbolic link in bundle"},
		{name: "leading nowhere", target: "nothing-here", want: "No such file or directory"},
		{name: "inside the bundle", target: filepath.Join("..", "MacOS", "Kit")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "Kit.app")
			appAt(t, app)
			write(t, filepath.Join(m.Home, "outside"), "x")
			symlink(t, tt.target, filepath.Join(app, "Contents", "Resources", "link"))
			signed(t, app)

			plain := run(t, m, "codesign", "--verify", app)
			strict := run(t, m, "codesign", "--verify", "--strict", "--deep", app)

			if !plain.OK() {
				t.Errorf("codesign --verify of an app holding a link %s = %+v, want it verified", tt.name, plain)
			}
			if want := app + ": " + tt.want; strict.OK() != (tt.want == "") || (tt.want != "" && strict.Stderr != want) {
				t.Errorf("codesign --verify --strict of an app holding a link %s = %+v, want stderr %q", tt.name, strict, want)
			}
		})
	}
}

func TestSign_ReadsAnInfoPlistInXML(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.app")
	write(t, filepath.Join(app, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleExecutable</key><string>kit-main</string></dict></plist>`)
	code(t, filepath.Join(app, "Contents", "MacOS", "kit-main"))

	signed(t, app)
	verifiesDeep(t, m, app)
}

func TestSign_RefusesAnInfoPlistItCantRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		plist string
		want  string
	}{
		{name: "none", want: "a bundle without Contents/Info.plist"},
		{name: "not a plist", plist: "not a plist", want: "a bundle whose Contents/Info.plist can't be read: "},
		{name: "not a dict", plist: `["Kit"]`, want: "a bundle whose Contents/Info.plist holds no dict"},
		{name: "a number", plist: `{"CFBundleExecutable": 1}`, want: "a bundle whose Contents/Info.plist names no file's name as its CFBundleExecutable"},
		{name: "a path", plist: `{"CFBundleExecutable": "bin/kit"}`, want: "a bundle whose Contents/Info.plist names no file's name as its CFBundleExecutable"},
		{name: "out of the folder", plist: `{"CFBundleExecutable": ".."}`, want: "a bundle whose Contents/Info.plist names no file's name as its CFBundleExecutable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			app := filepath.Join(t.TempDir(), "Kit.app")
			code(t, filepath.Join(app, "Contents", "MacOS", "Kit"))
			if tt.plist != "" {
				write(t, filepath.Join(app, "Contents", "Info.plist"), tt.plist)
			}

			err := fakemac.Sign(app, signature())

			if want := "fakemac doesn't model " + app + ": " + tt.want; err == nil || !strings.HasPrefix(err.Error(), want) {
				t.Errorf("Sign() of an app whose Info.plist is %s = %v, want %q", tt.name, err, want)
			}
		})
	}
}

func TestSign_ReadsABundlesKindInAnyCase(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "Kit.APP")
	appAt(t, app)

	signed(t, app)

	verifiesDeep(t, m, app)
	if _, err := os.Stat(filepath.Join(app, "Contents", "_CodeSignature", "fake.json")); err != nil {
		t.Errorf("Kit.APP, signed, holds no record where an app does: %v", err)
	}
}

func TestSign_RefusesAKindOfBundleTheMacDoesntModel(t *testing.T) {
	t.Parallel()
	for _, plist := range []string{
		filepath.Join("Kit.component", "Contents", "Info.plist"),
		filepath.Join("Kit.vst3", "Contents", "Info.plist"),
		filepath.Join("Kit.dext", "Info.plist"),
		filepath.Join("Kit.driver", "Contents", "Info.plist"),
		filepath.Join("Kit.service", "Resources", "Info.plist"),
		filepath.Join("Kit.Plugin", "Contents", "Info.plist"),
	} {
		t.Run(plist, func(t *testing.T) {
			t.Parallel()
			app := filepath.Join(t.TempDir(), "Kit.app")
			appAt(t, app)
			write(t, filepath.Join(app, "Contents", "PlugIns", plist), "{}")
			bundle := filepath.Join(app, "Contents", "PlugIns", strings.Split(plist, string(filepath.Separator))[0])

			err := fakemac.Sign(app, signature())

			want := "fakemac doesn't model " + bundle + ": a kind of bundle it doesn't simulate"
			if filepath.Ext(bundle) == ".dext" {
				want = "fakemac doesn't model " + bundle + ": a folder that's no bundle, in a folder of code"
			}
			if err == nil || err.Error() != want {
				t.Errorf("Sign() of an app holding %s = %v, want %q", bundle, err, want)
			}
		})
	}
}

func TestSign_RefusesAFrameworkWithoutAnInfoPlist(t *testing.T) {
	t.Parallel()
	kit := filepath.Join(t.TempDir(), "Kit.framework")
	frameworkAt(t, kit)
	if err := os.Remove(filepath.Join(kit, "Versions", "A", "Resources", "Info.plist")); err != nil {
		t.Fatal(err)
	}

	err := fakemac.Sign(kit, signature())

	if want := "fakemac doesn't model " + kit + ": a bundle without Versions/A/Resources/Info.plist"; err == nil || err.Error() != want {
		t.Errorf("Sign() of a framework without an Info.plist = %v, want %q", err, want)
	}
}
