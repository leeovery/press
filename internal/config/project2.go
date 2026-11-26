package config

import (
	"regexp"
	"strings"
)

// tokenRule is what names a tap's file, as the tap's workflow takes it.
var tokenRule = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// IsToken reports whether token can name a tap's file: lower-case letters,
// digits and dashes, starting with a letter or digit, as the tap's workflow
// takes it. A schema 1 project's name, its token, may not be one.
func IsToken(token string) bool { return tokenRule.MatchString(token) }

// project2 is a schema 2 file as read, before its rules are checked.
type project2 struct {
	Project
	flags       string
	rawTargets  []string
	macAppStore bool
	tokenGiven  map[TapKind]bool
}

// loadSchema2 reads a schema 2 file.
func loadSchema2(d *doc, root table) (Project, error) {
	r := read2(root)
	if d.err != nil {
		return Project{}, d.err
	}
	if r.macAppStore {
		d.fail("press doesn't ship to the Mac App Store yet: [output.mac_app_store] is planned (DESIGN.md decision 6)")
	}
	checkName(d, r.Name)
	checkIncludes(d, r.WorktreeInclude)
	checkOneRoute(d, r.Project)
	if r.Route() == RouteAppStore || r.Outputs.TestFlight != nil {
		checkAppStore(d, r.Project)
	} else {
		checkDeveloperID(d, &r)
	}
	if d.err != nil {
		return Project{}, d.err
	}
	return r.Project, nil
}

// read2 reads a schema 2 file's keys, refusing what's unknown, missing or of
// the wrong type.
func read2(root table) project2 {
	root.only("schema", "name", "worktree_include", "app", "binary", "xcode", "package", "output")
	r := project2{
		Schema:          2,
		Source:          root.d.file,
		Name:            root.str("name"),
		WorktreeInclude: root.optStrs("worktree_include"),
		Apps:            readApps(root),
		tokenGiven:      map[TapKind]bool{},
	}
	if b, ok := root.optSub("binary"); ok {
		b.only("kind", "identifier", "targets", "build", "version", "version_flags", "tags", "cgo")
		r.Binary = &Binary{
			Kind:       BinaryKind(b.str("kind")),
			Identifier: b.str("identifier"),
			Build:      b.str("build"),
			Version:    b.str("version"),
			Tags:       b.optStrs("tags"),
			CGO:        b.boolean("cgo", false),
		}
		r.rawTargets = b.strs("targets")
		r.flags = b.optStr("version_flags", "--version")
	}
	if x, ok := root.optSub("xcode"); ok {
		x.only("project", "scheme", "platform")
		r.Xcode = &Xcode{Project: x.str("project"), Scheme: x.str("scheme"), Platform: Platform(x.optStr("platform", string(PlatformIOS)))}
	}
	r.Package = readPackage(root)
	if o, ok := root.optSub("output"); ok {
		r.readOutputs(o)
	}
	return r
}

// readOutputs reads [output]'s tables.
func (r *project2) readOutputs(o table) {
	o.only("formula", "cask", "testflight", "mac_app_store")
	r.Outputs.Formula = r.readTap(o, TapKindFormula)
	r.Outputs.Cask = r.readTap(o, TapKindCask)
	if tf, ok := o.optSub("testflight"); ok {
		tf.only("internal_only")
		r.Outputs.TestFlight = &TestFlight{InternalOnly: tf.boolean("internal_only", false)}
	}
	_, r.macAppStore = o.optSub("mac_app_store")
}

// readTap reads [output.formula] or [output.cask]: its token the project's
// name, and its template packaging/homebrew/<token>.rb, unless given.
func (r *project2) readTap(o table, kind TapKind) *TapOutput {
	t, ok := o.optSub(string(kind))
	if !ok {
		return nil
	}
	t.only("token", "template", "repo")
	r.tokenGiven[kind] = t.has("token")
	token := t.optStr("token", r.Name)
	return &TapOutput{
		Kind:     kind,
		Token:    token,
		Template: t.optStr("template", "packaging/homebrew/"+token+".rb"),
		Repo:     t.optStr("repo", ""),
	}
}

// checkIncludes refuses a worktree file that isn't a plain path inside the
// repository, or one listed twice.
func checkIncludes(d *doc, includes []string) {
	seen := make(map[string]bool)
	for _, p := range includes {
		if !inRepo(p) || strings.ContainsAny(p, "*?[") {
			d.failFix("give each relative, inside the repository, with no .. and no glob", "worktree_include holds %s, which isn't a path inside the repository", p)
		}
		if seen[p] {
			d.fail("worktree_include lists %s twice", p)
		}
		seen[p] = true
	}
}

