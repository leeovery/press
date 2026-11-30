package config_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

// Schema 1 files as press_test.py has them, with made-up identifiers.
const (
	stitch1 = `name = "stitch"

[binary]
identifier = "com.example.stitch"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X example.com/stitch/internal/buildinfo.Stamp={version}" -o {out} ./cmd/stitch'
version = "{version}"

[package]
name = "stitch_{version}_{os}_{arch}.tar.gz"
checksums = "stitch_{version}_checksums.txt"
`
	kit1 = `name = "kit"

[[app]]
path = "kit.app"
identifier = "com.example.kit"
build = [
  "go run ./cmd/kitapp {out} {version} {team}",
  "swiftc -O -target arm64-apple-macos12 -o {temp}/arm64 internal/macapp/kit.swift",
]

[binary]
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X main.version={version}" -o {out} ./cmd/kit'
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"

[tap]
kind = "formula"
`
	mint1 = `name = "mint"

[binary]
identifier = "com.example.mint"
targets = ["darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X mint/internal/buildinfo.Version={version}" -o {out} ./cmd/mint'
version = "{version}"
version_flags = "--version --plain"

[package]
name = "mint_{version}_{os}_{arch}.tar.gz"
checksums = "mint_{version}_checksums.txt"

[tap]
kind = "formula"
`
	sitrep1 = `name = "sitrep"

[[app]]
path = "SitRep.app"
identifier = "com.example.sitrep"
entitlements = "app/SitRep.entitlements"
build = ["app/bundle {dir} {version}"]

[[app.inside]]
path = "Contents/Resources/Plugin/bin/sitrep"
identifier = "com.example.sitrep.cli"
entitlements = "app/CLI.entitlements"

[[app.inside]]
path = "Contents/Helpers/SitRepNotices.app"
identifier = "com.example.sitrep.notices"

[package]
name = "SitRep-{version}.zip"

[tap]
kind = "cask"
`
	ferry1 = `name = "Ferry"

[appstore]
project = "Ferry.xcodeproj"
scheme = "Ferry"
internal_only = true
`
)

// projects are the projects testdata holds in both schemas.
var projects = []string{"kit", "mint", "sitrep", "spaceman", "stitch", "switchboard", "ferry"}

func TestLoadProject_ReadsEachV1File(t *testing.T) {
	t.Parallel()
	describes := map[string]string{
		"kit":         "kit.app; kit for darwin/arm64, darwin/amd64; formula",
		"mint":        "mint for darwin/arm64, darwin/amd64, linux/arm64, linux/amd64; formula",
		"sitrep":      "SitRep.app; cask",
		"spaceman":    "Spaceman.app; cask",
		"stitch":      "stitch for darwin/arm64, darwin/amd64; formula",
		"switchboard": "Switchboard.app; switchboard for darwin/arm64, darwin/amd64; formula",
		"ferry":       "Ferry.xcodeproj, scheme Ferry; TestFlight, internal testing only",
	}
	for _, name := range projects {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := filepath.Join("testdata", "v1", name+".toml")

			p := load(t, source)

			if p.Schema != 1 || p.Source != source || p.Describe() != describes[name] {
				t.Errorf("LoadProject(%s) = schema %d, source %q, %q, want schema 1, %q, %q", source, p.Schema, p.Source, p.Describe(), source, describes[name])
			}
		})
	}
}

