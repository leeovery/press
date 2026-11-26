// Package tap is the Homebrew tap's file, as press makes it: a schema 2
// template rendered, or a schema 1 file patched, and the payload the tap's
// workflow reads. A file the workflow would refuse is refused here first,
// but for its Ruby, which the workflow alone checks. Each refusal is said
// of the file as "it", for the caller to say which file.
package tap

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

// versionPlaceholder is the placeholder every template fills with the
// version.
const versionPlaceholder = "version"

// placeholder is a template's placeholder: double braces, so Ruby's
// #{version} passes through untouched.
var placeholder = regexp.MustCompile(`\{\{([^{}]*)\}\}`)

// Values are what a tap file is filled with: the version, and each
// archive's sum by the placeholder it fills, as SumName names it.
type Values struct {
	Version string
	Sums    map[string]string
}

// SumName is the placeholder an archive's sum fills: sha256 for a release's
// one archive, sha256_<os>_<arch> for a target's.
func SumName(a config.Archive) string {
	if a.Target == nil {
		return "sha256"
	}
	return "sha256_" + a.Target.Dir()
}

// mustFill reports whether the sum named must fill a placeholder: a Mac
// archive's, or the one archive's. A linux archive ships on the GitHub
// release, and a formula needn't install it.
func mustFill(name string) bool {
	return name == "sha256" || strings.HasPrefix(name, "sha256_darwin_")
}

// fills are the values by the placeholder each fills.
func (v Values) fills() map[string]string {
	fills := maps.Clone(v.Sums)
	if fills == nil {
		fills = map[string]string{}
	}
	fills[versionPlaceholder] = v.Version
	return fills
}

// Render fills template, o's, with values. It refuses a template without
// {{version}}, a placeholder values don't fill, a Mac archive's sum it
// leaves unused, and a file the tap's workflow would refuse.
func Render(o config.TapOutput, template string, values Values) (string, error) {
	if err := CheckToken(o); err != nil {
		return "", err
	}
	if !strings.Contains(template, "{{"+versionPlaceholder+"}}") {
		return "", failure.Fail("it has no {{version}}", `give it the line '  version "{{version}}"'`)
	}
	fills := values.fills()
	var unknown []string
	used := map[string]bool{}
	rendered := placeholder.ReplaceAllStringFunc(template, func(found string) string {
		name := found[2 : len(found)-2]
		value, ok := fills[name]
		if !ok {
			if !slices.Contains(unknown, found) {
				unknown = append(unknown, found)
			}
			return found
		}
		used[name] = true
		return value
	})
	if len(unknown) > 0 {
		return "", unknownPlaceholders(unknown, fills)
	}
	if err := checkSumsUsed(o, values, used); err != nil {
		return "", err
	}
	if err := checkFile(o, rendered, values.Version); err != nil {
		return "", err
	}
	return rendered, nil
}

// unknownPlaceholders refuses the placeholders unknown, naming those fills
// fills.
func unknownPlaceholders(unknown []string, fills map[string]string) error {
	what := "it holds " + unknown[0] + ", which isn't a placeholder press fills for this release"
	if len(unknown) > 1 {
		what = "it holds " + strings.Join(unknown, ", ") + ", which aren't placeholders press fills for this release"
	}
	return failure.Fail(what, "the placeholders are "+braced(slices.Sorted(maps.Keys(fills))))
}

// checkSumsUsed refuses a template that leaves a sum it must fill unused,
// as one whose on_intel block named the arm64 sum would: that archive's sum
// would ship nowhere, and another's in its place.
func checkSumsUsed(o config.TapOutput, values Values, used map[string]bool) error {
	var unused []string
	for _, name := range slices.Sorted(maps.Keys(values.Sums)) {
		if mustFill(name) && !used[name] {
			unused = append(unused, name)
		}
	}
	switch len(unused) {
	case 0:
		return nil
	case 1:
		return failure.Fail(
			fmt.Sprintf("it leaves %s unused, so the %s would hold no sum for its archive", braced(unused), o.Kind),
			"put it where that archive's sha256 goes",
		)
	}
	return failure.Fail(
		fmt.Sprintf("it leaves %s unused, so the %s would hold no sum for their archives", braced(unused), o.Kind),
		"put each where its archive's sha256 goes",
	)
}

// braced is names as placeholders, in order.
func braced(names []string) string {
	said := make([]string, len(names))
	for i, name := range names {
		said[i] = "{{" + name + "}}"
	}
	return strings.Join(said, ", ")
}
