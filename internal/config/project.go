// Package config reads press's files: a project's .press.toml, in schema 2,
// account.toml, machine.toml and processes.toml.
// Each is read strictly: what's unknown, missing or wrong is refused with the
// file and the key named.
package config

import (
	"slices"
	"strconv"
	"strings"

	"github.com/leeovery/press/internal/failure"
)

// Project is what a project builds and ships, as its .press.toml says.
type Project struct {
	// Source is the file as messages name it: a path, or <ref>:.press.toml.
	Source string
	// Name names the project's cache folder and logs.
	Name string
	// WorktreeInclude are untracked files the build needs, copied from the
	// checkout into the worktree before it builds.
	WorktreeInclude []string
	Apps            []App
	Binary          *Binary
	Xcode           *Xcode
	Package         *Package
	Outputs         Outputs
	// Process names the process in processes.toml the project takes, "" where
	// it writes its own Workflows or has none.
	Process string
	// Workflows are the project's own, in place of a named process.
	Workflows []Workflow
	// Tag is the release's tag, with {version} in it once.
	Tag string
	// Bookkeeping are the files a release may change between the build and
	// the tag.
	Bookkeeping []Bookkeeping
}

// Bookkeeping is a file, or a folder, a release may change between the build
// and the tag: whole, or with Line, a file on the lines Line matches alone,
// and only to the release's version.
type Bookkeeping struct {
	// Path is relative to the repository's top.
	Path string
	// Line is the line pattern, holding {version} once; "" for the whole
	// path.
	Line string
}

// Part is a signed part of a release: its path, its identifier and the
// entitlements it's signed with, a path in the repository, or "".
type Part struct {
	Path, Identifier, Entitlements string
}

// App is an app a project builds: its bundle, at Path, built by each command
// in Build in turn, its Inside parts signed before it, in order. An app with
// Embed is signed as it's built, then zipped into the tree at that path
// before the binaries build, and ships only inside them.
type App struct {
	Part
	Build  []string
	Embed  string
	Inside []Part
}

// BinaryKind is how a binary is built and checked. It's a config's word, so
// each value is as .press.toml writes it.
type BinaryKind string

// The kinds of binary.
const (
	// BinaryKindGo is built with Go's settings cleared and its build info
	// checked.
	BinaryKindGo BinaryKind = "go"
	// BinaryKindOther is its command alone, its Mach-O architecture checked.
	BinaryKindOther BinaryKind = "other"
)

// Binary is a command-line binary built for each of its Targets.
type Binary struct {
	Kind       BinaryKind
	Identifier string
	Targets    []Target
	Build      string
	// Tags are exactly the build tags a go binary's build info must show,
	// sorted.
	Tags []string
	// CGO is a go binary built with CGO_ENABLED=1.
	CGO bool
	// Version is what the binary prints, run with VersionFlags.
	Version      string
	VersionFlags []string
}

// Target is a system and chip a binary is built for.
type Target struct {
	OS, Arch string
}

// String is the target as .press.toml writes it: darwin/arm64.
func (t Target) String() string { return t.OS + "/" + t.Arch }

// Dir is the target as a folder or archive names it: darwin_arm64.
func (t Target) Dir() string { return t.OS + "_" + t.Arch }

// Darwin reports whether the target is a Mac's, so its binary is signed,
// notarised and run to check its version.
func (t Target) Darwin() bool { return t.OS == "darwin" }

// Platform is what an Xcode project archives for, as .press.toml writes it.
type Platform string

// PlatformIOS is the one platform press archives for.
const PlatformIOS Platform = "iOS"

// Xcode is the Xcode project an App Store project archives.
type Xcode struct {
	Project, Scheme string
	Platform        Platform
}

// Package names the archives apps and binaries ship in, and their sums file,
// "" where each archive gets a .sha256 of its own.
type Package struct {
	Name, Checksums string
}

// Outputs are where a project ships.
type Outputs struct {
	Formula, Cask *TapOutput
	TestFlight    *TestFlight
}

// Tap is the formula or cask a project's release writes to a Homebrew tap,
// nil where it writes neither.
func (o Outputs) Tap() *TapOutput {
	if o.Formula != nil {
		return o.Formula
	}
	return o.Cask
}

// TapKind is the kind of file a tap output writes, as .press.toml names it.
type TapKind string

// The kinds of tap file.
const (
	TapKindFormula TapKind = "formula"
	TapKindCask    TapKind = "cask"
)

// TapOutput is a formula or cask pushed to the account's Homebrew tap.
type TapOutput struct {
	Kind TapKind
	// Token names the tap's file, at the path the account's tap gives its
	// kind.
	Token string
	// Template is the tap file, with placeholders, in the commit built.
	Template string
}

// TestFlight is an upload to TestFlight.
type TestFlight struct {
	InternalOnly bool
}

// Archive is one archive a release ships: its name, the target it's for
// where there's one a target, the target whose binary it holds, and the
// apps it holds beside it.
type Archive struct {
	Name   string
	Target *Target
	Binary *Target
	Apps   []App
}

// Route is how a project ships: signed with a Developer ID and notarised, or
// archived by Xcode for App Store Connect. A project takes one.
type Route int

// The routes. The zero value is the Developer ID route, a project with no
// [xcode] in it.
const (
	RouteDeveloperID Route = iota
	RouteAppStore
)

func (r Route) String() string {
	switch r {
	case RouteDeveloperID:
		return "Developer ID"
	case RouteAppStore:
		return "App Store"
	}
	return "Route(" + strconv.Itoa(int(r)) + ")"
}

