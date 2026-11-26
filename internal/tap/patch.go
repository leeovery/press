package tap

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

// The lines Patch reads and changes in a schema 1 tap file.
var (
	versionRule = regexp.MustCompile(`^  version "[^"]*"$`)
	caskSumRule = regexp.MustCompile(`^  sha256 "[0-9a-f]*"$`)
	sumRule     = regexp.MustCompile(`^(\s+)sha256 "[0-9a-f]*"$`)
	urlRule     = regexp.MustCompile(`^\s+url `)
	endRule     = regexp.MustCompile(`^\s*end\s*$`)
)

// formulaTargets are the targets whose sums a schema 1 formula holds, each
// after its url.
var formulaTargets = []config.Target{{OS: "darwin", Arch: "arm64"}, {OS: "darwin", Arch: "amd64"}}

// Patch changes current, the tap's schema 1 file of o, to values' version
// and sums. A formula takes its version on its one version line, and each
// Mac target's sum on the sha256 line after the one url line naming that
// target, before the next url or the block's end; a cask takes its version
// and its one sum. A file of any other shape is refused, saying how it
// differs, as is one the tap's workflow would refuse.
func Patch(o config.TapOutput, current string, values Values) (string, error) {
	if err := CheckToken(o); err != nil {
		return "", err
	}
	lines := strings.Split(current, "\n")
	if err := patchLines(o.Kind, lines, values); err != nil {
		return "", failure.Fail(err.Error(), fmt.Sprintf("move %s to schema 2, with the tap's file as its template (docs/phase-2-plan.md §2.4, §2.6)", o.Token))
	}
	patched := strings.Join(lines, "\n")
	if err := checkFile(o, patched, values.Version); err != nil {
		return "", err
	}
	return patched, nil
}

// patchLines patches lines, a file of kind, in place, saying how a file of
// another shape differs.
func patchLines(kind config.TapKind, lines []string, values Values) error {
	if err := replaceOne(lines, versionRule, versionLine(values.Version), `  version "…"`); err != nil {
		return err
	}
	switch kind {
	case config.TapKindFormula:
		return patchTargetSums(lines, values)
	case config.TapKindCask:
		return replaceOne(lines, caskSumRule, `  sha256 "`+values.Sums["sha256"]+`"`, `  sha256 "…"`)
	}
	return fmt.Errorf("press patches a formula or a cask, not a %s", kind)
}

// replaceOne replaces the one line of lines rule matches with line, refusing
// lines with none or several, said as shape.
func replaceOne(lines []string, rule *regexp.Regexp, line, shape string) error {
	at := matching(lines, func(l string) bool { return rule.MatchString(l) })
	if len(at) != 1 {
		return fmt.Errorf("it has %d lines '%s', not one", len(at), shape)
	}
	lines[at[0]] = line
	return nil
}

// patchTargetSums gives each Mac target's sha256 line its sum, refusing two
// targets whose sums are one line.
func patchTargetSums(lines []string, values Values) error {
	patched := map[int]string{}
	for _, t := range formulaTargets {
		at, err := targetSumLine(lines, t)
		if err != nil {
			return err
		}
		if other, taken := patched[at]; taken {
			return fmt.Errorf("its url lines naming %s and %s share one sha256 line", other, t.Dir())
		}
		patched[at] = t.Dir()
		sum, built := values.Sums["sha256_"+t.Dir()]
		if !built {
			return fmt.Errorf("its url naming %s is for an archive this release doesn't build", t.Dir())
		}
		m := sumRule.FindStringSubmatch(lines[at])
		lines[at] = m[1] + `sha256 "` + sum + `"`
	}
	return nil
}

// targetSumLine is the index of t's sha256 line: the first after t's one url
// line, before the next url line or the end of its block.
func targetSumLine(lines []string, t config.Target) (int, error) {
	name := "_" + t.Dir()
	urls := matching(lines, func(l string) bool { return urlRule.MatchString(l) && strings.Contains(l, name) })
	if len(urls) != 1 {
		return 0, fmt.Errorf("it has %d url lines naming %s, not one", len(urls), t.Dir())
	}
	for i := urls[0] + 1; i < len(lines) && !urlRule.MatchString(lines[i]) && !endRule.MatchString(lines[i]); i++ {
		if sumRule.MatchString(lines[i]) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("no sha256 line follows its url naming %s before the next url or the block's end", t.Dir())
}

// matching are the indexes of the lines match takes.
func matching(lines []string, match func(string) bool) []int {
	var at []int
	for i, l := range lines {
		if match(l) {
			at = append(at, i)
		}
	}
	return at
}