func TestLoadProject_ReadsEachV2File(t *testing.T) {
	t.Parallel()
	darwin := []config.Target{{OS: "darwin", Arch: "arm64"}, {OS: "darwin", Arch: "amd64"}}
	formula := func(token string) config.Outputs {
		return config.Outputs{Formula: &config.TapOutput{Kind: config.TapKindFormula, Token: token, Template: "packaging/homebrew/" + token + ".rb"}}
	}
	cask := func(token string) config.Outputs {
		return config.Outputs{Cask: &config.TapOutput{Kind: config.TapKindCask, Token: token, Template: "packaging/homebrew/" + token + ".rb"}}
	}
	version := []string{"--version"}
	mints := []config.Bookkeeping{{Path: "CHANGELOG.md"}, {Path: ".mint.toml"}}
	mintsAnd := func(path, line string) []config.Bookkeeping {
		return append(slices.Clone(mints), config.Bookkeeping{Path: path, Line: line})
	}
	want := map[string]config.Project{
		"kit": {
			Name: "kit", Process: "go-tool", Bookkeeping: mints,
			Apps: []config.App{{
				Path: "kit.app", Identifier: "com.example.kit",
				Build: []string{
					"go run ./cmd/kitapp {out} {version} {team}",
					"swiftc -O -target arm64-apple-macos12 -o {temp}/kit-arm64 internal/macapp/kit.swift",
					"swiftc -O -target x86_64-apple-macos12 -o {temp}/kit-x86_64 internal/macapp/kit.swift",
					"lipo -create -output {out}/Contents/MacOS/kit {temp}/kit-arm64 {temp}/kit-x86_64",
				},
			}},
			Binary: &config.Binary{
				Kind: config.BinaryKindGo, Identifier: "com.example.kit.cli", Targets: darwin,
				Build:   `go build -trimpath -ldflags "-s -w -X main.version={version}" -o {out} ./cmd/kit`,
				Version: "kit version {version}", VersionFlags: version,
			},
			Package: &config.Package{Name: "kit_{version}_{os}_{arch}.tar.gz", Checksums: "kit_{version}_checksums.txt"},
			Outputs: formula("kit"),
		},
		"mint": {
			Name: "mint", Process: "go-tool", Bookkeeping: mints,
			Binary: &config.Binary{
				Kind: config.BinaryKindGo, Identifier: "com.example.mint",
				Targets: []config.Target{{OS: "darwin", Arch: "arm64"}, {OS: "darwin", Arch: "amd64"}, {OS: "linux", Arch: "arm64"}, {OS: "linux", Arch: "amd64"}},
				Build:   `go build -trimpath -ldflags "-s -w -X mint/internal/buildinfo.Version={version}" -o {out} ./cmd/mint`,
				Version: "{version}", VersionFlags: []string{"--version", "--plain"},
			},
			Package: &config.Package{Name: "mint_{version}_{os}_{arch}.tar.gz", Checksums: "mint_{version}_checksums.txt"},
			Outputs: formula("mint"),
		},
		"sitrep": {
			Name: "sitrep", Process: "mac-app", Bookkeeping: mintsAnd(".claude-plugin/plugin.json", `"version": "{version}"`),
			Apps: []config.App{{
				Path: "SitRep.app", Identifier: "com.example.sitrep", Entitlements: "app/SitRep.entitlements",
				Build: []string{"app/bundle {dir} {version}"},
				Inside: []config.Part{
					{Path: "Contents/Resources/Plugin/bin/sitrep", Identifier: "com.example.sitrep.cli", Entitlements: "app/CLI.entitlements"},
					{Path: "Contents/Helpers/SitRepNotices.app", Identifier: "com.example.sitrep.notices"},
				},
			}},
			Package: &config.Package{Name: "SitRep-{version}.zip"},
			Outputs: cask("sitrep"),
		},
		"spaceman": {
			Name: "spaceman", Process: "mac-app", Bookkeeping: mintsAnd("Spaceman.xcodeproj/project.pbxproj", "MARKETING_VERSION = {version};"),
			Apps: []config.App{{
				Path: "Spaceman.app", Identifier: "com.example.Spaceman", Entitlements: "Spaceman/Spaceman.entitlements",
				Build: []string{"scripts/bundle {dir} {version} {temp}"},
			}},
			Package: &config.Package{Name: "Spaceman-{version}.zip"},
			Outputs: cask("spaceman"),
		},
		"stitch": {
			Name: "stitch", Process: "go-tool", Bookkeeping: mints,
			Binary: &config.Binary{
				Kind: config.BinaryKindGo, Identifier: "com.example.stitch", Targets: darwin,
				Build:   `go build -trimpath -ldflags "-s -w -X github.com/leeovery/stitch/internal/buildinfo.Stamp={version}" -o {out} ./cmd/stitch`,
				Version: "{version}", VersionFlags: version,
			},
			Package: &config.Package{Name: "stitch_{version}_{os}_{arch}.tar.gz", Checksums: "stitch_{version}_checksums.txt"},
			Outputs: formula("stitch"),
		},
		"switchboard": {
			Name: "switchboard", Process: "go-tool", Bookkeeping: mints,
			Apps: []config.App{{
				Path: "Switchboard.app", Identifier: "com.example.switchboard.notify",
				Build: []string{"scripts/notify-app {dir} {version} --release"},
				Embed: "internal/notify/app/Switchboard.app.zip",
			}},
			Binary: &config.Binary{
				Kind: config.BinaryKindGo, Identifier: "com.example.switchboard", Targets: darwin,
				Build:   `go build -trimpath -tags notifyapp -ldflags "-s -w -X main.version={version}" -o {out} ./cmd/switchboard`,
				Tags:    []string{"notifyapp"},
				Version: "switchboard version {version}", VersionFlags: version,
			},
			Package: &config.Package{Name: "switchboard_{version}_{os}_{arch}.tar.gz", Checksums: "switchboard_{version}_checksums.txt"},
			Outputs: formula("switchboard"),
		},
		"ferry": {
			Name:            "Ferry",
			Process:         "ios-app",
			Bookkeeping:     mintsAnd("Config/Ferry.xcconfig", "MARKETING_VERSION = {version}"),
			WorktreeInclude: []string{"Config/Local.xcconfig"},
			Xcode:           &config.Xcode{Project: "Ferry.xcodeproj", Scheme: "Ferry", Platform: config.PlatformIOS},
			Outputs:         config.Outputs{TestFlight: &config.TestFlight{InternalOnly: true}},
		},
		"press": {
			Name: "press", Process: "go-tool", Bookkeeping: mints,
			Binary: &config.Binary{
				Kind: config.BinaryKindGo, Identifier: "com.example.press", Targets: darwin,
				Build:   `go build -trimpath -ldflags "-s -w -X github.com/leeovery/press/internal/buildinfo.Version={version}" -o {out} ./cmd/press`,
				Version: "press version {version}", VersionFlags: version,
			},
			Package: &config.Package{Name: "press_{version}_{os}_{arch}.tar.gz", Checksums: "press_{version}_checksums.txt"},
			Outputs: formula("press"),
		},
	}
	for _, name := range append(slices.Clone(projects), "press") {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := filepath.Join("testdata", "v2", name+".toml")
			w := want[name]
			w.Schema, w.Source, w.Tag = 2, source, "v{version}"

			got := load(t, source)

			if !reflect.DeepEqual(got, w) {
				t.Errorf("LoadProject(%s) =\n%s\nwant\n%s", source, show(got), show(w))
			}
		})
	}
}

func TestLoadProject_ReadsTheProcessKeys(t *testing.T) {
	t.Parallel()
	stitch := strings.Replace(read(t, filepath.Join("testdata", "v2", "stitch.toml")), "process = \"go-tool\"\nbookkeeping = [\"CHANGELOG.md\", \".mint.toml\"]\n", "", 1)
	with := func(keys string) string {
		return strings.Replace(stitch, "name = \"stitch\"\n", "name = \"stitch\"\n"+keys, 1)
	}
	tests := []struct {
		name            string
		text            string
		wantProcess     string
		wantWorkflows   []config.Workflow
		wantTag         string
		wantBookkeeping []config.Bookkeeping
	}{
		{name: "a named process", text: with("process = \"go-tool\"\n"), wantProcess: "go-tool", wantTag: "v{version}"},
		{
			name: "the project's own workflows, in the file's order",
			text: with("[workflows]\nprepare = [\"build\", \"sign\", \"keep\"]\ncheck = [\"build\", \"verify\"]\n"),
			wantWorkflows: []config.Workflow{
				{Name: "prepare", Blocks: []config.Block{config.BlockBuild, config.BlockSign, config.BlockKeep}},
				{Name: "check", Blocks: []config.Block{config.BlockBuild, config.BlockVerify}},
			},
			wantTag: "v{version}",
		},
		{name: "a tag of its own", text: with("tag = \"release/{version}\"\n"), wantTag: "release/{version}"},
		{
			name:            "bookkeeping, whole and by its line",
			text:            with("bookkeeping = [\"CHANGELOG.md\", { path = \"VERSION\", line = \"version {version}\" }, \"docs\"]\n"),
			wantTag:         "v{version}",
			wantBookkeeping: []config.Bookkeeping{{Path: "CHANGELOG.md"}, {Path: "VERSION", Line: "version {version}"}, {Path: "docs"}},
		},
		{
			name:            "bookkeeping as an array of tables",
			text:            stitch + "[[bookkeeping]]\npath = \"VERSION\"\nline = \"version {version}\"\n[[bookkeeping]]\npath = \"app/VERSION\"\nline = \"VERSION = {version}\"\n",
			wantTag:         "v{version}",
			wantBookkeeping: []config.Bookkeeping{{Path: "VERSION", Line: "version {version}"}, {Path: "app/VERSION", Line: "VERSION = {version}"}},
		},
		{
			name:            "bookkeeping of tables alone, inline",
			text:            with("bookkeeping = [{ path = \"VERSION\", line = \"VERSION = {version}\" }]\n"),
			wantTag:         "v{version}",
			wantBookkeeping: []config.Bookkeeping{{Path: "VERSION", Line: "VERSION = {version}"}},
		},
		{
			name:            "a folder with a / after it, as the folder",
			text:            with("bookkeeping = [\"docs/\", \"CHANGELOG.md\"]\n"),
			wantTag:         "v{version}",
			wantBookkeeping: []config.Bookkeeping{{Path: "docs"}, {Path: "CHANGELOG.md"}},
		},
		{name: "bookkeeping empty, as none", text: with("bookkeeping = []\n"), wantTag: "v{version}"},
		{name: "none of them, so no process", text: stitch, wantTag: "v{version}"},
		{name: "schema 1, which has none", text: stitch1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p, err := config.LoadProject("t", []byte(tt.text))

			if err != nil {
				t.Fatalf("LoadProject() error = %v", err)
			}
			if p.Process != tt.wantProcess || !reflect.DeepEqual(p.Workflows, tt.wantWorkflows) || p.Tag != tt.wantTag || !reflect.DeepEqual(p.Bookkeeping, tt.wantBookkeeping) {
				t.Errorf("LoadProject() = process %q, workflows %+v, tag %q, bookkeeping %+v\nwant process %q, workflows %+v, tag %q, bookkeeping %+v",
					p.Process, p.Workflows, p.Tag, p.Bookkeeping, tt.wantProcess, tt.wantWorkflows, tt.wantTag, tt.wantBookkeeping)
			}
		})
	}
}