// LoadProject reads a .press.toml, text, as source names it, from the
// checkout or HEAD, where it can be rewritten: refused unless it says
// schema = 2.
func LoadProject(source string, text []byte) (Project, error) {
	return loadProject(source, text, refuseOld)
}

// LoadAt reads the .press.toml of ref, a commit other than HEAD, as a tag,
// whose file can't change: one older than schema 2 is refused saying this
// press can't build or publish ref.
func LoadAt(ref string, text []byte) (Project, error) {
	return loadProject(ref+":"+configFile, text, func(d *doc, said string) {
		d.failFix("release the project's next version on schema 2, as press agent project shows ("+failure.Doc("reference/press-toml.md")+")",
			"schema is %s, and press reads schema 2 only, so this press can't build or publish %s", said, ref)
	})
}

// loadProject reads text, as source names it, refusing a schema older than
// 2, said as missing or its number, with old.
func loadProject(source string, text []byte, old func(d *doc, said string)) (Project, error) {
	d, root, err := parse(source, text)
	if err != nil {
		return Project{}, err
	}
	schema, given := root.integer("schema")
	switch {
	case d.err != nil:
		return Project{}, d.err
	case !given:
		old(d, "missing")
	case schema > 2:
		refuseNewer(d, schema)
	case schema < 2:
		old(d, strconv.FormatInt(schema, 10))
	default:
		return loadSchema2(d, root)
	}
	return Project{}, d.err
}

// refuseOld refuses a .press.toml that can be rewritten whose schema, as
// said, is older than 2 or missing.
func refuseOld(d *doc, said string) {
	d.failFix("rewrite it in schema 2, as press agent project shows ("+failure.Doc("reference/press-toml.md")+")", "schema is %s, and press reads schema 2 only", said)
}

// refuseNewer refuses a file's schema newer than 2.
func refuseNewer(d *doc, schema int64) {
	d.failFix("brew upgrade leeovery/tools/press", "schema is %d, newer than the schema 2 this press reads", schema)
}

// IsZero reports whether p is no project, as outside one: every project read
// has a name.
func (p Project) IsZero() bool { return p.Name == "" }

// Route is how p ships.
func (p Project) Route() Route {
	if p.Xcode != nil {
		return RouteAppStore
	}
	return RouteDeveloperID
}

// Shipped are the apps that ship as themselves, in each archive.
func (p Project) Shipped() []App {
	return slices.DeleteFunc(slices.Clone(p.Apps), func(a App) bool { return a.Embed != "" })
}

// Embedded are the apps that ship only inside the binaries.
func (p Project) Embedded() []App {
	return slices.DeleteFunc(slices.Clone(p.Apps), func(a App) bool { return a.Embed == "" })
}

// DarwinTargets are the binary's Mac targets, which are signed and notarised.
func (p Project) DarwinTargets() []Target {
	if p.Binary == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(p.Binary.Targets), func(t Target) bool { return !t.Darwin() })
}

// NeedsNotarising reports whether anything p builds goes to Apple's notary
// service: an app, or a Mac binary.
func (p Project) NeedsNotarising() bool {
	return len(p.Apps) > 0 || len(p.DarwinTargets()) > 0
}

// Archives are the archives p's release of version ships: one a target where
// the package's name has {os} and {arch}, else one for all, each holding the
// binary and every shipped app.
func (p Project) Archives(version string) []Archive {
	if p.Package == nil {
		return nil
	}
	shipped := p.Shipped()
	if !perTarget(p.Package.Name) {
		a := Archive{Name: Fill(p.Package.Name, map[string]string{"version": version}), Apps: shipped}
		if p.Binary != nil && len(p.Binary.Targets) > 0 {
			a.Binary = &p.Binary.Targets[0]
		}
		return []Archive{a}
	}
	archives := make([]Archive, 0, len(p.Binary.Targets))
	for _, t := range p.Binary.Targets {
		name := Fill(p.Package.Name, map[string]string{"version": version, "os": t.OS, "arch": t.Arch})
		archives = append(archives, Archive{Name: name, Target: &t, Binary: &t, Apps: shipped})
	}
	return archives
}

// ChecksumsName is the sums file of p's release of version, "" where each
// archive gets a .sha256 of its own.
func (p Project) ChecksumsName(version string) string {
	if p.Package == nil || p.Package.Checksums == "" {
		return ""
	}
	return Fill(p.Package.Checksums, map[string]string{"version": version})
}

// Describe says what p builds and where it ships, as press check's config
// line does: "kit.app; kit for darwin/arm64, darwin/amd64; formula".
func (p Project) Describe() string {
	var parts []string
	if p.Xcode != nil {
		parts = append(parts, p.Xcode.Project+", scheme "+p.Xcode.Scheme)
	}
	for _, a := range p.Apps {
		parts = append(parts, a.Path)
	}
	if p.Binary != nil {
		targets := make([]string, len(p.Binary.Targets))
		for i, t := range p.Binary.Targets {
			targets[i] = t.String()
		}
		parts = append(parts, p.Name+" for "+strings.Join(targets, ", "))
	}
	return strings.Join(append(parts, p.Outputs.describe()...), "; ")
}

// describe says where o ships, a phrase each.
func (o Outputs) describe() []string {
	var said []string
	if o.Formula != nil {
		said = append(said, "formula")
	}
	if o.Cask != nil {
		said = append(said, "cask")
	}
	if o.TestFlight != nil {
		tf := "TestFlight"
		if o.TestFlight.InternalOnly {
			tf += ", internal testing only"
		}
		said = append(said, tf)
	}
	return said
}

// configError is a refusal of file, not one of a key in it, with its fix.
func configError(what, fix string) error {
	return &failure.Error{Kind: failure.KindConfig, What: what, Fix: fix}
}
