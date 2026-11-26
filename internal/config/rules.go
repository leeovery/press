package config

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/leeovery/press/internal/shell"
)

// The rules both schemas hold a project to, said in today's words.
var (
	nameRule        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	placeholderRule = regexp.MustCompile(`\{([^{}]*)\}`)
	fillRule        = regexp.MustCompile(`\{([a-z]+)\}`)
	repoRule        = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// appTemplates are the templates an app's commands may hold.
func appTemplates() []string { return []string{"version", "out", "dir", "temp", "team"} }

// binaryTemplates are the templates a binary's command may hold.
func binaryTemplates() []string {
	return []string{"version", "out", "dir", "temp", "team", "os", "arch"}
}

// versionTemplates are the templates a version or a sums file's name may
// hold.
func versionTemplates() []string { return []string{"version"} }

// isRepo reports whether s names a GitHub repository, owner/name, neither
// part climbing out of a path it's put in.
func isRepo(s string) bool {
	owner, name, _ := strings.Cut(s, "/")
	return repoRule.MatchString(s) && !slices.Contains([]string{".", ".."}, owner) && !slices.Contains([]string{".", ".."}, name)
}

// targets are the systems and chips a binary may be built for.
func targets() []string {
	return []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"}
}

// Fill is template with each {name} values gives replaced by its value; a
// name values doesn't give is left as it is.
func Fill(template string, values map[string]string) string {
	return fill(template, values, func(s string) string { return s })
}

// FillShell is Fill with each value shell-quoted, as a command's templates
// are filled, so a path with a space stays one word.
func FillShell(template string, values map[string]string) string {
	return fill(template, values, shell.Quote)
}

func fill(template string, values map[string]string, word func(string) string) string {
	return fillRule.ReplaceAllStringFunc(template, func(m string) string {
		v, ok := values[m[1:len(m)-1]]
		if !ok {
			return m
		}
		return word(v)
	})
}

// perTarget reports whether a package's name makes an archive a target.
func perTarget(name string) bool {
	return strings.Contains(name, "{os}") || strings.Contains(name, "{arch}")
}

// checkName refuses a name that can't name a cache folder and logs.
func checkName(d *doc, name string) {
	if !nameRule.MatchString(name) {
		d.fail("name must be letters, digits, ., _ and - only")
	}
}

// checkTemplates refuses a {name} in text, key's value, that allowed doesn't
// hold, naming those it does.
func checkTemplates(d *doc, key, text string, allowed []string) {
	for _, m := range placeholderRule.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(allowed, m[1]) {
			d.fail("%s has {%s}, which isn't one of %s", key, m[1], braced(allowed))
		}
	}
}

// braced lists names as templates, sorted: "{arch}, {dir}, {os}".
func braced(names []string) string {
	sorted := slices.Sorted(slices.Values(names))
	for i, n := range sorted {
		sorted[i] = "{" + n + "}"
	}
	return strings.Join(sorted, ", ")
}

// readApps reads each [[app]] and its [[app.inside]] parts.
func readApps(t table) []App {
	var apps []App
	for _, a := range t.subs("app") {
		a.only("path", "identifier", "entitlements", "build", "embed", "inside")
		app := App{
			Path:         a.str("path"),
			Identifier:   a.str("identifier"),
			Entitlements: a.optStr("entitlements", ""),
			Build:        a.strs("build"),
			Embed:        a.optStr("embed", ""),
		}
		for _, in := range a.subs("inside") {
			in.only("path", "identifier", "entitlements")
			app.Inside = append(app.Inside, Part{Path: in.str("path"), Identifier: in.str("identifier"), Entitlements: in.optStr("entitlements", "")})
		}
		apps = append(apps, app)
	}
	return apps
}

// checkApps refuses an app whose path names no app, whose commands hold a
// template they can't, or with a part outside it, and two apps at a path.
func checkApps(d *doc, apps []App) {
	paths := make(map[string]bool)
	for i, a := range apps {
		key := "app[" + strconv.Itoa(i) + "]"
		if !strings.HasSuffix(a.Path, ".app") || strings.Contains(a.Path, "/") {
			d.fail("%s.path must name an app, as kit.app", key)
		}
		for _, c := range a.Build {
			checkTemplates(d, key+".build", c, appTemplates())
		}
		for _, p := range a.Inside {
			if strings.HasPrefix(p.Path, "/") || slices.Contains(strings.Split(p.Path, "/"), "..") {
				d.fail("%s.inside.path must be a path inside the app", key)
			}
		}
		paths[a.Path] = true
	}
	if len(paths) != len(apps) {
		d.fail("two apps share a path")
	}
}

