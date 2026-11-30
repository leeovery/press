package tap

import (
	"fmt"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

// CheckToken refuses an output whose token the tap takes no file for, as a
// schema 1 project's name, its token, may be.
func CheckToken(o config.TapOutput) error {
	if config.IsToken(o.Token) {
		return nil
	}
	return failure.Fail(
		fmt.Sprintf("the tap takes no %s named %s: a tap's names are lower-case letters, digits and dashes, starting with a letter or digit", o.Kind, o.Token),
		fmt.Sprintf("move the project to schema 2, naming its %s with output.%s.token (%s)", o.Kind, o.Kind, failure.Doc("reference/press-toml.md")),
	)
}

// checkFile refuses a file of o the tap can't take, but for its Ruby, which
// press doesn't check: one without the version line, two spaces in, which
// press reads to never take the tap back a version; a formula without its
// class's line, or a cask without its token's. Each refusal is said of the
// file as "it".
func checkFile(o config.TapOutput, text, version string) error {
	lines := strings.Split(text, "\n")
	if line := versionLine(version); !slices.Contains(lines, line) {
		return failure.Fail(
			fmt.Sprintf("it has no line '%s'", line),
			`give it the line '  version "{{version}}"', two spaces in, as press reads it`,
		)
	}
	return checkDeclaration(o, lines)
}

// checkDeclaration refuses lines, o's file, without the line declaring it: a
// formula's class, as Homebrew derives it from the token, or a cask's token.
func checkDeclaration(o config.TapOutput, lines []string) error {
	line := `cask "` + o.Token + `" do`
	if o.Kind == config.TapKindFormula {
		class, ok := FormulaClass(o.Token)
		if !ok {
			return noClass(o.Token, class)
		}
		line = "class " + class + " < Formula"
	}
	if !slices.Contains(lines, line) {
		return failure.Fail(fmt.Sprintf("it has no line '%s', as Homebrew needs of the %s %s", line, o.Kind, o.Token), fmt.Sprintf("give it the line '%s'", line))
	}
	return nil
}

// noClass refuses the formula token, whose class Homebrew derives as class,
// one Ruby can't declare.
func noClass(token, class string) error {
	if strings.Contains(class, "-") {
		return failure.Fail(
			fmt.Sprintf("it can't declare the formula %s: Homebrew's class for it, %s, keeps a dash", token, class),
			"name the formula with no dash last and no two together",
		)
	}
	return failure.Fail(
		fmt.Sprintf("it can't declare the formula %s: Homebrew's class for it, %s, starts with a digit", token, class),
		"name the formula starting with a letter",
	)
}

// FormulaClass is the class a formula of token declares, as Homebrew derives
// it for the names a token may have: its first letter, and each letter or
// digit after a dash, upper case, those dashes dropped. Where that leaves a
// dash, as two together or one last do, or starts with a digit, it's no
// class Ruby has.
func FormulaClass(token string) (class string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(token); i++ {
		if token[i] == '-' && i+1 < len(token) && token[i+1] != '-' {
			i++
			b.WriteString(strings.ToUpper(token[i : i+1]))
			continue
		}
		b.WriteByte(token[i])
	}
	class = b.String()
	if class != "" {
		class = strings.ToUpper(class[:1]) + class[1:]
	}
	return class, class != "" && class[0] >= 'A' && class[0] <= 'Z' && !strings.Contains(class, "-")
}