func TestLoadProject_V1AndV2OfOneProjectAgree(t *testing.T) {
	t.Parallel()
	for _, name := range projects {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v1 := load(t, filepath.Join("testdata", "v1", name+".toml"))
			v2 := load(t, filepath.Join("testdata", "v2", name+".toml"))

			if a, b := comparable(v1), comparable(v2); !reflect.DeepEqual(a, b) {
				t.Errorf("%s's schema 1 file reads as\n%s\nand its schema 2 file as\n%s", name, show(a), show(b))
			}
		})
	}
}

func TestLoadProject_AV1AppStoreProjectArchivesInTheCheckout(t *testing.T) {
	t.Parallel()
	v1 := load(t, filepath.Join("testdata", "v1", "ferry.toml"))
	v2 := load(t, filepath.Join("testdata", "v2", "ferry.toml"))

	if !v1.BuildInCheckout || v1.WorktreeInclude != nil {
		t.Errorf("schema 1 Ferry: BuildInCheckout %v, WorktreeInclude %q, want true and none", v1.BuildInCheckout, v1.WorktreeInclude)
	}
	if v2.BuildInCheckout {
		t.Error("schema 2 Ferry: BuildInCheckout true, want false: it archives in a worktree")
	}
}

func TestLoadProject_EveryRouteRefusesANameThatCantNameAFolder(t *testing.T) {
	t.Parallel()
	ferry2 := read(t, filepath.Join("testdata", "v2", "ferry.toml"))
	kit2 := read(t, filepath.Join("testdata", "v2", "kit.toml"))
	tests := []struct {
		name, text, old string
	}{
		{name: "schema 1, a Mac release", text: stitch1, old: `name = "stitch"`},
		{name: "schema 1, an App Store project", text: ferry1, old: `name = "Ferry"`},
		{name: "schema 2, a Mac release", text: kit2, old: `name = "kit"`},
		{name: "schema 2, an App Store project", text: ferry2, old: `name = "Ferry"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			refused(t, strings.Replace(tt.text, tt.old, `name = "../../Desktop"`, 1), "t: name must be letters, digits, ., _ and - only", "")
		})
	}
}

func TestLoadProject_V1KeepsTheAppPathsThePythonPressAccepted(t *testing.T) {
	t.Parallel()
	text := strings.Replace(sitrep1, `entitlements = "app/SitRep.entitlements"`, `entitlements = "/etc/x.plist"`, 1)

	p, err := config.LoadProject("t", []byte(text))

	if err != nil || p.Apps[0].Entitlements != "/etc/x.plist" {
		t.Errorf("schema 1 with entitlements outside the repository = %v, %v, want them read as the Python press read them", p.Apps, err)
	}
}

func TestLoadProject_AV1TapIsPatchedAsItIsInTheTap(t *testing.T) {
	t.Parallel()
	p, err := config.LoadProject("t", []byte(kit1+"repo = \"example/homebrew-other\"\n"))
	if err != nil {
		t.Fatal(err)
	}

	want := config.TapOutput{Kind: config.TapKindFormula, Token: "kit"}
	if p.Outputs.Formula == nil || *p.Outputs.Formula != want {
		t.Errorf("schema 1 [tap] with another repo reads as %+v, want %+v: the account's tap, with no template", p.Outputs.Formula, want)
	}
}

func TestLoadProject_RefusesV1(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		text     string
		wantWhat string
		wantFix  string
	}{
		{name: "unknown key", text: "colour = \"red\"\n" + stitch1, wantWhat: "t: unknown key colour"},
		{name: "the first of two unknown keys, in the file", text: "zone = \"x\"\nalpha = \"y\"\n" + stitch1, wantWhat: "t: unknown key zone"},
		{name: "the first of two unknown keys in a table", text: strings.Replace(stitch1, "[binary]", "[binary]\nzone = 1\nalpha = 2", 1), wantWhat: "t: unknown key binary.zone"},
		{name: "the first of two unknown keys, quoted", text: "\"a b\" = 1\nzzz = 2\n" + stitch1, wantWhat: "t: unknown key a b"},
		{name: "unknown binary key", text: strings.Replace(stitch1, "[binary]", "[binary]\nsigned = false", 1), wantWhat: "t: unknown key binary.signed"},
		{name: "name", text: strings.Replace(stitch1, `"stitch"`, `"st itch"`, 1), wantWhat: "t: name must be letters, digits, ., _ and - only"},
		{name: "no target", text: strings.Replace(stitch1, `["darwin/arm64", "darwin/amd64"]`, `["windows/amd64"]`, 1), wantWhat: "t: binary.targets must be distinct os/arch pairs among darwin/amd64, darwin/arm64, linux/amd64, linux/arm64"},
		{name: "a target twice", text: strings.Replace(stitch1, `"darwin/amd64"]`, `"darwin/arm64"]`, 1), wantWhat: "t: binary.targets must be distinct os/arch pairs among darwin/amd64, darwin/arm64, linux/amd64, linux/arm64"},
		{name: "template", text: strings.Replace(stitch1, "-o {out}", "-o {output}", 1), wantWhat: "t: binary.build has {output}, which isn't one of {arch}, {dir}, {os}, {out}, {team}, {temp}, {version}"},
		{name: "app template", text: strings.Replace(kit1, "{team}", "{os}", 1), wantWhat: "t: app[0].build has {os}, which isn't one of {dir}, {out}, {team}, {temp}, {version}"},
		{name: "package suffix", text: strings.Replace(stitch1, ".tar.gz", ".tgz", 1), wantWhat: "t: package.name must end in .tar.gz or .zip"},
		{name: "os without arch", text: strings.Replace(stitch1, "_{arch}", "", 1), wantWhat: "t: package.name names an archive a target with both {os} and {arch}"},
		{name: "one archive, two targets", text: strings.Replace(stitch1, "_{os}_{arch}", "", 1), wantWhat: "t: one archive can't hold a binary for each of 2 targets", wantFix: "put {os} and {arch} in package.name"},
		{name: "nothing", text: "name = \"x\"\n[package]\nname = \"x.zip\"\n", wantWhat: "t: nothing to build", wantFix: "give an [[app]], a [binary], or both; or an [appstore]"},
		{name: "app path", text: strings.Replace(sitrep1, `path = "SitRep.app"`, `path = "SitRep"`, 1), wantWhat: "t: app[0].path must name an app, as Widget.app"},
		{name: "formula needs both macs", text: strings.Replace(mint1, `"darwin/arm64", "darwin/amd64", `, "", 1), wantWhat: "t: a formula takes an archive for darwin/arm64 and one for darwin/amd64"},
		{name: "cask takes one", text: stitch1 + "[tap]\nkind = \"cask\"\n", wantWhat: "t: a cask takes one archive", wantFix: "drop {os} and {arch} from package.name"},
		{name: "tap kind", text: stitch1 + "[tap]\nkind = \"bottle\"\n", wantWhat: "t: tap.kind must be formula or cask"},
		{name: "inside path", text: strings.Replace(sitrep1, `path = "Contents/Helpers`, `path = "../Contents/Helpers`, 1), wantWhat: "t: app[0].inside.path must be a path inside the app"},
		{name: "two apps at a path", text: sitrep1 + "[[app]]\npath = \"SitRep.app\"\nidentifier = \"x\"\nbuild = []\n", wantWhat: "t: two apps share a path"},
		{name: "a package", text: ferry1 + "[package]\nname = \"Ferry.zip\"\n", wantWhat: "t: [appstore] ships an app to App Store Connect, and [package] a Mac release: a project is one or the other"},
		{name: "an app and a tap", text: ferry1 + "[[app]]\npath = \"F.app\"\nidentifier = \"f\"\nbuild = [\"x\"]\n[tap]\nkind = \"cask\"\n", wantWhat: "t: [appstore] ships an app to App Store Connect, and [[app]], [tap] a Mac release: a project is one or the other"},
		{name: "a binary", text: strings.Replace(stitch1, `name = "stitch"`, "name = \"stitch\"\n[appstore]\nproject = \"S.xcodeproj\"\nscheme = \"S\"", 1), wantWhat: "t: [appstore] ships an app to App Store Connect, and [binary], [package] a Mac release: a project is one or the other"},
		{name: "internal_only a string", text: strings.Replace(ferry1, "internal_only = true", `internal_only = "yes"`, 1), wantWhat: "t: appstore.internal_only must be true or false"},
		{name: "no scheme", text: strings.Replace(ferry1, "scheme = \"Ferry\"\n", "", 1), wantWhat: "t: appstore.scheme is required"},
		{name: "not a project", text: strings.Replace(ferry1, `"Ferry.xcodeproj"`, `"Ferry.xcworkspace"`, 1), wantWhat: "t: appstore.project must name an Xcode project in the repository, as App.xcodeproj"},
		{name: "outside the repository", text: strings.Replace(ferry1, `"Ferry.xcodeproj"`, `"../Ferry.xcodeproj"`, 1), wantWhat: "t: appstore.project must name an Xcode project in the repository, as App.xcodeproj"},
		{name: "unknown appstore key", text: ferry1 + "workspace = \"W\"\n", wantWhat: "t: unknown key appstore.workspace"},
		{name: "a Mac project with no package", text: strings.Split(stitch1, "[package]")[0], wantWhat: "t: package is required"},
		{name: "nothing at all", text: "name = \"x\"\n", wantWhat: "t: nothing to build", wantFix: "give an [[app]], a [binary], or both; or an [appstore]"},
		{name: "a string that's empty", text: strings.Replace(stitch1, `identifier = "com.example.stitch"`, `identifier = ""`, 1), wantWhat: "t: binary.identifier must be a string, not empty"},
		{name: "a list of numbers", text: strings.Replace(stitch1, `["darwin/arm64", "darwin/amd64"]`, "[1, 2]", 1), wantWhat: "t: binary.targets must be a list of strings"},
		{name: "a table given a string", text: "name = \"x\"\npackage = \"x.zip\"\n", wantWhat: "t: package must be a table"},
		{name: "an app given a table", text: "name = \"x\"\n[app]\npath = \"x.app\"\n", wantWhat: "t: app must be an array of tables, [[app]]"},
		{name: "an app with no identifier", text: "name = \"x\"\n[[app]]\npath = \"x.app\"\nbuild = []\n", wantWhat: "t: app.identifier is required"},
		{name: "a schema it doesn't read", text: "schema = 1\n" + stitch1, wantWhat: "t: schema must be 2; a .press.toml without one is schema 1"},
		{name: "not TOML", text: "[binary\n", wantWhat: "t: isn't TOML: line 2: expected '.' or ']' to end table name, but got '\\n' instead"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			refused(t, tt.text, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestLoadProject_RefusesV2(t *testing.T) {
	t.Parallel()
	kit := read(t, filepath.Join("testdata", "v2", "kit.toml"))
	sitrep := read(t, filepath.Join("testdata", "v2", "sitrep.toml"))
	ferry := read(t, filepath.Join("testdata", "v2", "ferry.toml"))
	keys := func(add string) string {
		return strings.Replace(kit, "process = \"go-tool\"\n", "process = \"go-tool\"\n"+add, 1)
	}
	bookkeeping := func(entries string) string {
		return strings.Replace(kit, `bookkeeping = ["CHANGELOG.md", ".mint.toml"]`, "bookkeeping = ["+entries+"]", 1)
	}
	const (
		paths  = "give each relative, inside the repository, with no .., glob or backslash"
		gitTag = "give one git takes, as v{version} or release/v{version}"
	)
	tests := []struct {
		name     string
		text     string
		wantWhat string
		wantFix  string
	}{
		{name: "unknown key", text: kit + "tokens = \"kit\"\n", wantWhat: "t: unknown key output.formula.tokens"},
		{name: "a named process and its own workflows", text: kit + "[workflows]\nprepare = [\"build\"]\n", wantWhat: "t: process names go-tool, and [workflows] writes the project's own: a project takes one or the other", wantFix: "keep process, to take go-tool whole, or [workflows], to write the project's own"},
		{name: "a workflow of its own with a block press hasn't", text: strings.Replace(kit, "process = \"go-tool\"\n", "", 1) + "[workflows]\nprepare = [\"build\", \"deploy\"]\n", wantWhat: "t: workflows.prepare holds deploy, which isn't one of press's blocks: build, sign, notarise, staple, verify, package, sum, keep, archive, github-release, tap, testflight"},
		{name: "[workflows] holding none", text: strings.Replace(kit, "process = \"go-tool\"\n", "", 1) + "[workflows]\n", wantWhat: "t: workflows holds no workflow", wantFix: `give it one, as prepare = ["build", "sign"]`},
		{name: "a tag without {version}", text: keys("tag = \"v1\"\n"), wantWhat: "t: tag must hold {version} exactly once, as v{version}"},
		{name: "a tag with {version} twice", text: keys("tag = \"{version}-{version}\"\n"), wantWhat: "t: tag must hold {version} exactly once, as v{version}"},
		{name: "a tag with a character outside the rule", text: keys("tag = \"v {version}\"\n"), wantWhat: "t: tag is v {version}, and beside {version} a tag holds only letters, digits, ., _, / and -"},
		{name: "a tag starting with -", text: keys("tag = \"-{version}\"\n"), wantWhat: "t: tag -{version} starts with -, which git reads as an option", wantFix: gitTag},
		{name: "a tag starting with /", text: keys("tag = \"/v{version}\"\n"), wantWhat: "t: tag /v{version} starts with /, an empty folder", wantFix: gitTag},
		{name: "a tag holding //", text: keys("tag = \"release//{version}\"\n"), wantWhat: "t: tag release//{version} holds //, an empty folder", wantFix: gitTag},
		{name: "a tag holding ..", text: keys("tag = \"v..{version}\"\n"), wantWhat: "t: tag v..{version} holds .., which git reads as a range", wantFix: gitTag},
		{name: "a tag with a part starting with .", text: keys("tag = \"release/.{version}\"\n"), wantWhat: "t: tag release/.{version} has a part starting with ., which git refuses", wantFix: gitTag},
		{name: "a tag ending with /", text: keys("tag = \"{version}/\"\n"), wantWhat: "t: tag {version}/ ends with /, an empty folder", wantFix: gitTag},
		{name: "a tag ending with .", text: keys("tag = \"v{version}.\"\n"), wantWhat: "t: tag v{version}. ends with ., which git refuses", wantFix: gitTag},
		{name: "a tag ending with .lock", text: keys("tag = \"v{version}.lock\"\n"), wantWhat: "t: tag v{version}.lock ends with .lock, which git keeps for its locks", wantFix: gitTag},
		{name: "bookkeeping not a list", text: strings.Replace(kit, `["CHANGELOG.md", ".mint.toml"]`, `"CHANGELOG.md"`, 1), wantWhat: "t: bookkeeping must be a list of paths, or of { path, line } tables"},
		{name: "a bookkeeping entry neither a path nor a table", text: bookkeeping(`"CHANGELOG.md", 2`), wantWhat: "t: bookkeeping must be a list of paths, or of { path, line } tables"},
		{name: "a bookkeeping path absolute", text: bookkeeping(`"/Users/someone/CHANGELOG.md"`), wantWhat: "t: bookkeeping holds /Users/someone/CHANGELOG.md, which isn't a path inside the repository", wantFix: paths},
		{name: "a bookkeeping path with ..", text: bookkeeping(`"docs/../../CHANGELOG.md"`), wantWhat: "t: bookkeeping holds docs/../../CHANGELOG.md, which isn't a path inside the repository", wantFix: paths},
		{name: "a bookkeeping glob", text: bookkeeping(`"docs/*.md"`), wantWhat: "t: bookkeeping holds docs/*.md, which isn't a path inside the repository", wantFix: paths},
		{name: "a bookkeeping path with a backslash", text: bookkeeping(`'foo\bar'`), wantWhat: `t: bookkeeping holds foo\bar, which isn't a path inside the repository`, wantFix: paths},
		{name: "a line pattern's path with a backslash", text: bookkeeping(`{ path = 'foo\bar', line = "VERSION = {version}" }`), wantWhat: `t: bookkeeping holds foo\bar, which isn't a path inside the repository`, wantFix: paths},
		{name: "a line pattern's path with ..", text: bookkeeping(`{ path = "../VERSION", line = "VERSION = {version}" }`), wantWhat: "t: bookkeeping holds ../VERSION, which isn't a path inside the repository", wantFix: paths},
		{name: "a bookkeeping path twice", text: bookkeeping(`"VERSION", { path = "VERSION", line = "VERSION = {version}" }`), wantWhat: "t: bookkeeping lists VERSION twice"},
		{name: "bookkeeping holding .press.toml", text: bookkeeping(`"CHANGELOG.md", ".press.toml"`), wantWhat: "t: bookkeeping lists .press.toml, and a change to it changes what's built", wantFix: "take .press.toml out of bookkeeping"},
		{name: "a bookkeeping table with another key", text: bookkeeping(`{ path = "VERSION", line = "VERSION = {version}", lines = 2 }`), wantWhat: "t: unknown key bookkeeping.lines"},
		{name: "a bookkeeping table without a path", text: bookkeeping(`{ line = "VERSION = {version}" }`), wantWhat: `t: bookkeeping's entry with line "VERSION = {version}" has no path`, wantFix: `name the file the line is in, as { path = "VERSION", line = "VERSION = {version}" }`},
		{name: "a bookkeeping table without a line", text: bookkeeping(`{ path = "VERSION" }`), wantWhat: "t: bookkeeping's entry for VERSION has no line", wantFix: `write a file that may change whole as its path alone, "VERSION"`},
		{name: "a bookkeeping table with neither", text: bookkeeping(`{}`), wantWhat: "t: a bookkeeping entry has no path", wantFix: `give it a path, as "CHANGELOG.md" or { path = "Info.plist", line = "<string>{version}</string>" }`},
		{name: "a bookkeeping path empty", text: bookkeeping(`"CHANGELOG.md", ""`), wantWhat: "t: bookkeeping holds an empty path", wantFix: `give each file's path, as "CHANGELOG.md"`},
		{name: "a line pattern's path a folder", text: bookkeeping(`{ path = "docs/", line = "VERSION = {version}" }`), wantWhat: "t: bookkeeping's entry for docs/ names a folder, and a line is a file's", wantFix: "name the file the line is in"},
		{name: "a line pattern in a folder listed whole", text: bookkeeping(`"app", { path = "app/VERSION", line = "VERSION = {version}" }`), wantWhat: "t: bookkeeping lists app whole, so app/VERSION may change whole, whatever its line", wantFix: "take app/VERSION's entry out, or list what else app holds in place of it"},
		{name: "a line without {version}", text: bookkeeping(`{ path = "VERSION", line = "version" }`), wantWhat: "t: bookkeeping's line for VERSION must hold {version} exactly once, as MARKETING_VERSION = {version}"},
		{name: "a line with {version} twice", text: bookkeeping(`{ path = "VERSION", line = "{version} {version}" }`), wantWhat: "t: bookkeeping's line for VERSION must hold {version} exactly once, as MARKETING_VERSION = {version}"},
		{name: "a line holding a newline", text: bookkeeping(`{ path = "VERSION", line = "{version}\nmore" }`), wantWhat: "t: bookkeeping's line for VERSION must be one line"},
		{name: "a line holding a carriage return", text: bookkeeping(`{ path = "VERSION", line = "{version}\r" }`), wantWhat: "t: bookkeeping's line for VERSION must be one line"},
		{name: "a line of {version} alone", text: bookkeeping(`{ path = "VERSION", line = "{version}" }`), wantWhat: "t: bookkeeping's line for VERSION is {version} alone, which matches every number in the file", wantFix: `list a file holding the version alone whole, as "VERSION", or give the line's text beside {version}, as VERSION = {version}`},
		{name: "a line of {version} and spaces alone", text: bookkeeping(`{ path = "VERSION", line = " {version} " }`), wantWhat: "t: bookkeeping's line for VERSION is {version} alone, which matches every number in the file", wantFix: `list a file holding the version alone whole, as "VERSION", or give the line's text beside {version}, as VERSION = {version}`},
		{name: "the name taps", text: strings.Replace(kit, `name = "kit"`, `name = "taps"`, 1), wantWhat: "t: name can't be taps: press keeps its clones of the taps in the cache's taps folder", wantFix: "give the project another name"},
		{name: "the name taps in capitals, as a Mac's folders ignore case", text: strings.Replace(kit, `name = "kit"`, `name = "Taps"`, 1), wantWhat: "t: name can't be Taps: press keeps its clones of the taps in the cache's taps folder", wantFix: "give the project another name"},
		{name: "schema 3", text: strings.Replace(kit, "schema = 2", "schema = 3", 1), wantWhat: "t: schema 3 is newer than this press reads (1 and 2)", wantFix: "brew upgrade leeovery/tools/press"},
		{name: "a schema that isn't a number", text: strings.Replace(kit, "schema = 2", `schema = "2"`, 1), wantWhat: "t: schema must be a whole number"},
		{name: "both routes", text: kit + "[xcode]\nproject = \"Kit.xcodeproj\"\nscheme = \"Kit\"\n", wantWhat: "t: [xcode] ships an app to App Store Connect, and [[app]], [binary], [package], [output.formula] a Mac release: a project is one or the other"},
		{name: "both routes, with TestFlight", text: ferry + "[package]\nname = \"Ferry.zip\"\n", wantWhat: "t: [xcode], [output.testflight] ship an app to App Store Connect, and [package] a Mac release: a project is one or the other"},
		{name: "a formula without both Macs", text: strings.Replace(kit, `targets = ["darwin/arm64", "darwin/amd64"]`, `targets = ["darwin/arm64", "linux/amd64"]`, 1), wantWhat: "t: a formula takes an archive for darwin/arm64 and one for darwin/amd64"},
		{name: "a cask with an archive a target", text: strings.Replace(sitrep, `name = "SitRep-{version}.zip"`, `name = "SitRep-{version}-{os}-{arch}.zip"`, 1) + "[binary]\nkind = \"go\"\nidentifier = \"x\"\ntargets = [\"darwin/arm64\"]\nbuild = \"go build -o {out}\"\nversion = \"{version}\"\n", wantWhat: "t: a cask takes one archive", wantFix: "drop {os} and {arch} from package.name"},
		{name: "an embedded app with no binary", text: strings.Replace(strings.Replace(sitrep, `path = "SitRep.app"`, "path = \"SitRep.app\"\nembed = \"app/SitRep.app.zip\"", 1), "[output.cask]\n", "", 1), wantWhat: "t: app[0] is embedded, and there's no [binary] to ship it inside", wantFix: "give a [binary] to embed it in, or take app[0].embed out"},
		{name: "a cask with no app", text: "schema = 2\nname = \"tool\"\n[binary]\nkind = \"go\"\nidentifier = \"x\"\ntargets = [\"darwin/arm64\"]\nbuild = \"go build -o {out}\"\nversion = \"{version}\"\n[package]\nname = \"tool.zip\"\n[output.cask]\n", wantWhat: "t: a cask installs an app, and its archive holds none", wantFix: "give an [[app]] that isn't embedded"},
		{name: "TestFlight without Xcode", text: "schema = 2\nname = \"Ferry\"\n[output.testflight]\n", wantWhat: "t: [output.testflight] has nothing to upload", wantFix: "add [xcode], naming the project and scheme to archive"},
		{name: "Xcode without TestFlight", text: strings.Replace(ferry, "[output.testflight]\ninternal_only = true\n", "", 1), wantWhat: "t: [xcode] archives an app, and nothing ships it", wantFix: "add [output.testflight]"},
		{name: "an absolute include", text: strings.Replace(ferry, `"Config/Local.xcconfig"`, `"/Users/someone/Local.xcconfig"`, 1), wantWhat: "t: worktree_include holds /Users/someone/Local.xcconfig, which isn't a path inside the repository", wantFix: "give each relative, inside the repository, with no .., glob or backslash"},
		{name: "an include climbing out", text: strings.Replace(ferry, `"Config/Local.xcconfig"`, `"Config/../../Local.xcconfig"`, 1), wantWhat: "t: worktree_include holds Config/../../Local.xcconfig, which isn't a path inside the repository", wantFix: "give each relative, inside the repository, with no .., glob or backslash"},
		{name: "a glob", text: strings.Replace(ferry, `"Config/Local.xcconfig"`, `"Config/*.xcconfig"`, 1), wantWhat: "t: worktree_include holds Config/*.xcconfig, which isn't a path inside the repository", wantFix: "give each relative, inside the repository, with no .., glob or backslash"},
		{name: "an include with a backslash", text: strings.Replace(ferry, `"Config/Local.xcconfig"`, `'Config\Local.xcconfig'`, 1), wantWhat: `t: worktree_include holds Config\Local.xcconfig, which isn't a path inside the repository`, wantFix: "give each relative, inside the repository, with no .., glob or backslash"},
		{name: "an include with a / after it", text: strings.Replace(ferry, `"Config/Local.xcconfig"`, `"Config/"`, 1), wantWhat: "t: worktree_include holds Config/, which isn't a path inside the repository", wantFix: "give each relative, inside the repository, with no .., glob or backslash"},
		{name: "an include twice", text: strings.Replace(ferry, `["Config/Local.xcconfig"]`, `["Config/Local.xcconfig", "Config/Local.xcconfig"]`, 1), wantWhat: "t: worktree_include lists Config/Local.xcconfig twice"},
		{name: "an unknown template name", text: strings.Replace(kit, "-o {out}", "-o {output}", 1), wantWhat: "t: binary.build has {output}, which isn't one of {arch}, {dir}, {os}, {out}, {team}, {temp}, {version}"},
		{name: "the Mac App Store", text: ferry + "[output.mac_app_store]\n", wantWhat: "t: press doesn't ship to the Mac App Store yet: [output.mac_app_store] is planned"},
		{name: "a binary with no kind", text: strings.Replace(kit, "kind = \"go\"\n", "", 1), wantWhat: "t: binary.kind is required"},
		{name: "a kind press doesn't build", text: strings.Replace(kit, `kind = "go"`, `kind = "rust"`, 1), wantWhat: "t: binary.kind must be go or other"},
		{name: "tags on an other binary", text: strings.Replace(kit, `kind = "go"`, "kind = \"other\"\ntags = [\"demo\"]", 1), wantWhat: "t: binary.tags are go's build tags, and binary.kind is other"},
		{name: "cgo on an other binary", text: strings.Replace(kit, `kind = "go"`, "kind = \"other\"\ncgo = true", 1), wantWhat: "t: binary.cgo is go's, and binary.kind is other"},
		{name: "a platform press doesn't archive for", text: strings.Replace(ferry, `platform = "iOS"`, `platform = "macOS"`, 1), wantWhat: "t: xcode.platform must be iOS, the one platform press archives for"},
		{name: "a project outside the repository", text: strings.Replace(ferry, `"Ferry.xcodeproj"`, `"../Ferry.xcodeproj"`, 1), wantWhat: "t: xcode.project must name an Xcode project in the repository, as App.xcodeproj"},
		{name: "a token from a name no tap file takes", text: strings.Replace(kit, `name = "kit"`, `name = "Kit"`, 1), wantWhat: "t: output.formula.token is the name, Kit, which isn't lower-case letters, digits and -", wantFix: "give output.formula.token"},
		{name: "a token given that no tap file takes", text: kit + "token = \"Kit\"\n", wantWhat: "t: output.formula.token must be lower-case letters, digits and -, as widget"},
		{name: "a template outside the repository", text: kit + "template = \"/tmp/kit.rb\"\n", wantWhat: "t: output.formula.template must be a path in the repository"},
		{name: "a repo, which the account's tap says", text: kit + "repo = \"example/homebrew-tools\"\n", wantWhat: "t: unknown key output.formula.repo"},
		{name: "an app's entitlements outside the repository", text: strings.Replace(sitrep, `entitlements = "app/SitRep.entitlements"`, `entitlements = "/etc/x.plist"`, 1), wantWhat: "t: app[0].entitlements must be a path in the repository"},
		{name: "a part's entitlements outside the repository", text: strings.Replace(sitrep, `entitlements = "app/CLI.entitlements"`, `entitlements = "../CLI.entitlements"`, 1), wantWhat: "t: app[0].inside.entitlements must be a path in the repository"},
		{name: "an embedded app's zip outside the repository", text: strings.Replace(read(t, filepath.Join("testdata", "v2", "switchboard.toml")), `embed = "internal/notify/app/Switchboard.app.zip"`, `embed = "../x.zip"`, 1), wantWhat: "t: app[0].embed must be a path in the repository"},
		{name: "nothing to build", text: "schema = 2\nname = \"x\"\n[output.formula]\n", wantWhat: "t: nothing to build", wantFix: "give an [[app]] or a [binary], with a [package]; or an [xcode] with [output.testflight]"},
		{name: "no package", text: strings.Split(kit, "[package]")[0], wantWhat: "t: package is required with apps or a binary", wantFix: "add [package], naming the archives they ship in"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			refused(t, tt.text, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestProject_ArchivesAndChecksumsByName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		text          string
		wantNames     []string
		wantChecksums string
	}{
		{name: "stitch", text: stitch1, wantNames: []string{"stitch_1.2.3_darwin_arm64.tar.gz", "stitch_1.2.3_darwin_amd64.tar.gz"}, wantChecksums: "stitch_1.2.3_checksums.txt"},
		{name: "mint", text: mint1, wantNames: []string{"mint_1.2.3_darwin_arm64.tar.gz", "mint_1.2.3_darwin_amd64.tar.gz", "mint_1.2.3_linux_arm64.tar.gz", "mint_1.2.3_linux_amd64.tar.gz"}, wantChecksums: "mint_1.2.3_checksums.txt"},
		{name: "sitrep", text: sitrep1, wantNames: []string{"SitRep-1.2.3.zip"}},
		{name: "ferry", text: ferry1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := config.LoadProject("t", []byte(tt.text))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, a := range p.Archives("1.2.3") {
				names = append(names, a.Name)
			}
			if !slices.Equal(names, tt.wantNames) || p.ChecksumsName("1.2.3") != tt.wantChecksums {
				t.Errorf("%s's archives of 1.2.3 = %q, sums %q, want %q, %q", tt.name, names, p.ChecksumsName("1.2.3"), tt.wantNames, tt.wantChecksums)
			}
		})
	}
}

