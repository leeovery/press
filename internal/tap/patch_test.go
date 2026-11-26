package tap_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/tap"
)

// fixture is testdata/name: a schema 1 tap file, as the tap holds it today,
// with made-up sums.
func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func caskValues() tap.Values {
	return tap.Values{Version: "1.2.3", Sums: map[string]string{"sha256": zipSum}}
}

func TestPatch_AFormulasVersionAndBothSums(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                       string
		file, token                string
		oldVersion, oldArm, oldAmd string
	}{
		{name: "each url on a line of its own", file: "kit.rb", token: "kit", oldVersion: "0.5.5", oldArm: strings.Repeat("1", 64), oldAmd: strings.Repeat("2", 64)},
		{name: "a download strategy after each url", file: "stitch.rb", token: "stitch", oldVersion: "0.1.2", oldArm: strings.Repeat("3", 64), oldAmd: strings.Repeat("4", 64)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			current := fixture(t, tt.file)
			want := strings.NewReplacer(
				`version "`+tt.oldVersion+`"`, `version "1.2.3"`, tt.oldArm, arm64Sum, tt.oldAmd, amd64Sum,
			).Replace(current)

			got, err := tap.Patch(config.TapOutput{Kind: config.TapKindFormula, Token: tt.token}, current, formulaValues())

			if err != nil {
				t.Fatalf("Patch(%s) error = %v", tt.file, err)
			}
			if got != want {
				t.Errorf("Patch(%s) =\n%s\nwant\n%s", tt.file, got, want)
			}
		})
	}
}

func TestPatch_ACasksVersionAndSum(t *testing.T) {
	t.Parallel()
	current := fixture(t, "sitrep.rb")
	want := strings.NewReplacer(`version "0.11.0"`, `version "1.2.3"`, strings.Repeat("5", 64), zipSum).Replace(current)

	got, err := tap.Patch(sitrepCask, current, caskValues())

	if err != nil {
		t.Fatalf("Patch(sitrep.rb) error = %v", err)
	}
	if got != want {
		t.Errorf("Patch(sitrep.rb) =\n%s\nwant\n%s", got, want)
	}
}

