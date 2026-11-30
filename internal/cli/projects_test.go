package cli_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/version"
)

// project is a project press releases: its .press.toml, one of
// internal/config's examples, and what its repository and its Mac hold for
// press to build it as its real build would.
type project struct {
	// name is its name, as its .press.toml says it.
	name string
	// schema is the schema its .press.toml is in, which names its folder in
	// internal/config/testdata.
	schema int
	// arrange gives the Mac what the project's build needs.
	arrange func(b *bench)
	// kept are the names of what press keeps of a release, sorted.
	kept []string
	// tapPath is the file the tap holds for it, "" for none; tapFile that
	// file, its version and sums filled by fill: the template press renders
	// in schema 2, the tap's file press patches in schema 1.
	tapPath string
	tapFile func(fill func(placeholder string) string) string
}

// config is the project's .press.toml.
func (p project) config(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "config", "testdata", fmt.Sprintf("v%d", p.schema), p.name+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// on has b's repository hold the project, its .press.toml committed at
// HEAD, and its Mac what its build needs: in schema 2, its tap template
// committed beside it; in schema 1, the tap holding the file as an earlier
// release left it.
func (p project) on(t *testing.T, b *bench) {
	t.Helper()
	b.m.Repo.Track(".press.toml", p.config(t))
	p.arrange(b)
	switch {
	case p.tapFile == nil:
	case p.schema == 2:
		b.m.Repo.Track("packaging/homebrew/"+p.name+".rb", p.tapFile(placeholders))
	default:
		b.m.Tap.Commit("Update "+p.tapPath+" to 1.0.0", map[string]string{p.tapPath: p.tapFile(released)})
	}
}

// formula is a formula for name, as class, installing its binary from each
// Mac chip's archive: its version and each sum filled by fill, given the
// placeholder's name, so it's a template press renders, or the tap's file
// press patches.
func formula(class, name string, fill func(placeholder string) string) string {
	var b strings.Builder
	b.WriteString("class " + class + " < Formula\n")
	b.WriteString("  desc \"Made up, for press's tests\"\n")
	b.WriteString("  homepage \"https://github.com/example/" + name + "\"\n")
	b.WriteString("  version \"" + fill("version") + "\"\n")
	for _, chip := range []struct{ arch, on string }{{"arm64", "on_arm"}, {"amd64", "on_intel"}} {
		b.WriteString("\n  " + chip.on + " do\n")
		b.WriteString("    url \"https://github.com/example/" + name + "/releases/download/v#{version}/" + name + "_#{version}_darwin_" + chip.arch + ".tar.gz\"\n")
		b.WriteString("    sha256 \"" + fill("sha256_darwin_"+chip.arch) + "\"\n")
		b.WriteString("  end\n")
	}
	b.WriteString("\n  def install\n    bin.install \"" + name + "\"\n  end\nend\n")
	return b.String()
}

// cask is a cask for token, installing app from the zip zip: its version
// and sum filled by fill, as formula's are.
func cask(token, app, zip string, fill func(placeholder string) string) string {
	return "cask \"" + token + "\" do\n" +
		"  version \"" + fill("version") + "\"\n" +
		"  sha256 \"" + fill("sha256") + "\"\n\n" +
		"  url \"https://github.com/example/" + token + "/releases/download/v#{version}/" + zip + "\"\n" +
		"  name \"" + strings.TrimSuffix(app, ".app") + "\"\n\n" +
		"  app \"" + app + "\"\nend\n"
}

// placeholders fills a template's placeholders, as press renders them.
func placeholders(name string) string { return "{{" + name + "}}" }

// released fills a tap's file as an earlier release left it, version 1.0.0.
func released(name string) string {
	if name == "version" {
		return "1.0.0"
	}
	return strings.Repeat("0", 64)
}

// entitled has the project's repository hold each entitlements file,
// committed at HEAD, as a project's own are.
func entitled(b *bench, paths ...string) {
	for _, path := range paths {
		b.m.Repo.Track(path, entitlementsFile)
	}
}

// entitlementsFile is an entitlements file, as a project's repository holds
// one.
const entitlementsFile = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>com.apple.security.cs.allow-jit</key>
    <true/>
</dict>
</plist>
`

// app lays out an app, unsigned, at path: identifier, at the plain version
// of v.
func app(path, identifier, v string) error {
	return fakemac.WriteApp(path, fakemac.App{Identifier: identifier, Version: version.Plain(v)})
}

// bundling has the build program lay out the app named in the folder its
// first argument names, at the version its second names, with parts laid
// out within by each of within.
func bundling(b *bench, program, name, identifier string, within ...func(app string) error) {
	b.m.Builds.Register(program, func(_ runner.Command, words []string) error {
		if len(words) < 3 {
			return errors.New(program + " {dir} {version}")
		}
		at := filepath.Join(words[1], name)
		if err := app(at, identifier, words[2]); err != nil {
			return err
		}
		for _, lay := range within {
			if err := lay(at); err != nil {
				return err
			}
		}
		return nil
	})
}

// kitsApp has kit's app build as kit's does: cmd/kitapp lays it out, swiftc
// builds its executable for each chip, and lipo joins them into the app.
func kitsApp(b *bench) {
	b.m.Builds.Register("go run", func(_ runner.Command, words []string) error {
		if len(words) != 6 || words[2] != "./cmd/kitapp" {
			return errors.New("fakemac: go run ./cmd/kitapp {out} {version} {team}")
		}
		return app(words[3], "com.example.kit", words[4])
	})
	b.m.Builds.Register("swiftc", func(_ runner.Command, words []string) error {
		target, out := flagOf(words, "-target"), flagOf(words, "-o")
		arch, _, _ := strings.Cut(target, "-")
		return fakemac.WriteBuilt(out, fakemac.Built{Archs: []string{arch}})
	})
	b.m.Builds.Register("lipo", func(_ runner.Command, words []string) error {
		if len(words) < 5 || words[1] != "-create" {
			return errors.New("fakemac: lipo -create -output {out} {in}…")
		}
		var archs []string
		for _, in := range words[4:] {
			built, err := fakemac.ReadBuilt(in)
			if err != nil {
				return err
			}
			archs = append(archs, built.Archs...)
		}
		return fakemac.WriteBuilt(flagOf(words, "-output"), fakemac.Built{Archs: archs})
	})
}

// flagOf is the word after name in words, "" where there's none.
func flagOf(words []string, name string) string {
	i := slices.Index(words, name)
	if i < 0 || i+1 >= len(words) {
		return ""
	}
	return words[i+1]
}

// sitrepsApp has app/bundle lay SitRep.app out as sitrep's does: its CLI in
// its Resources, its notices helper in its Helpers.
func sitrepsApp(b *bench) {
	bundling(b, "app/bundle", "SitRep.app", "com.example.sitrep",
		func(at string) error {
			return fakemac.WriteBuilt(filepath.Join(at, "Contents", "Resources", "Plugin", "bin", "sitrep"), fakemac.Built{Archs: []string{"arm64"}})
		},
		func(at string) error {
			return app(filepath.Join(at, "Contents", "Helpers", "SitRepNotices.app"), "com.example.sitrep.notices", "1.2.3")
		},
	)
}

// projects are the projects press releases, as internal/config's examples
// say them: the eight in schema 2, and the seven schema 1 files.
func projects() []project {
	kit := func(b *bench) {
		kitsApp(b)
		b.m.Builds.Prints = "kit version {stamp}"
	}
	sitrep := func(b *bench) {
		sitrepsApp(b)
		entitled(b, "app/SitRep.entitlements", "app/CLI.entitlements")
	}
	spaceman := func(b *bench) {
		bundling(b, "scripts/bundle", "Spaceman.app", "com.example.Spaceman")
		entitled(b, "Spaceman/Spaceman.entitlements")
	}
	switchboard := func(b *bench) {
		bundling(b, "scripts/notify-app", "Switchboard.app", "com.example.switchboard.notify")
		b.m.Repo.Ignore("internal/notify/app/Switchboard.app.zip")
		b.m.Builds.Prints = "switchboard version {stamp}"
	}
	ferry := func(b *bench) {
		b.m.Repo.Track("Ferry.xcodeproj/project.pbxproj", "// made up\n")
		b.m.Repo.Write("Config/Local.xcconfig", "DEVELOPMENT_TEAM = "+fakemac.Team+"\n")
		b.m.Repo.Ignore("Config/Local.xcconfig")
	}
	var (
		kitKept         = binaryKept("kit", "darwin_amd64", "darwin_arm64")
		mintKept        = binaryKept("mint", "darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64")
		sitrepKept      = zipKept("SitRep")
		spacemanKept    = zipKept("Spaceman")
		stitchKept      = binaryKept("stitch", "darwin_amd64", "darwin_arm64")
		switchboardKept = binaryKept("switchboard", "darwin_amd64", "darwin_arm64")
		ferryKept       = []string{"Ferry.ipa", "Ferry.xcarchive", "built-by", "commit"}
	)
	kitFormula := func(fill func(string) string) string { return formula("Kit", "kit", fill) }
	mintFormula := func(fill func(string) string) string { return formula("Mint", "mint", fill) }
	stitchFormula := func(fill func(string) string) string { return formula("Stitch", "stitch", fill) }
	switchboardFormula := func(fill func(string) string) string { return formula("Switchboard", "switchboard", fill) }
	sitrepCask := func(fill func(string) string) string {
		return cask("sitrep", "SitRep.app", "SitRep-#{version}.zip", fill)
	}
	spacemanCask := func(fill func(string) string) string {
		return cask("spaceman", "Spaceman.app", "Spaceman-#{version}.zip", fill)
	}
	pressFormula := func(fill func(string) string) string { return formula("Press", "press", fill) }
	return []project{
		{name: "kit", schema: 2, kept: kitKept, arrange: kit, tapPath: "Formula/kit.rb", tapFile: kitFormula},
		{name: "mint", schema: 2, kept: mintKept, arrange: func(*bench) {}, tapPath: "Formula/mint.rb", tapFile: mintFormula},
		{
			name: "press", schema: 2, kept: binaryKept("press", "darwin_amd64", "darwin_arm64"),
			arrange: func(b *bench) { b.m.Builds.Prints = "press version {stamp}" }, tapPath: "Formula/press.rb", tapFile: pressFormula,
		},
		{name: "sitrep", schema: 2, kept: sitrepKept, arrange: sitrep, tapPath: "Casks/sitrep.rb", tapFile: sitrepCask},
		{name: "spaceman", schema: 2, kept: spacemanKept, arrange: spaceman, tapPath: "Casks/spaceman.rb", tapFile: spacemanCask},
		{name: "stitch", schema: 2, kept: stitchKept, arrange: func(*bench) {}, tapPath: "Formula/stitch.rb", tapFile: stitchFormula},
		{name: "switchboard", schema: 2, kept: switchboardKept, arrange: switchboard, tapPath: "Formula/switchboard.rb", tapFile: switchboardFormula},
		{name: "ferry", schema: 2, kept: ferryKept, arrange: ferry},
		{name: "kit", schema: 1, kept: kitKept, arrange: kit, tapPath: "Formula/kit.rb", tapFile: kitFormula},
		{name: "mint", schema: 1, kept: mintKept, arrange: func(*bench) {}, tapPath: "Formula/mint.rb", tapFile: mintFormula},
		{name: "sitrep", schema: 1, kept: sitrepKept, arrange: sitrep, tapPath: "Casks/sitrep.rb", tapFile: sitrepCask},
		{name: "spaceman", schema: 1, kept: spacemanKept, arrange: spaceman, tapPath: "Casks/spaceman.rb", tapFile: spacemanCask},
		{name: "stitch", schema: 1, kept: stitchKept, arrange: func(*bench) {}, tapPath: "Formula/stitch.rb", tapFile: stitchFormula},
		{name: "switchboard", schema: 1, kept: switchboardKept, arrange: switchboard, tapPath: "Formula/switchboard.rb", tapFile: switchboardFormula},
		{name: "ferry", schema: 1, kept: ferryKept, arrange: ferry},
	}
}

// binaryKept is what press keeps of version 1.2.3 of name, a binary
// archived for each of dirs, each a target's os_arch: its archives, their
// checksums, and the release's own records.
func binaryKept(name string, dirs ...string) []string {
	kept := []string{"built-by", "commit", "notarised", name + "_1.2.3_checksums.txt"}
	for _, dir := range dirs {
		kept = append(kept, name+"_1.2.3_"+dir+".tar.gz")
	}
	slices.Sort(kept)
	return kept
}

// zipKept is what press keeps of version 1.2.3 of an app shipped as the zip
// <name>-1.2.3.zip: the zip, its sum, and the release's own records.
func zipKept(name string) []string {
	return []string{name + "-1.2.3.zip", name + "-1.2.3.zip.sha256", "built-by", "commit", "notarised"}
}

// projectNamed is the project of name in schema among projects.
func projectNamed(t *testing.T, name string, schema int) project {
	t.Helper()
	i := slices.IndexFunc(projects(), func(p project) bool { return p.name == name && p.schema == schema })
	if i < 0 {
		t.Fatalf("no project %s in schema %d", name, schema)
	}
	return projects()[i]
}

// prepares are the commands, each press's arguments, that build and keep
// p's 1.2.3: its process's prepare workflow, or, in schema 1, which has no
// process, each block of its route alone.
func (p project) prepares(t *testing.T) []string {
	t.Helper()
	switch {
	case p.schema == 2:
		return []string{"run prepare 1.2.3"}
	case p.route(t) == config.RouteAppStore:
		return []string{"archive 1.2.3", "keep"}
	}
	return []string{"build 1.2.3", "sign", "notarise", "staple", "verify", "package", "sum", "keep"}
}

// publishes are the commands that publish p's 1.2.3 once it's tagged: its
// process's publish workflow, or, in schema 1, each publishing block of its
// route alone.
func (p project) publishes(t *testing.T) []string {
	t.Helper()
	switch {
	case p.schema == 2:
		return []string{"run publish 1.2.3"}
	case p.route(t) == config.RouteAppStore:
		return []string{"testflight 1.2.3"}
	}
	return []string{"github-release 1.2.3", "tap 1.2.3"}
}

// tag has the release tool tag p's 1.2.3 once it's prepared: on its
// bookkeeping, for schema 2; at the commit built, for schema 1, whose tag
// lists no bookkeeping, so what's kept fits only a tag that changes
// nothing since, and which has no process to build it again with.
func (p project) tag(t *testing.T, b *bench) {
	t.Helper()
	if p.schema == 2 {
		b.tagged(t)
		return
	}
	b.m.Repo.Tags["v1.2.3"] = fakemac.Commit
	b.m.Releases.Make("v1.2.3")
}

// route is the route p ships by.
func (p project) route(t *testing.T) config.Route {
	t.Helper()
	loaded, err := config.LoadProject(".press.toml", []byte(p.config(t)))
	if err != nil {
		t.Fatal(err)
	}
	return loaded.Route()
}

// String names p as its row does: its name and its schema.
func (p project) String() string { return fmt.Sprintf("%s, schema %d", p.name, p.schema) }
