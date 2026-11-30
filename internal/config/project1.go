package config

import (
	"slices"
	"strings"
)

// Schema 1 is the Python press's .press.toml, frozen: a rebuild of an old tag
// reads it, so it's read strictly against its own keys, with its own checks
// and words, and changes only to fix a bug proven against a real old tag.

// loadSchema1 reads a schema 1 file and translates it into the Project
// schema 2 gives.
func loadSchema1(d *doc, root table) (Project, error) {
	root.only("name", "app", "binary", "package", "tap", "appstore")
	p := Project{Schema: 1, Source: d.file, Name: root.str("name"), Apps: readApps(root)}
	bin, flags := readBinary1(root)
	p.Binary = binaryOf(bin)
	p.Package = readPackage(root)
	tap := readTap1(root)
	store := readAppStore1(root)
	if d.err != nil {
		return Project{}, d.err
	}
	checkName(d, p.Name)
	if store != nil {
		return appStore1(d, p, tap, *store)
	}
	checkApps(d, p.Apps)
	if bin != nil {
		bin.Targets = readTargets(d, bin.raw)
		checkBinary(d, &bin.Binary, flags)
	}
	if len(p.Apps) == 0 && bin == nil {
		d.failFix("give an [[app]], a [binary], or both; or an [appstore]", "nothing to build")
	}
	if p.Package == nil {
		d.fail("package is required")
		return Project{}, d.err
	}
	checkPackage(d, p.Package, p.Apps, p.Binary)
	if tap != nil {
		p.Outputs = tap1(d, p, *tap)
	}
	if d.err != nil {
		return Project{}, d.err
	}
	return p, nil
}

// binary1 is a schema 1 [binary] as read, its targets not yet checked.
type binary1 struct {
	Binary
	raw []string
}

// readBinary1 reads a schema 1 [binary], always a go binary, and its version
// flags as written.
func readBinary1(root table) (*binary1, string) {
	b, ok := root.optSub("binary")
	if !ok {
		return nil, ""
	}
	b.only("identifier", "targets", "build", "tags", "version", "version_flags")
	read := &binary1{Kind: BinaryKindGo, Identifier: b.str("identifier")}
	read.raw = b.strs("targets")
	read.Build = b.str("build")
	read.Tags = b.optStrs("tags")
	read.Version = b.str("version")
	return read, b.optStr("version_flags", "--version")
}

// binaryOf is the Binary b read, nil where there's none.
func binaryOf(b *binary1) *Binary {
	if b == nil {
		return nil
	}
	return &b.Binary
}

// readPackage reads [package], the same in either schema.
func readPackage(root table) *Package {
	t, ok := root.optSub("package")
	if !ok {
		return nil
	}
	t.only("name", "checksums")
	return &Package{Name: t.str("name"), Checksums: t.optStr("checksums", "")}
}

// tap1Table is a schema 1 [tap]. Its repo, another tap than the account's,
// is read and checked as schema 1 has it, then unused: press pushes to the
// account's tap alone (docs/design/phase-2-plan.md §9.2).
type tap1Table struct {
	kind, repo string
}

func readTap1(root table) *tap1Table {
	t, ok := root.optSub("tap")
	if !ok {
		return nil
	}
	t.only("kind", "repo")
	return &tap1Table{kind: t.str("kind"), repo: t.optStr("repo", "")}
}

// tap1 is a schema 1 [tap] as schema 2's output: the project's name its
// token, and no template, so press patches the tap's own file.
func tap1(d *doc, p Project, tap tap1Table) Outputs {
	out := &TapOutput{Kind: TapKind(tap.kind), Token: p.Name}
	switch out.Kind {
	case TapKindFormula:
		checkFormula(d, p.Package, p.Binary)
		return Outputs{Formula: out}
	case TapKindCask:
		checkCask(d, p.Package)
		return Outputs{Cask: out}
	}
	d.fail("tap.kind must be formula or cask")
	return Outputs{}
}

// appStore1Table is a schema 1 [appstore].
type appStore1Table struct {
	project, scheme string
	internalOnly    bool
}

func readAppStore1(root table) *appStore1Table {
	t, ok := root.optSub("appstore")
	if !ok {
		return nil
	}
	t.only("project", "scheme", "internal_only")
	return &appStore1Table{project: t.str("project"), scheme: t.str("scheme"), internalOnly: t.boolean("internal_only", false)}
}

// appStore1 is a schema 1 App Store project: its Xcode project archived in
// the checkout for TestFlight, refused beside a Mac release's tables.
func appStore1(d *doc, p Project, tap *tap1Table, s appStore1Table) (Project, error) {
	var mac []string
	for _, given := range []struct {
		table string
		has   bool
	}{
		{"[[app]]", len(p.Apps) > 0}, {"[binary]", p.Binary != nil}, {"[package]", p.Package != nil}, {"[tap]", tap != nil},
	} {
		if given.has {
			mac = append(mac, given.table)
		}
	}
	if len(mac) > 0 {
		d.fail("[appstore] ships an app to App Store Connect, and %s a Mac release: a project is one or the other", joinTables(mac))
		return Project{}, d.err
	}
	if !strings.HasSuffix(s.project, ".xcodeproj") || strings.HasPrefix(s.project, "/") || slices.Contains(strings.Split(s.project, "/"), "..") {
		d.fail("appstore.project must name an Xcode project in the repository, as App.xcodeproj")
		return Project{}, d.err
	}
	if d.err != nil {
		return Project{}, d.err
	}
	p.Xcode = &Xcode{Project: s.project, Scheme: s.scheme, Platform: PlatformIOS}
	p.Outputs = Outputs{TestFlight: &TestFlight{InternalOnly: s.internalOnly}}
	p.BuildInCheckout = true
	return p, nil
}
