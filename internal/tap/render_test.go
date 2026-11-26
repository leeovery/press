package tap_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/tap"
)

const (
	arm64Sum = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	amd64Sum = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	zipSum   = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	linuxSum = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

// kitTemplate is packaging/homebrew/kit.rb: the tap's formula with three
// placeholders.
const kitTemplate = `class Kit < Formula
  desc "Set up a Mac from a config repository, and keep it that way"
  homepage "https://github.com/example/kit"
  version "{{version}}"
  license "MIT"

  on_arm do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_arm64.tar.gz"
    sha256 "{{sha256_darwin_arm64}}"
  end
  on_intel do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_amd64.tar.gz"
    sha256 "{{sha256_darwin_amd64}}"
  end
end
`

// The outputs the tests write: kit's formula and sitrep's cask.
var (
	kitFormula   = config.TapOutput{Kind: config.TapKindFormula, Token: "kit"}
	sitrepCask   = config.TapOutput{Kind: config.TapKindCask, Token: "sitrep"}
	placeholders = "the placeholders are {{sha256_darwin_amd64}}, {{sha256_darwin_arm64}}, {{version}}"
)

// formulaValues are a formula's values: version 1.2.3, and a sum for each
// Mac target.
func formulaValues() tap.Values {
	return tap.Values{Version: "1.2.3", Sums: map[string]string{"sha256_darwin_arm64": arm64Sum, "sha256_darwin_amd64": amd64Sum}}
}

func TestRender_FillsTheVersionAndSums(t *testing.T) {
	t.Parallel()
	want := strings.NewReplacer(
		"{{version}}", "1.2.3", "{{sha256_darwin_arm64}}", arm64Sum, "{{sha256_darwin_amd64}}", amd64Sum,
	).Replace(kitTemplate)

	got, err := tap.Render(kitFormula, kitTemplate, formulaValues())

	if err != nil {
		t.Fatalf("Render(kit) error = %v", err)
	}
	if got != want {
		t.Errorf("Render(kit) =\n%s\nwant\n%s", got, want)
	}
}

func TestRender_LeavesRubysInterpolationAlone(t *testing.T) {
	t.Parallel()

	got, err := tap.Render(kitFormula, kitTemplate, formulaValues())

	if err != nil {
		t.Fatalf("Render(kit) error = %v", err)
	}
	if want := "/v#{version}/kit_#{version}_darwin_arm64.tar.gz"; !strings.Contains(got, want) {
		t.Errorf("Render(kit) =\n%s\nwant it to hold %s untouched", got, want)
	}
}

func TestRender_ALinuxSumNeedFillNothing(t *testing.T) {
	t.Parallel()
	values := formulaValues()
	values.Sums["sha256_linux_amd64"] = linuxSum

	if _, err := tap.Render(kitFormula, kitTemplate, values); err != nil {
		t.Errorf("Render(kit) error = %v, want none: a formula needn't install the linux archive", err)
	}
}

func TestSumName_IsThePlaceholderAnArchivesSumFills(t *testing.T) {
	t.Parallel()
	arm := config.Target{OS: "darwin", Arch: "arm64"}
	tests := []struct {
		name    string
		archive config.Archive
		want    string
	}{
		{name: "a release's one archive", archive: config.Archive{Name: "SitRep-1.2.3.zip"}, want: "sha256"},
		{name: "a target's archive", archive: config.Archive{Name: "kit_1.2.3_darwin_arm64.tar.gz", Target: &arm, Binary: &arm}, want: "sha256_darwin_arm64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tap.SumName(tt.archive); got != tt.want {
				t.Errorf("SumName(%s) = %q, want %q", tt.archive.Name, got, tt.want)
			}
		})
	}
}

func TestRender_RefusesAnUnknownPlaceholder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		template string
		wantWhat string
	}{
		{
			name:     "a name press never fills",
			template: strings.Replace(kitTemplate, `license "MIT"`, `license "{{licence}}"`, 1),
			wantWhat: "it holds {{licence}}, which isn't a placeholder press fills for this release",
		},
		{
			name:     "a sum the package has no archive for",
			template: strings.Replace(kitTemplate, `license "MIT"`, `license "{{sha256}}"`, 1),
			wantWhat: "it holds {{sha256}}, which isn't a placeholder press fills for this release",
		},
		{
			name:     "several, each named once",
			template: strings.ReplaceAll(kitTemplate, `license "MIT"`, `license "{{sha256_linux_arm64}} {{licence}} {{sha256_linux_arm64}}"`),
			wantWhat: "it holds {{sha256_linux_arm64}}, {{licence}}, which aren't placeholders press fills for this release",
		},
		{
			name:     "spaces inside the braces",
			template: strings.Replace(kitTemplate, `license "MIT"`, `license "{{ version }}"`, 1),
			wantWhat: "it holds {{ version }}, which isn't a placeholder press fills for this release",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tap.Render(kitFormula, tt.template, formulaValues())

			checkFailure(t, "Render", err, tt.wantWhat, placeholders)
		})
	}
}

