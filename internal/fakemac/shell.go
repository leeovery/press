package fakemac

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/gobuild"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// Builds is what the Mac's builds make: the binaries go build writes and the apps
// a test's builders make.
type Builds struct {
	// Prints is what a binary go build makes prints, run with its version
	// flags: {stamp} is the value -ldflags' -X stamps; "" is that alone.
	Prints string
	// GoEnv are the settings go env -w set, by name, which go reads where
	// the variable is empty or unset.
	GoEnv map[string]string
	// Intel is a Mac without Apple silicon. Neither Mac has Rosetta, so each
	// runs its own chip's binaries alone.
	Intel bool

	builders map[string]Builder
}

// Builder makes what a build command makes, run as c, given the command's
// words, its program first: an error fails the command, saying it.
type Builder func(c runner.Command, words []string) error

func newBuilds() *Builds { return &Builds{GoEnv: map[string]string{}, builders: map[string]Builder{}} }

// Register has the Mac run build for each build command whose program, its
// first word, is program, ahead of its own go build. A program of two words,
// as "go run", takes the commands beginning with both, ahead of one
// registered for the first alone.
func (b *Builds) Register(program string, build Builder) { b.builders[program] = build }

// builder is the builder registered for the build command words, and
// whether there's one.
func (b *Builds) builder(words []string) (Builder, bool) {
	if len(words) > 1 {
		if build, registered := b.builders[words[0]+" "+words[1]]; registered {
			return build, true
		}
	}
	build, registered := b.builders[words[0]]
	return build, registered
}

// App is what WriteApp lays an app out as.
type App struct {
	Identifier, Version string
}

// WriteApp lays an app out at path, as a build would, unsigned: its
// Info.plist naming a, and its main executable, named as the app, built for
// both chips.
func WriteApp(path string, a App) error {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if err := os.MkdirAll(filepath.Join(path, "Contents"), 0o755); err != nil {
		return err
	}
	err := WritePlist(filepath.Join(path, "Contents", "Info.plist"), map[string]any{
		"CFBundleExecutable":         name,
		"CFBundleIdentifier":         a.Identifier,
		"CFBundleShortVersionString": a.Version,
	})
	if err != nil {
		return err
	}
	return WriteBuilt(filepath.Join(path, "Contents", "MacOS", name), Built{Archs: []string{"arm64", "x86_64"}})
}

// assignment is a word setting a variable for the command it comes before.
var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// shell simulates sh -c running a build command, the variables it sets
// first added to its environment: by the builder a test registered for its
// program, else go build.
func (m *Mac) shell(c runner.Command) runner.Result {
	if len(c.Args) != 2 || c.Args[0] != "-c" {
		return m.unexpected(c)
	}
	words, err := shell.Split(c.Args[1])
	for err == nil && len(words) > 0 && assignment.MatchString(words[0]) {
		c.Env = append(slices.Clone(c.Env), words[0])
		words = words[1:]
	}
	if err != nil || len(words) == 0 {
		return m.unexpected(c)
	}
	if build, registered := m.Builds.builder(words); registered {
		return done(build(c, words))
	}
	if len(words) > 1 && words[0] == "go" && words[1] == "build" {
		return m.goBuild(c, words[2:])
	}
	return m.unexpected(c)
}

// goBuilding is a go build's settings, from its flags and environment.
type goBuilding struct {
	out, ldflags, tags, pkg string
	trimpath, noVCS         bool
}