func TestProject_AnArchiveHoldsItsBinaryAndEveryShippedApp(t *testing.T) {
	t.Parallel()
	kit, err := config.LoadProject("t", []byte(kit1))
	if err != nil {
		t.Fatal(err)
	}
	switchboard := load(t, filepath.Join("testdata", "v2", "switchboard.toml"))
	sitrep := load(t, filepath.Join("testdata", "v2", "sitrep.toml"))

	k := kit.Archives("1.2.3")[1]
	if k.Target == nil || *k.Target != (config.Target{OS: "darwin", Arch: "amd64"}) || k.Binary == nil || *k.Binary != *k.Target || len(k.Apps) != 1 || k.Apps[0].Path != "kit.app" {
		t.Errorf("kit's second archive is for %v, holds the binary of %v and %d apps, want darwin/amd64's binary and kit.app", k.Target, k.Binary, len(k.Apps))
	}
	if sb := switchboard.Archives("1.2.3")[0]; len(sb.Apps) != 0 {
		t.Errorf("switchboard's archive holds %d apps, want none: an embedded app ships only inside its binary", len(sb.Apps))
	}
	if s := sitrep.Archives("1.2.3")[0]; s.Target != nil || s.Binary != nil || len(s.Apps) != 1 {
		t.Errorf("sitrep's archive is for %v, holds the binary of %v and %d apps, want one for all, no binary, SitRep.app", s.Target, s.Binary, len(s.Apps))
	}
}