func TestPatch_RefusesAFileOfAnotherShape(t *testing.T) {
	t.Parallel()
	kit := fixture(t, "kit.rb")
	sitrep := fixture(t, "sitrep.rb")
	armURL := "/kit_#{version}_darwin_arm64.tar.gz\"\n"
	amdURL := "    url \"https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_amd64.tar.gz\"\n"
	tests := []struct {
		name    string
		output  config.TapOutput
		current string
		values  tap.Values
		want    string
	}{
		{name: "no version line", output: kitFormula, current: strings.Replace(kit, `  version "0.5.5"`, "", 1), values: formulaValues(), want: `it has 0 lines '  version "…"', not one`},
		{name: "a version line indented otherwise", output: kitFormula, current: strings.Replace(kit, `  version "0.5.5"`, `    version "0.5.5"`, 1), values: formulaValues(), want: `it has 0 lines '  version "…"', not one`},
		{name: "two version lines", output: kitFormula, current: strings.Replace(kit, `  license "MIT"`, `  version "0.5.4"`, 1), values: formulaValues(), want: `it has 2 lines '  version "…"', not one`},
		{name: "no url for a target", output: kitFormula, current: strings.Replace(kit, "_darwin_amd64", "_x86_64", 1), values: formulaValues(), want: "it has 0 url lines naming darwin_amd64, not one"},
		{name: "two urls for a target", output: kitFormula, current: strings.Replace(kit, "_darwin_amd64", "_darwin_arm64", 1), values: formulaValues(), want: "it has 2 url lines naming darwin_arm64, not one"},
		{name: "no sum before its block's end", output: kitFormula, current: strings.Replace(kit, `    sha256 "2222`, `    sha1 "2222`, 1), values: formulaValues(), want: "no sha256 line follows its url naming darwin_amd64 before the next url or the block's end"},
		{
			name: "no sum before the next target's url", output: kitFormula,
			current: strings.Replace(strings.Replace(kit, `    sha256 "1111`, `    sha1 "1111`, 1), "  end\n  on_intel do\n", "", 1),
			values:  formulaValues(), want: "no sha256 line follows its url naming darwin_arm64 before the next url or the block's end",
		},
		{
			name: "a sum past its block's end, before the next url", output: kitFormula,
			current: strings.Replace(strings.Replace(kit, `    sha256 "1111`+strings.Repeat("1", 60)+"\"\n", "", 1),
				amdURL+`    sha256 "`+strings.Repeat("2", 64)+"\"\n", `    sha256 "`+strings.Repeat("2", 64)+"\"\n"+amdURL, 1),
			values: formulaValues(), want: "no sha256 line follows its url naming darwin_arm64 before the next url or the block's end",
		},
		{
			name: "a url for a target the release builds no archive for", output: kitFormula, current: kit,
			values: tap.Values{Version: "1.2.3", Sums: map[string]string{"sha256_darwin_arm64": arm64Sum}},
			want:   "its url naming darwin_amd64 is for an archive this release doesn't build",
		},
		{
			name: "one url naming both targets", output: kitFormula,
			current: strings.Replace(strings.Replace(kit, amdURL, "    # no url\n", 1), "_darwin_arm64.tar.gz", "_darwin_arm64_darwin_amd64.tar.gz", 1),
			values:  formulaValues(), want: "its url lines naming darwin_arm64 and darwin_amd64 share one sha256 line",
		},
		{name: "a formula read as a cask", output: config.TapOutput{Kind: config.TapKindCask, Token: "kit"}, current: kit, values: caskValues(), want: `it has 0 lines '  sha256 "…"', not one`},
		{name: "a cask with two sums", output: sitrepCask, current: strings.Replace(sitrep, `  name "SitRep"`, `  sha256 "`+zipSum+`"`, 1), values: caskValues(), want: `it has 2 lines '  sha256 "…"', not one`},
		{name: "a cask read as a formula", output: config.TapOutput{Kind: config.TapKindFormula, Token: "sitrep"}, current: sitrep, values: formulaValues(), want: "it has 0 url lines naming darwin_arm64, not one"},
		{name: "a url naming the target outside a url line", output: kitFormula, current: strings.Replace(kit, "    url \"https://github.com/example/kit/releases/download/v#{version}"+armURL, "    # https://example.com"+armURL, 1), values: formulaValues(), want: "it has 0 url lines naming darwin_arm64, not one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tap.Patch(tt.output, tt.current, tt.values)

			checkFailure(t, "Patch", err, tt.want, "move "+tt.output.Token+" to schema 2, with the tap's file as its template (docs/phase-2-plan.md §2.4, §2.6)")
		})
	}
}

func TestPatch_RefusesWhatTheTapsWorkflowRefuses(t *testing.T) {
	t.Parallel()
	kit := fixture(t, "kit.rb")
	tests := []struct {
		name     string
		output   config.TapOutput
		current  string
		wantWhat string
		wantFix  string
	}{
		{
			name:     "a class not the token's",
			output:   config.TapOutput{Kind: config.TapKindFormula, Token: "kit-cli"},
			current:  kit,
			wantWhat: "it has no line 'class KitCli < Formula', as the tap's workflow needs of the formula kit-cli",
			wantFix:  "give it the line 'class KitCli < Formula'",
		},
		{
			name:     "a schema 1 name the workflow takes no file for",
			output:   config.TapOutput{Kind: config.TapKindFormula, Token: "Kit"},
			current:  kit,
			wantWhat: "the tap's workflow takes no formula named Kit: a tap's names are lower-case letters, digits and dashes, starting with a letter or digit",
			wantFix:  "move the project to schema 2, naming its formula with output.formula.token (docs/phase-2-plan.md §2.4)",
		},
		{
			name:     "over the size limit",
			output:   kitFormula,
			current:  kit + strings.Repeat("#", tap.MaxRendered),
			wantWhat: "it comes to " + strconv.Itoa(len(kit)+tap.MaxRendered) + " bytes, over the 48000 a dispatch to the tap carries",
			wantFix:  "make it smaller",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tap.Patch(tt.output, tt.current, formulaValues())

			checkFailure(t, "Patch", err, tt.wantWhat, tt.wantFix)
		})
	}
}