// checkOneRoute refuses a project with tables of both routes: a Mac release's
// and App Store Connect's.
func checkOneRoute(d *doc, p Project) {
	var mac, store []string
	for _, given := range []struct {
		table string
		has   bool
		list  *[]string
	}{
		{"[[app]]", len(p.Apps) > 0, &mac},
		{"[binary]", p.Binary != nil, &mac},
		{"[package]", p.Package != nil, &mac},
		{"[output.formula]", p.Outputs.Formula != nil, &mac},
		{"[output.cask]", p.Outputs.Cask != nil, &mac},
		{"[xcode]", p.Xcode != nil, &store},
		{"[output.testflight]", p.Outputs.TestFlight != nil, &store},
	} {
		if given.has {
			*given.list = append(*given.list, given.table)
		}
	}
	if len(mac) == 0 || len(store) == 0 {
		return
	}
	verb := "ship"
	if len(store) == 1 {
		verb = "ships"
	}
	d.fail("%s %s an app to App Store Connect, and %s a Mac release: a project is one or the other", joinTables(store), verb, joinTables(mac))
}

// checkAppStore refuses an App Store project whose Xcode project or
// TestFlight output is missing, or that names a project outside the
// repository or a platform press doesn't archive for.
func checkAppStore(d *doc, p Project) {
	switch {
	case p.Xcode == nil:
		d.failFix("add [xcode], naming the project and scheme to archive", "[output.testflight] has nothing to upload")
		return
	case p.Outputs.TestFlight == nil:
		d.failFix("add [output.testflight]", "[xcode] archives an app, and nothing ships it")
		return
	}
	if !strings.HasSuffix(p.Xcode.Project, ".xcodeproj") || !inRepo(p.Xcode.Project) {
		d.fail("xcode.project must name an Xcode project in the repository, as App.xcodeproj")
	}
	if p.Xcode.Platform != PlatformIOS {
		d.fail("xcode.platform must be iOS, the one platform press archives for")
	}
}

// checkDeveloperID refuses a Developer ID project that builds nothing, or
// whose apps, binary, package or tap outputs break their rules.
func checkDeveloperID(d *doc, r *project2) {
	checkApps(d, r.Apps)
	checkAppPaths(d, r.Apps)
	if b := r.Binary; b != nil {
		checkKind(d, b)
		b.Targets = readTargets(d, r.rawTargets)
		checkBinary(d, b, r.flags)
	}
	if len(r.Apps) == 0 && r.Binary == nil {
		d.failFix("give an [[app]] or a [binary], with a [package]; or an [xcode] with [output.testflight]", "nothing to build")
		return
	}
	if r.Package == nil {
		d.failFix("add [package], naming the archives they ship in", "package is required with apps or a binary")
		return
	}
	checkPackage(d, r.Package, r.Apps, r.Binary)
	if f := r.Outputs.Formula; f != nil {
		checkFormula(d, r.Package, r.Binary)
		r.checkTap(d, f)
	}
	if c := r.Outputs.Cask; c != nil {
		checkCask(d, r.Package)
		if len(r.Shipped()) == 0 {
			d.failFix("give an [[app]] that isn't embedded", "a cask installs an app, and its archive holds none")
		}
		r.checkTap(d, c)
	}
}

// checkKind refuses a binary of no kind press builds, and go's settings on
// one that isn't go.
func checkKind(d *doc, b *Binary) {
	switch b.Kind {
	case BinaryKindGo:
	case BinaryKindOther:
		if len(b.Tags) > 0 {
			d.fail("binary.tags are go's build tags, and binary.kind is other")
		}
		if b.CGO {
			d.fail("binary.cgo is go's, and binary.kind is other")
		}
	default:
		d.fail("binary.kind must be go or other")
	}
}

// checkTap refuses a tap output whose token, template or repo can't be used.
func (r *project2) checkTap(d *doc, o *TapOutput) {
	key := "output." + string(o.Kind)
	if !IsToken(o.Token) {
		if r.tokenGiven[o.Kind] {
			d.fail("%s.token must be lower-case letters, digits and -, as kit", key)
		} else {
			d.failFix("give "+key+".token", "%s.token is the name, %s, which isn't lower-case letters, digits and -", key, r.Name)
		}
	}
	if !inRepo(o.Template) {
		d.fail("%s.template must be a path in the repository", key)
	}
	if o.Repo != "" && !isRepo(o.Repo) {
		d.fail("%s.repo must be a repository, as owner/name", key)
	}
}