func TestProject_SaysWhatItBuildsAndShips(t *testing.T) {
	t.Parallel()
	switchboard := load(t, filepath.Join("testdata", "v2", "switchboard.toml"))
	mint := load(t, filepath.Join("testdata", "v2", "mint.toml"))
	ferry := load(t, filepath.Join("testdata", "v2", "ferry.toml"))

	if got := switchboard.Shipped(); len(got) != 0 {
		t.Errorf("switchboard ships %d apps as themselves, want none", len(got))
	}
	if got := switchboard.Embedded(); len(got) != 1 || got[0].Path != "Switchboard.app" {
		t.Errorf("switchboard embeds %v, want Switchboard.app", got)
	}
	if got := mint.DarwinTargets(); !slices.Equal(got, []config.Target{{OS: "darwin", Arch: "arm64"}, {OS: "darwin", Arch: "amd64"}}) {
		t.Errorf("mint's Mac targets = %v, want darwin/arm64 and darwin/amd64", got)
	}
	if !mint.NeedsNotarising() || ferry.NeedsNotarising() {
		t.Errorf("NeedsNotarising: mint %v, Ferry %v, want true, false", mint.NeedsNotarising(), ferry.NeedsNotarising())
	}
	if mint.Route() != config.RouteDeveloperID || ferry.Route() != config.RouteAppStore {
		t.Errorf("routes: mint %v, Ferry %v, want Developer ID, App Store", mint.Route(), ferry.Route())
	}
}

