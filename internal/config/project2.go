package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/version"
)

// slugRule is lower-case letters, digits and dashes, starting with a letter
// or digit: what names a tap's file, a process and a workflow.
var slugRule = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// tagRule is what a tag pattern holds beside {version}.
var tagRule = regexp.MustCompile(`^[A-Za-z0-9._/-]*$`)

// configFile is the project's config, which a release never changes
// between the build and the tag.
const configFile = ".press.toml"

// TapsFolder is the cache's folder of press's clones of the taps, which no
// project's cache folder may be.
const TapsFolder = "taps"

// IsToken reports whether token can name a tap's file: lower-case letters,
// digits and dashes, starting with a letter or digit, as Homebrew names a
// formula or cask. A schema 1 project's name, its token, may not be one.
func IsToken(token string) bool { return slugRule.MatchString(token) }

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
		d.fail("press doesn't ship to the Mac App Store yet: [output.mac_app_store] is planned")
	}
	checkName(d, r.Name)
	if strings.EqualFold(r.Name, TapsFolder) {
		d.failFix("give the project another name", "name can't be %s: press keeps its clones of the taps in the cache's %s folder", r.Name, TapsFolder)
	}
	checkPaths(d, "worktree_include", r.WorktreeInclude)
	checkProcess(d, r.Project)
	checkTag(d, r.Tag)
	checkBookkeeping(d, r.Bookkeeping)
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
	root.only("schema", "name", "worktree_include", "process", "workflows", "tag", "bookkeeping", "app", "binary", "xcode", "package", "output")
	r := project2{
		Schema:          2,
		Source:          root.d.file,
		Name:            root.str("name"),
		WorktreeInclude: root.optStrs("worktree_include"),
		Process:         root.optStr("process", ""),
		Tag:             root.optStr("tag", version.DefaultTag),
		Bookkeeping:     readBookkeeping(root),
		Apps:            readApps(root),
		tokenGiven:      map[TapKind]bool{},
	}
	if w, ok := root.optSub("workflows"); ok {
		r.Workflows = readWorkflows(w)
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
	t.only("token", "template")
	r.tokenGiven[kind] = t.has("token")
	token := t.optStr("token", r.Name)
	return &TapOutput{
		Kind:     kind,
		Token:    token,
		Template: t.optStr("template", "packaging/homebrew/"+token+".rb"),
	}
}

