// Package config reads press's files: a project's .press.toml, in schema 1 or
// 2, into the one Project either gives, and account.toml and machine.toml.
// Each is read strictly: what's unknown, missing or wrong is refused with the
// file and the key named.
package config

import (
	"slices"
	"strconv"
	"strings"

	"github.com/leeovery/press/internal/failure"
)

// Project is what a project builds and ships, as its .press.toml says, in
// either schema.
type Project struct {
	// Schema is the file's schema, 1 or 2; 0 is no project.
	Schema int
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
	// BuildInCheckout is a schema 1 App Store project's: it archives in the
	// checkout, where its gitignored settings are, and refuses a ref.
	BuildInCheckout bool
	// Process names the process in processes.toml the project takes, "" where
	// it writes its own Workflows or has none.
	Process string
	// Workflows are the project's own, in place of a named process.
	Workflows []Workflow
	// Tag is the release's tag, with {version} in it once; "" for schema 1,
	// whose tag is v<version>.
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

// TapOutput is a formula or cask written to a Homebrew tap.
type TapOutput struct {
	Kind TapKind
	// Token names the tap's file: Formula/<token>.rb or Casks/<token>.rb.
	Token string
	// Template is the tap file, with placeholders, in the commit built; ""
	// for schema 1's patch mode, which changes the tap's own file.
	Template string
	// Repo is another tap than the account's; "" for the account's.
	Repo string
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

// LoadProject reads a .press.toml, text, as source names it: schema 2 where
// it says schema = 2, schema 1 where it says no schema, refused where it says
// another.
func LoadProject(source string, text []byte) (Project, error) {
	d, root, err := parse(source, text)
	if err != nil {
		return Project{}, err
	}
	schema, given := root.integer("schema")
	switch {
	case d.err != nil:
		return Project{}, d.err
	case !given:
		return loadSchema1(d, root)
	case schema == 2:
		return loadSchema2(d, root)
	}
	refuseSchema(d, schema)
	return Project{}, d.err
}

// refuseSchema refuses a file's schema that isn't 2.
func refuseSchema(d *doc, schema int64) {
	if schema > 2 {
		d.failFix("brew upgrade leeovery/tools/press", "schema %d is newer than this press reads (1 and 2)", schema)
		return
	}
	d.fail("schema must be 2; a .press.toml without one is schema 1")
}

// IsZero reports whether p is no project, as outside one.
func (p Project) IsZero() bool { return p.Schema == 0 }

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
