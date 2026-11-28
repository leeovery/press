package fakemac

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// gotool simulates go: version -m reads what a binary's build was, and env
// with names says each setting go reads. sh -c runs go build.
func (m *Mac) gotool(c runner.Command) runner.Result {
	args := c.Args
	switch {
	case len(args) == 3 && args[0] == "version" && args[1] == "-m":
		return goVersion(args[2])
	case len(args) > 1 && args[0] == "env" && !slices.ContainsFunc(args[1:], func(a string) bool { return strings.HasPrefix(a, "-") }):
		return m.goEnv(environ(c.Env), args[1:])
	}
	return m.unexpected(c)
}

// goEnv says each setting names go reads in env, a line each: the
// variable's, else what go env -w set, else go's default on this Mac.
func (m *Mac) goEnv(env map[string]string, names []string) runner.Result {
	defaults := map[string]string{"GOFIPS140": "off", "GOARM64": "v8.0"}
	if m.Builds.Intel {
		defaults = map[string]string{"GOFIPS140": "off", "GOAMD64": "v1"}
	}
	var out strings.Builder
	for _, name := range names {
		out.WriteString(cmp.Or(m.Builds.setting(env, name), defaults[name]) + "\n")
	}
	return ok(out.String())
}

// goVersion is what go version -m says of the binary at path: its build
// settings, as go lists them.
func goVersion(path string) runner.Result {
	if !exists(path) {
		return failed(1, "go: open "+path+": no such file or directory")
	}
	built, err := ReadBuilt(path)
	if err != nil {
		return failed(1, err.Error())
	}
	if len(built.Go) == 0 {
		return failed(1, path+": could not read Go build info from "+path+": unrecognized file format")
	}
	var out strings.Builder
	out.WriteString(path + ": go1.27\n\tpath\t" + cmp.Or(built.Package, "example.com") + "\n\tbuild\t-buildmode=exe\n\tbuild\t-compiler=gc\n")
	for _, key := range settingsOrder(built.Go) {
		value := built.Go[key]
		if strings.ContainsAny(value, " \t\"") {
			value = `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
		}
		out.WriteString("\tbuild\t" + key + "=" + value + "\n")
	}
	return ok(out.String())
}

// settingsOrder is the order go lists build settings in: the flags, then
// the environment, then the checkout's, then any other.
func settingsOrder(settings map[string]string) []string {
	order := []string{"-ldflags", "-tags", "-trimpath", "CGO_ENABLED", "GOARCH", "GOOS", "vcs", "vcs.revision", "vcs.modified"}
	var keys []string
	for _, key := range order {
		if _, set := settings[key]; set {
			keys = append(keys, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		if !slices.Contains(order, key) {
			keys = append(keys, key)
		}
	}
	return keys
}