func TestRender_RefusesASumItLeavesUnused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		template string
		wantWhat string
		wantFix  string
	}{
		{
			name:     "the arm64 sum in the intel block",
			template: strings.Replace(kitTemplate, "{{sha256_darwin_amd64}}", "{{sha256_darwin_arm64}}", 1),
			wantWhat: "it leaves {{sha256_darwin_amd64}} unused, so the formula would hold no sum for its archive",
			wantFix:  "put it where that archive's sha256 goes",
		},
		{
			name:     "both sums written in",
			template: strings.NewReplacer("{{sha256_darwin_arm64}}", arm64Sum, "{{sha256_darwin_amd64}}", amd64Sum).Replace(kitTemplate),
			wantWhat: "it leaves {{sha256_darwin_amd64}}, {{sha256_darwin_arm64}} unused, so the formula would hold no sum for their archives",
			wantFix:  "put each where its archive's sha256 goes",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tap.Render(kitFormula, tt.template, formulaValues())

			checkFailure(t, "Render", err, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestRender_RefusesATemplateWithoutTheVersionLine(t *testing.T) {
	t.Parallel()
	const lineFix = `give it the line '  version "{{version}}"', two spaces in, as the tap's workflow reads it`
	tests := []struct {
		name     string
		template string
		wantWhat string
		wantFix  string
	}{
		{
			name:     "no {{version}} at all",
			template: strings.Replace(kitTemplate, `version "{{version}}"`, `version "1.2.3"`, 1),
			wantWhat: "it has no {{version}}",
			wantFix:  `give it the line '  version "{{version}}"'`,
		},
		{
			name:     "the version line indented otherwise",
			template: strings.Replace(kitTemplate, `  version "{{version}}"`, `    version "{{version}}"`, 1),
			wantWhat: `it has no line '  version "1.2.3"'`,
			wantFix:  lineFix,
		},
		{
			name:     "the version only in a comment",
			template: strings.Replace(kitTemplate, `  version "{{version}}"`, `  # version "{{version}}"`, 1),
			wantWhat: `it has no line '  version "1.2.3"'`,
			wantFix:  lineFix,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tap.Render(kitFormula, tt.template, formulaValues())

			checkFailure(t, "Render", err, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestRender_RefusesWhatTheTapsWorkflowRefuses(t *testing.T) {
	t.Parallel()
	const caskTemplate = "cask \"sitrep\" do\n  version \"{{version}}\"\n  sha256 \"{{sha256}}\"\nend\n"
	caskValues := tap.Values{Version: "1.2.3", Sums: map[string]string{"sha256": zipSum}}
	tests := []struct {
		name     string
		output   config.TapOutput
		template string
		values   tap.Values
		wantWhat string
		wantFix  string
	}{
		{
			name:     "a formula declaring another class",
			output:   kitFormula,
			template: strings.Replace(kitTemplate, "class Kit <", "class Kits <", 1),
			values:   formulaValues(),
			wantWhat: "it has no line 'class Kit < Formula', as the tap's workflow needs of the formula kit",
			wantFix:  "give it the line 'class Kit < Formula'",
		},
		{
			name:     "a formula whose token's class Homebrew derives with a dash",
			output:   config.TapOutput{Kind: config.TapKindFormula, Token: "kit--cli"},
			template: kitTemplate,
			values:   formulaValues(),
			wantWhat: "it can't declare the formula kit--cli: Homebrew's class for it, Kit-Cli, keeps a dash",
			wantFix:  "name the formula with no dash last and no two together",
		},
		{
			name:     "a formula whose token's class Homebrew derives starting with a digit",
			output:   config.TapOutput{Kind: config.TapKindFormula, Token: "1kit"},
			template: strings.Replace(kitTemplate, "class Kit <", "class 1kit <", 1),
			values:   formulaValues(),
			wantWhat: "it can't declare the formula 1kit: Homebrew's class for it, 1kit, starts with a digit",
			wantFix:  "name the formula starting with a letter",
		},
		{
			name:     "a cask of another token",
			output:   sitrepCask,
			template: strings.Replace(caskTemplate, `cask "sitrep"`, `cask "sit-rep"`, 1),
			values:   caskValues,
			wantWhat: `it has no line 'cask "sitrep" do', as the tap's workflow needs of the cask sitrep`,
			wantFix:  `give it the line 'cask "sitrep" do'`,
		},
		{
			name:     "a token the workflow takes no file for",
			output:   config.TapOutput{Kind: config.TapKindCask, Token: "SitRep"},
			template: caskTemplate,
			values:   caskValues,
			wantWhat: "the tap's workflow takes no cask named SitRep: a tap's names are lower-case letters, digits and dashes, starting with a letter or digit",
			wantFix:  "move the project to schema 2, naming its cask with output.cask.token (docs/phase-2-plan.md §2.4)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tap.Render(tt.output, tt.template, tt.values)

			checkFailure(t, "Render", err, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestRender_RefusesOverTheSizeLimit(t *testing.T) {
	t.Parallel()
	rendered, err := tap.Render(kitFormula, kitTemplate, formulaValues())
	if err != nil {
		t.Fatalf("Render(kit) error = %v", err)
	}
	padding := tap.MaxRendered - len(rendered)
	atTheLimit := kitTemplate + strings.Repeat("#", padding-1) + "\n"

	if _, err := tap.Render(kitFormula, atTheLimit, formulaValues()); err != nil {
		t.Errorf("Render of %d bytes error = %v, want none at the limit", tap.MaxRendered, err)
	}
	_, err = tap.Render(kitFormula, atTheLimit+"#", formulaValues())
	checkFailure(t, "Render", err, "it comes to 48001 bytes, over the 48000 a dispatch to the tap carries", "make it smaller")
}

// checkFailure checks err is a failure of what and fix, from call.
func checkFailure(t *testing.T, call string, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("%s error = %v, want a failure: %s", call, err, what)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("%s error = %q, fix %q; want %q, fix %q", call, e.What, e.Fix, what, fix)
	}
}
