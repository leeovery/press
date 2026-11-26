package release_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/release"
	"github.com/leeovery/press/internal/runner"
)

// checked is a release press check checks, given no version: nothing built
// or kept yet.
func checked(t *testing.T, project string, files map[string]string) *keptRelease {
	t.Helper()
	r := newRelease(t, project, files)
	r.j.Version, r.j.Tag = "", ""
	return r
}

func TestCheckTap_SaysTheTemplateFills(t *testing.T) {
	t.Parallel()
	r := checked(t, kit2, map[string]string{kitTemplatePath: kitTemplate})

	found, err := release.CheckTap(t.Context(), r.j)

	want := []job.Finding{{Label: "tap", Text: "example/homebrew-tools, packaging/homebrew/kit.rb fills"}}
	if err != nil || !slices.Equal(found, want) {
		t.Errorf("CheckTap() = %v, %v; want %v", found, err, want)
	}
	if gh := r.m.Argvs("gh"); len(gh) != 0 {
		t.Errorf("CheckTap() ran %q, want no gh to fill a template", gh)
	}
}

func TestCheckTap_SaysTheTapsFilePatches(t *testing.T) {
	t.Parallel()
	r := checked(t, kit1, nil)
	r.m.Tap.Files["Formula/kit.rb"] = v1Formula

	found, err := release.CheckTap(t.Context(), r.j)

	want := []job.Finding{{Label: "tap", Text: "example/homebrew-tools, patches Formula/kit.rb"}}
	if err != nil || !slices.Equal(found, want) {
		t.Errorf("CheckTap() = %v, %v; want %v", found, err, want)
	}
	if got := r.m.Tap.Files["Formula/kit.rb"]; got != v1Formula {
		t.Errorf("CheckTap() left the tap's Formula/kit.rb as\n%s\nwant it unchanged", got)
	}
}

func TestCheckTap_ReadsTheTemplateFromTheCommitToBuild(t *testing.T) {
	t.Parallel()
	r := checked(t, kit2, map[string]string{kitTemplatePath: strings.Replace(kitTemplate, "{{version}}", "{{release}}", 1)})
	r.j.Commit = r.m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit2, kitTemplatePath: kitTemplate})

	if _, err := release.CheckTap(t.Context(), r.j); err != nil {
		t.Errorf("CheckTap() error = %v, want the commit to build's template, which fills, read", err)
	}
}

func TestCheckTap_Refusals(t *testing.T) {
	t.Parallel()
	const patchFix = "move kit to schema 2, with the tap's file as its template (docs/phase-2-plan.md §2.4, §2.6)"
	tests := []struct {
		name     string
		project  string
		files    map[string]string
		tapFile  string
		wantWhat string
		wantFix  string
	}{
		{
			name:     "no template in the commit",
			project:  kit2,
			wantWhat: "HEAD has no packaging/homebrew/kit.rb, the template of the formula press sends the tap",
			wantFix:  "commit the tap's Formula/kit.rb there, with placeholders (docs/phase-2-plan.md §2.6)",
		},
		{
			name:     "a template that doesn't fill",
			project:  kit2,
			files:    map[string]string{kitTemplatePath: strings.Replace(kitTemplate, "  homepage", "  license \"{{licence}}\"\n  homepage", 1)},
			wantWhat: "packaging/homebrew/kit.rb doesn't fill: it holds {{licence}}, which isn't a placeholder press fills for this release",
			wantFix:  "the placeholders are {{sha256_darwin_amd64}}, {{sha256_darwin_arm64}}, {{version}}",
		},
		{
			name:     "a template that leaves a Mac sum unused",
			project:  kit2,
			files:    map[string]string{kitTemplatePath: strings.Replace(kitTemplate, "{{sha256_darwin_amd64}}", "{{sha256_darwin_arm64}}", 1)},
			wantWhat: "packaging/homebrew/kit.rb doesn't fill: it leaves {{sha256_darwin_amd64}} unused, so the formula would hold no sum for its archive",
			wantFix:  "put it where that archive's sha256 goes",
		},
		{
			name:     "a template declaring another class",
			project:  kit2,
			files:    map[string]string{kitTemplatePath: strings.Replace(kitTemplate, "class Kit <", "class KitTool <", 1)},
			wantWhat: "packaging/homebrew/kit.rb doesn't fill: it has no line 'class Kit < Formula', as the tap's workflow needs of the formula kit",
			wantFix:  "give it the line 'class Kit < Formula'",
		},
		{
			name:     "a schema 1 name the tap's workflow takes no file for",
			project:  strings.Replace(kit1, `name = "kit"`, `name = "Kit"`, 1),
			wantWhat: "the tap's workflow takes no formula named Kit: a tap's names are lower-case letters, digits and dashes, starting with a letter or digit",
			wantFix:  "move the project to schema 2, naming its formula with output.formula.token (docs/phase-2-plan.md §2.4)",
		},
		{
			name:     "a tap without the file schema 1 patches",
			project:  kit1,
			wantWhat: "example/homebrew-tools has no Formula/kit.rb for press to patch",
			wantFix:  patchFix,
		},
		{
			name:     "a tap gh can't read",
			project:  kit1 + "repo = \"example/private-tap\"\n",
			wantWhat: "gh can't read example/private-tap, so press can't patch its Formula/kit.rb: GitHub answers 404, as it does for a repository gh's token can't see",
			wantFix:  "give gh a token that can read example/private-tap: gh auth status says whose it has",
		},
		{
			name:     "a tap file of another shape",
			project:  kit1,
			tapFile:  strings.Replace(v1Formula, "  homepage", "  version \"1.2.1\"\n  homepage", 1),
			wantWhat: `example/homebrew-tools's Formula/kit.rb doesn't patch: it has 2 lines '  version "…"', not one`,
			wantFix:  patchFix,
		},
		{
			name:     "a tap file whose sum lies past its target's block",
			project:  kit1,
			tapFile:  strings.Replace(v1Formula, `    sha256 "2222`, `    sha1 "2222`, 1),
			wantWhat: "example/homebrew-tools's Formula/kit.rb doesn't patch: no sha256 line follows its url naming darwin_amd64 before the next url or the block's end",
			wantFix:  patchFix,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := checked(t, tt.project, tt.files)
			if tt.tapFile != "" {
				r.m.Tap.Files["Formula/kit.rb"] = tt.tapFile
			}

			_, err := release.CheckTap(t.Context(), r.j)

			checkFailure(t, err, failure.KindFailed, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestCheckTap_ATapGhFailsToAskOfSaysWhatGhSaid(t *testing.T) {
	t.Parallel()
	r := checked(t, kit1+"repo = \"example/private-tap\"\n", nil)
	r.m.On(fakemac.Argv("gh", "api", "repos/example/private-tap", "--silent"), fakemac.Gives(runner.Result{Code: 1, Stderr: "gh: Bad Gateway (HTTP 502)\n"}))

	_, err := release.CheckTap(t.Context(), r.j)

	checkFailure(t, err, failure.KindFailed, "gh can't read example/private-tap: gh: Bad Gateway (HTTP 502)", "")
}

func TestCheckTap_NeedsTheAccountsTap(t *testing.T) {
	t.Parallel()
	r := checked(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.Account.Tap = nil

	_, err := release.CheckTap(t.Context(), r.j)

	checkFailure(t, err, failure.KindConfig,
		"/Users/someone/.config/press/account.toml has no [tap] saying how to tell a Homebrew tap, and .press.toml ships a formula",
		`add [tap] to it, with repo = "owner/homebrew-tap"`)
}