// checkAppPaths refuses an app whose entitlements, a part's, or the zip it's
// embedded as, isn't a path in the repository. Schema 1 accepts them, as
// the Python press did.
func checkAppPaths(d *doc, apps []App) {
	for i, a := range apps {
		key := "app[" + strconv.Itoa(i) + "]"
		if a.Entitlements != "" && !inRepo(a.Entitlements) {
			d.fail("%s.entitlements must be a path in the repository", key)
		}
		if a.Embed != "" && !inRepo(a.Embed) {
			d.fail("%s.embed must be a path in the repository", key)
		}
		for _, p := range a.Inside {
			if p.Entitlements != "" && !inRepo(p.Entitlements) {
				d.fail("%s.inside.entitlements must be a path in the repository", key)
			}
		}
	}
}

// readTargets reads a binary's targets, refusing one press can't build for
// or one given twice.
func readTargets(d *doc, given []string) []Target {
	seen := make(map[string]bool)
	out := make([]Target, 0, len(given))
	for _, g := range given {
		if !slices.Contains(targets(), g) || seen[g] {
			d.fail("binary.targets must be distinct os/arch pairs among %s", strings.Join(targets(), ", "))
			return nil
		}
		seen[g] = true
		system, arch, _ := strings.Cut(g, "/")
		out = append(out, Target{OS: system, Arch: arch})
	}
	if len(out) == 0 {
		d.fail("binary.targets must be distinct os/arch pairs among %s", strings.Join(targets(), ", "))
	}
	return out
}

// checkBinary refuses a binary whose command or version hold a template they
// can't, and reads its version flags as a shell would split them.
func checkBinary(d *doc, b *Binary, flags string) {
	checkTemplates(d, "binary.build", b.Build, binaryTemplates())
	checkTemplates(d, "binary.version", b.Version, versionTemplates())
	words, err := shell.Split(flags)
	if err != nil {
		d.fail("binary.version_flags isn't words a shell can split: %v", err)
	}
	b.VersionFlags = words
	slices.Sort(b.Tags)
}

// checkPackage refuses a package whose name can't name the archives the
// project's apps and binary ship in, or whose sums file holds a template it
// can't.
func checkPackage(d *doc, p *Package, apps []App, b *Binary) {
	if !strings.HasSuffix(p.Name, ".tar.gz") && !strings.HasSuffix(p.Name, ".zip") {
		d.fail("package.name must end in .tar.gz or .zip")
	}
	each := perTarget(p.Name)
	allowed := versionTemplates()
	if each {
		allowed = []string{"version", "os", "arch"}
	}
	checkTemplates(d, "package.name", p.Name, allowed)
	switch {
	case each && (!strings.Contains(p.Name, "{os}") || !strings.Contains(p.Name, "{arch}")):
		d.fail("package.name names an archive a target with both {os} and {arch}")
	case each && b == nil:
		d.fail("package.name has {os} and {arch}, but there's no [binary] to build for them")
	case !each && b != nil && len(b.Targets) > 1:
		d.failFix("put {os} and {arch} in package.name", "one archive can't hold a binary for each of %d targets", len(b.Targets))
	case !each && len(apps) == 0 && b == nil:
		d.fail("the archive would hold nothing")
	}
	if p.Checksums != "" {
		checkTemplates(d, "package.checksums", p.Checksums, versionTemplates())
	}
}

// checkFormula refuses a formula without an archive for each Mac chip.
func checkFormula(d *doc, p *Package, b *Binary) {
	if p == nil || !perTarget(p.Name) || b == nil ||
		!slices.Contains(b.Targets, Target{OS: "darwin", Arch: "arm64"}) ||
		!slices.Contains(b.Targets, Target{OS: "darwin", Arch: "amd64"}) {
		d.fail("a formula takes an archive for darwin/arm64 and one for darwin/amd64")
	}
}

// checkCask refuses a cask whose package makes an archive a target.
func checkCask(d *doc, p *Package) {
	if p != nil && perTarget(p.Name) {
		d.failFix("drop {os} and {arch} from package.name", "a cask takes one archive")
	}
}