// checkPaths refuses a path key lists that isn't a plain path inside the
// repository, or one listed twice. A glob's characters and a backslash,
// which escapes the next in a pathspec, are refused, so git reads each
// path as written.
func checkPaths(d *doc, key string, paths []string) {
	seen := make(map[string]bool)
	for _, p := range paths {
		if !inRepo(p) || strings.ContainsAny(p, `*?[\`) {
			d.failFix("give each relative, inside the repository, with no .., glob or backslash", "%s holds %s, which isn't a path inside the repository", key, p)
		}
		if seen[p] {
			d.fail("%s lists %s twice", key, p)
		}
		seen[p] = true
	}
}

// readBookkeeping reads the bookkeeping list: each entry a path, or a table
// of a path and the line pattern it may change on. An empty list is none.
func readBookkeeping(root table) []Bookkeeping {
	v, ok := root.m["bookkeeping"]
	if !ok {
		return nil
	}
	list, ok := listOf(v)
	if !ok {
		root.d.fail("bookkeeping must be a list of paths, or of { path, line } tables")
		return nil
	}
	var entries []Bookkeeping
	for _, item := range list {
		switch e := item.(type) {
		case string:
			entries = append(entries, readWhole(root.d, e))
		case map[string]any:
			entries = append(entries, readLine(root.child("bookkeeping", e)))
		default:
			root.d.fail("bookkeeping must be a list of paths, or of { path, line } tables")
			return nil
		}
	}
	return entries
}

// listOf is v as a list, as the TOML decoder gives an array: as []any, or,
// where each of its elements is a table, as []map[string]any.
func listOf(v any) ([]any, bool) {
	switch list := v.(type) {
	case []any:
		return list, true
	case []map[string]any:
		out := make([]any, len(list))
		for i, m := range list {
			out[i] = m
		}
		return out, true
	}
	return nil, false
}

// readWhole reads a bookkeeping path that may change whole: a folder may be
// written with a / after it.
func readWhole(d *doc, path string) Bookkeeping {
	if path == "" {
		d.failFix(`give each file's path, as "CHANGELOG.md"`, "bookkeeping holds an empty path")
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return Bookkeeping{Path: path}
}

// readLine reads a bookkeeping table, t: a file's path, and the line it may
// change on.
func readLine(t table) Bookkeeping {
	t.only("path", "line")
	b := Bookkeeping{Path: t.optStr("path", ""), Line: t.optStr("line", "")}
	switch {
	case t.d.err != nil:
	case b.Path == "" && b.Line == "":
		t.d.failFix(`give it a path, as "CHANGELOG.md" or { path = "Info.plist", line = "<string>{version}</string>" }`, "a bookkeeping entry has no path")
	case b.Path == "":
		t.d.failFix(fmt.Sprintf("name the file the line is in, as { path = \"VERSION\", line = %q }", b.Line), "bookkeeping's entry with line %q has no path", b.Line)
	case b.Line == "":
		t.d.failFix(fmt.Sprintf("write a file that may change whole as its path alone, %q", b.Path), "bookkeeping's entry for %s has no line", b.Path)
	case strings.HasSuffix(b.Path, "/"):
		t.d.failFix("name the file the line is in", "bookkeeping's entry for %s names a folder, and a line is a file's", b.Path)
	}
	return b
}

// checkProcess refuses a project that both names a process and writes its
// own workflows.
func checkProcess(d *doc, p Project) {
	if p.Process != "" && p.Workflows != nil {
		d.failFix("keep process, to take "+p.Process+" whole, or [workflows], to write the project's own",
			"process names %s, and [workflows] writes the project's own: a project takes one or the other", p.Process)
	}
}

// checkTag refuses a tag pattern that doesn't hold {version} once, holds a
// character a tag of press's can't, or makes a tag git refuses.
func checkTag(d *doc, tag string) {
	if strings.Count(tag, version.Placeholder) != 1 {
		d.fail("tag must hold {version} exactly once, as v{version}")
		return
	}
	if !tagRule.MatchString(strings.Replace(tag, version.Placeholder, "", 1)) {
		d.fail("tag is %s, and beside {version} a tag holds only letters, digits, ., _, / and -", tag)
		return
	}
	filled := version.Tag(tag, "1.2.3")
	for _, r := range gitTagRules() {
		if r.breaks(filled) {
			d.failFix("give one git takes, as v{version} or release/v{version}", "tag %s %s", tag, r.why)
			return
		}
	}
}

// gitTagRule is a way a tag git refuses is shaped, and why it's refused.
type gitTagRule struct {
	breaks func(tag string) bool
	why    string
}

// gitTagRules are the tags git refuses that tagRule's characters can make.
func gitTagRules() []gitTagRule {
	return []gitTagRule{
		{func(t string) bool { return strings.HasPrefix(t, "-") }, "starts with -, which git reads as an option"},
		{func(t string) bool { return strings.HasPrefix(t, "/") }, "starts with /, an empty folder"},
		{func(t string) bool { return strings.Contains(t, "//") }, "holds //, an empty folder"},
		{func(t string) bool { return strings.Contains(t, "..") }, "holds .., which git reads as a range"},
		{func(t string) bool { return strings.HasPrefix(t, ".") || strings.Contains(t, "/.") }, "has a part starting with ., which git refuses"},
		{func(t string) bool { return strings.HasSuffix(t, "/") }, "ends with /, an empty folder"},
		{func(t string) bool { return strings.HasSuffix(t, ".lock") }, "ends with .lock, which git keeps for its locks"},
		{func(t string) bool { return strings.HasSuffix(t, ".") }, "ends with ., which git refuses"},
	}
}

// checkBookkeeping refuses a bookkeeping path that isn't a plain path inside
// the repository, one listed twice, or .press.toml, a line pattern that
// doesn't hold {version} once, on one line, with text beside it, and one in
// a folder listed whole. {version} alone would match every number in the
// file.
func checkBookkeeping(d *doc, entries []Bookkeeping) {
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.Path
	}
	checkPaths(d, "bookkeeping", paths)
	for _, e := range entries {
		switch {
		case e.Path == configFile:
			d.failFix("take "+configFile+" out of bookkeeping", "bookkeeping lists %s, and a change to it changes what's built", configFile)
		case e.Line == "":
		case strings.Count(e.Line, version.Placeholder) != 1:
			d.fail("bookkeeping's line for %s must hold {version} exactly once, as MARKETING_VERSION = {version}", e.Path)
		case strings.ContainsAny(e.Line, "\r\n"):
			d.fail("bookkeeping's line for %s must be one line", e.Path)
		case strings.TrimSpace(e.Line) == version.Placeholder:
			d.failFix(fmt.Sprintf("list a file holding the version alone whole, as %q, or give the line's text beside {version}, as VERSION = {version}", e.Path),
				"bookkeeping's line for %s is {version} alone, which matches every number in the file", e.Path)
		default:
			checkUnderWhole(d, entries, e)
		}
	}
}

// checkUnderWhole refuses e, a path with a line pattern, in a folder entries
// list whole, which lets it change whole.
func checkUnderWhole(d *doc, entries []Bookkeeping, e Bookkeeping) {
	for _, w := range entries {
		if w.Line == "" && strings.HasPrefix(e.Path, w.Path+"/") {
			d.failFix(fmt.Sprintf("take %s's entry out, or list what else %s holds in place of it", e.Path, w.Path),
				"bookkeeping lists %s whole, so %s may change whole, whatever its line", w.Path, e.Path)
			return
		}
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

// checkEmbedded refuses an embedded app with no binary to ship it inside,
// which would ship nowhere: schema 1 reads it as the Python press did.
func checkEmbedded(d *doc, apps []App, b *Binary) {
	if b != nil {
		return
	}
	if i := slices.IndexFunc(apps, func(a App) bool { return a.Embed != "" }); i >= 0 {
		d.failFix(fmt.Sprintf("give a [binary] to embed it in, or take app[%d].embed out", i), "app[%d] is embedded, and there's no [binary] to ship it inside", i)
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
	checkEmbedded(d, r.Apps, r.Binary)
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

// checkTap refuses a tap output whose token or template can't be used.
func (r *project2) checkTap(d *doc, o *TapOutput) {
	key := "output." + string(o.Kind)
	if !IsToken(o.Token) {
		if r.tokenGiven[o.Kind] {
			d.fail("%s.token must be lower-case letters, digits and -, as widget", key)
		} else {
			d.failFix("give "+key+".token", "%s.token is the name, %s, which isn't lower-case letters, digits and -", key, r.Name)
		}
	}
	if !inRepo(o.Template) {
		d.fail("%s.template must be a path in the repository", key)
	}
}