func TestProject_Describes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, text, want string
	}{
		{name: "an app and a binary for a formula", text: kit1, want: "kit.app; kit for darwin/arm64, darwin/amd64; formula"},
		{name: "a binary with no tap", text: stitch1, want: "stitch for darwin/arm64, darwin/amd64"},
		{name: "an app for a cask", text: sitrep1, want: "SitRep.app; cask"},
		{name: "an App Store project", text: strings.Replace(ferry1, "internal_only = true\n", "", 1), want: "Ferry.xcodeproj, scheme Ferry; TestFlight"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, err := config.LoadProject("t", []byte(tt.text))
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Describe(); got != tt.want {
				t.Errorf("Describe() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFill_ShellQuotes(t *testing.T) {
	t.Parallel()
	values := map[string]string{"out": "/a b/c", "version": "1.2.3", "team": "it's"}

	if got, want := config.FillShell("go -o {out} v{version} {team} {os}", values), `go -o '/a b/c' v1.2.3 'it'"'"'s' {os}`; got != want {
		t.Errorf("FillShell() = %s, want %s", got, want)
	}
	if got, want := config.Fill("kit_{version}_{os}.tar.gz", map[string]string{"version": "1.2.3", "os": "darwin"}), "kit_1.2.3_darwin.tar.gz"; got != want {
		t.Errorf("Fill() = %s, want %s", got, want)
	}
}

func TestTarget_NamesItself(t *testing.T) {
	t.Parallel()
	tg := config.Target{OS: "darwin", Arch: "arm64"}
	if tg.String() != "darwin/arm64" || tg.Dir() != "darwin_arm64" || !tg.Darwin() {
		t.Errorf("Target %#v: String %q, Dir %q, Darwin %v", tg, tg.String(), tg.Dir(), tg.Darwin())
	}
}

// refused checks text is refused as a config error saying what, then fix.
func refused(t *testing.T, text, what, fix string) {
	t.Helper()
	p, err := config.LoadProject("t", []byte(text))
	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.Kind != failure.KindConfig {
		t.Fatalf("LoadProject() = %s, %v, want a config error", show(p), err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("LoadProject() refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
	if failure.ExitCode(err) != 3 {
		t.Errorf("LoadProject() exits %d, want 3", failure.ExitCode(err))
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func load(t *testing.T, path string) config.Project {
	t.Helper()
	p, err := config.LoadProject(path, []byte(read(t, path)))
	if err != nil {
		t.Fatalf("LoadProject(%s) error = %v", path, err)
	}
	return p
}

// comparable is p as both schemas must give it: but for its schema, its
// source, and its tap template and process keys, which schema 1 has none of,
// and what schema 2 moved an App Store project to, a worktree with its files.
func comparable(p config.Project) config.Project {
	p.Schema, p.Source = 0, ""
	p.Process, p.Workflows, p.Tag, p.Bookkeeping = "", nil, "", nil
	p.WorktreeInclude, p.BuildInCheckout = nil, false
	for _, o := range []**config.TapOutput{&p.Outputs.Formula, &p.Outputs.Cask} {
		if *o != nil {
			copied := **o
			copied.Template = ""
			*o = &copied
		}
	}
	return p
}

// show is p in full, its pointers followed, for a failure to print.
func show(p config.Project) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  schema %d, source %q, name %q, include %q, in checkout %v\n", p.Schema, p.Source, p.Name, p.WorktreeInclude, p.BuildInCheckout)
	fmt.Fprintf(&b, "  process %q, workflows %+v, tag %q, bookkeeping %+v\n", p.Process, p.Workflows, p.Tag, p.Bookkeeping)
	fmt.Fprintf(&b, "  apps %+v\n", p.Apps)
	if p.Binary != nil {
		fmt.Fprintf(&b, "  binary %+v\n", *p.Binary)
	}
	if p.Xcode != nil {
		fmt.Fprintf(&b, "  xcode %+v\n", *p.Xcode)
	}
	if p.Package != nil {
		fmt.Fprintf(&b, "  package %+v\n", *p.Package)
	}
	for _, o := range []*config.TapOutput{p.Outputs.Formula, p.Outputs.Cask} {
		if o != nil {
			fmt.Fprintf(&b, "  tap %+v\n", *o)
		}
	}
	if p.Outputs.TestFlight != nil {
		fmt.Fprintf(&b, "  testflight %+v\n", *p.Outputs.TestFlight)
	}
	return b.String()
}