// goBuild simulates go build with args, writing the binary -o names: built
// for GOOS and GOARCH, by default this Mac's, Apple silicon, with the tags
// and the version stamped as GOFLAGS and the flags give them, the levels
// and modes go's settings give, and the commit its folder holds, as go
// reads it.
func (m *Mac) goBuild(c runner.Command, args []string) runner.Result {
	env := environ(c.Env)
	flags := strings.Fields(m.Builds.setting(env, "GOFLAGS"))
	var g goBuilding
	if err := g.read(append(flags, args...)); err != nil {
		return failed(2, err.Error())
	}
	if g.out == "" {
		return m.unexpected(c)
	}
	target := config.Target{OS: cmp.Or(env["GOOS"], "darwin"), Arch: cmp.Or(env["GOARCH"], "arm64")}
	built := Built{Go: map[string]string{
		"GOOS":        target.OS,
		"GOARCH":      target.Arch,
		"CGO_ENABLED": cmp.Or(env["CGO_ENABLED"], "1"),
	}, Version: m.prints(g.ldflags), Package: g.importPath()}
	g.stamp(built.Go)
	m.Builds.stampSettings(env, target, built.Go)
	if !g.noVCS {
		if err := m.Repo.stampVCS(c.Dir, built.Go); err != nil {
			return failed(1, err.Error())
		}
	}
	if target.Darwin() {
		built.Archs = []string{gobuild.Chip(target)}
	}
	out := g.out
	if !filepath.IsAbs(out) {
		out = filepath.Join(c.Dir, out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return failed(1, err.Error())
	}
	return done(WriteBuilt(out, built))
}

// read reads go build's flags among args: -o, -ldflags and -tags with their
// values, as the next word or after =, and -trimpath and -buildvcs=false;
// any other word is the package, or a flag the Mac doesn't model.
func (g *goBuilding) read(args []string) error {
	for i := 0; i < len(args); i++ {
		name, value, given := strings.Cut(args[i], "=")
		takes := slices.Contains([]string{"-o", "-ldflags", "-tags"}, name)
		if takes && !given {
			if i+1 >= len(args) {
				return errors.New("flag needs an argument: " + name)
			}
			i++
			value = args[i]
		}
		switch name {
		case "-o":
			g.out = value
		case "-ldflags":
			g.ldflags = value
		case "-tags":
			tags, err := tagList(value)
			if err != nil {
				return err
			}
			g.tags = tags
		case "-trimpath":
			g.trimpath = true
		case "-buildvcs":
			g.noVCS = value == "false"
		default:
			if strings.HasPrefix(name, "-") {
				return errors.New("fakemac doesn't model go build's flag " + name)
			}
			g.pkg = args[i]
		}
	}
	return nil
}

// tagList is -tags' value as go stamps it, a comma between each, read as go
// reads it: a value with a space is a space-separated list, refused where a
// tag in it holds a comma; any other is split on its commas.
func tagList(value string) (string, error) {
	if strings.Contains(value, " ") {
		tags := strings.Fields(value)
		if slices.ContainsFunc(tags, func(tag string) bool { return strings.Contains(tag, ",") }) {
			return "", errors.New("go: -tags space-separated list contains comma")
		}
		return strings.Join(tags, ","), nil
	}
	var tags []string
	for tag := range strings.SplitSeq(value, ",") {
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	return strings.Join(tags, ","), nil
}

// importPath is the import path of the package go build builds, in the
// module example.com: ./cmd/kit is example.com/cmd/kit.
func (g goBuilding) importPath() string {
	return path.Join("example.com", strings.TrimPrefix(cmp.Or(g.pkg, "."), "./"))
}

// stamp sets the flags go build stamps into what it builds: -ldflags not
// under -trimpath, which can hold a path, as real go does (go.dev/issue/52372).
func (g goBuilding) stamp(settings map[string]string) {
	if g.ldflags != "" && !g.trimpath {
		settings["-ldflags"] = g.ldflags
	}
	if g.tags != "" {
		settings["-tags"] = g.tags
	}
	if g.trimpath {
		settings["-trimpath"] = "true"
	}
}

// setting is go's setting name in a command's env: the variable's, else
// what go env -w set.
func (b *Builds) setting(env map[string]string, name string) string {
	return cmp.Or(env[name], b.GoEnv[name])
}

// stampSettings sets what go stamps of its settings into a build for t in
// env: an experiment and a FIPS 140 mode where they're set, and the chip's
// level, its baseline unless set.
func (b *Builds) stampSettings(env map[string]string, t config.Target, settings map[string]string) {
	if v := b.setting(env, "GOEXPERIMENT"); v != "" {
		settings["GOEXPERIMENT"] = v
	}
	if v := b.setting(env, "GOFIPS140"); v != "" && v != "off" {
		settings["GOFIPS140"] = v
	}
	switch t.Arch {
	case "amd64":
		settings["GOAMD64"] = cmp.Or(b.setting(env, "GOAMD64"), "v1")
	case "arm64":
		settings["GOARM64"] = cmp.Or(b.setting(env, "GOARM64"), "v8.0")
	}
}

// prints is what a binary whose -ldflags are ldflags prints, by Prints.
func (m *Mac) prints(ldflags string) string {
	stamp := ""
	words := strings.Fields(ldflags)
	for i, w := range words {
		if w == "-X" && i+1 < len(words) {
			_, stamp, _ = strings.Cut(words[i+1], "=")
		}
	}
	if m.Builds.Prints == "" {
		return stamp
	}
	return strings.ReplaceAll(m.Builds.Prints, "{stamp}", stamp)
}

// stampVCS sets what go stamps of the checkout at dir, a worktree or the
// repository's own: its commit, and whether it's modified, as git status
// would say, with a tracked file changed or gone, or one untracked that git
// doesn't ignore. A folder outside the repository stamps nothing.
func (r *Repo) stampVCS(dir string, settings map[string]string) error {
	commit, found := r.Worktrees[dir]
	if dir == r.Root {
		commit, found = r.Head, true
	}
	if !found {
		return nil
	}
	modified, err := r.modified(dir, commit)
	if err != nil {
		return err
	}
	settings["vcs"] = "git"
	settings["vcs.revision"] = commit
	settings["vcs.modified"] = strconv.FormatBool(modified)
	return nil
}

// modified reports whether the checkout at dir differs from commit as
// stampVCS reads it.
func (r *Repo) modified(dir, commit string) (bool, error) {
	tracked := r.Commits[commit]
	seen := 0
	changed := false
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || changed {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		text, isTracked := tracked[rel]
		if !isTracked {
			changed = !slices.ContainsFunc(r.Ignored, func(p string) bool { return under(rel, p) })
			return nil
		}
		seen++
		data, err := os.ReadFile(path)
		changed = err == nil && string(data) != text
		return err
	})
	return changed || seen < len(tracked), err
}

// environ is a command's environment, by name.
func environ(env []string) map[string]string {
	vars := map[string]string{}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		vars[name] = value
	}
	return vars
}
