package release_test

import (
	"os"
	"path/filepath"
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

// checkWritesNothing fails the test where press check made a clone of the
// tap, or left the tap other than it was.
func checkWritesNothing(t *testing.T, r *keptRelease, tip fakemac.TapCommit) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(r.j.Machine.Cache, "taps")); !os.IsNotExist(err) {
		t.Errorf("CheckTap() made %s: %v; want no clone of the tap", filepath.Join(r.j.Machine.Cache, "taps"), err)
	}
	if got := r.m.Tap.Tip(); got.ID != tip.ID {
		t.Errorf("CheckTap() left the tap at %s, want it at %s", got.ID, tip.ID)
	}
}

func TestCheckTap_ReachesTheTapAndFillsTheTemplateWritingNothing(t *testing.T) {
	t.Parallel()
	r := checked(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	tip := r.m.Tap.Tip()

	found, err := release.CheckTap(t.Context(), r.j)

	want := []job.Finding{{Label: "tap", Text: r.m.Tap.URL + ", Formula/kit.rb from packaging/homebrew/kit.rb"}}
	if err != nil || !slices.Equal(found, want) {
		t.Errorf("CheckTap() = %v, %v; want %v", found, err, want)
	}
	reached := []string{"git", "ls-remote", "--symref", r.m.Tap.URL, "HEAD"}
	if got := r.m.Argvs("git"); !slices.EqualFunc(got[len(got)-1:], [][]string{reached}, slices.Equal) || len(r.m.Argvs("gh")) != 0 {
		t.Errorf("CheckTap() ran %q, want the template read and the tap reached, as %q, last", r.m.Argvs(""), reached)
	}
	checkWritesNothing(t, r, tip)
}

func TestCheckTap_SaysASchema1TapsFileIsPatched(t *testing.T) {
	t.Parallel()
	r := checked(t, kit1, nil)
	r.tapHolds("Formula/kit.rb", v1Formula)
	tip := r.m.Tap.Tip()

	found, err := release.CheckTap(t.Context(), r.j)

	want := []job.Finding{{Label: "tap", Text: r.m.Tap.URL + ", patches Formula/kit.rb"}}
	if err != nil || !slices.Equal(found, want) {
		t.Errorf("CheckTap() = %v, %v; want %v", found, err, want)
	}
	checkWritesNothing(t, r, tip)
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
	tests := []struct {
		name     string
		project  string
		files    map[string]string
		lsRemote runner.Result
		wantWhat string
		wantFix  string
	}{
		{
			name:     "no template in the commit",
			project:  kit2,
			wantWhat: "HEAD has no packaging/homebrew/kit.rb, the template of the formula press pushes to the tap",
			wantFix:  "commit the tap's Formula/kit.rb there, with placeholders (https://github.com/leeovery/press/blob/main/docs/homebrew.md)",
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
			wantWhat: "packaging/homebrew/kit.rb doesn't fill: it has no line 'class Kit < Formula', as Homebrew needs of the formula kit",
			wantFix:  "give it the line 'class Kit < Formula'",
		},
		{
			name:     "a schema 1 name the tap takes no file for",
			project:  strings.Replace(kit1, `name = "kit"`, `name = "Kit"`, 1),
			wantWhat: "the tap takes no formula named Kit: a tap's names are lower-case letters, digits and dashes, starting with a letter or digit",
			wantFix:  "move the project to schema 2, naming its formula with output.formula.token (https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md)",
		},
		{
			name:     "a tap git can't reach",
			project:  kit2,
			files:    map[string]string{kitTemplatePath: kitTemplate},
			lsRemote: runner.Result{Code: 128, Stderr: "ssh: Could not resolve hostname github.com: nodename nor servname provided, or not known\nfatal: Could not read from remote repository.\n"},
			wantWhat: "git can't reach the tap, git@github.com:example/homebrew-tap.git: ssh: Could not resolve hostname github.com: nodename nor servname provided, or not known\nfatal: Could not read from remote repository.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := checked(t, tt.project, tt.files)
			if tt.lsRemote.Code != 0 {
				r.m.On(fakemac.Argv("git", "ls-remote"), fakemac.Gives(tt.lsRemote))
			}

			_, err := release.CheckTap(t.Context(), r.j)

			checkFailure(t, err, failure.KindFailed, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestCheckTap_APrereleaseAsksNothingOfTheTap(t *testing.T) {
	t.Parallel()
	r := checked(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.Version, r.j.Account.Tap = "1.2.3-rc.1", nil

	found, err := release.CheckTap(t.Context(), r.j)

	want := []job.Finding{{Label: "tap", Text: "not told of 1.2.3-rc.1, a pre-release"}}
	if err != nil || !slices.Equal(found, want) {
		t.Errorf("CheckTap() of a pre-release, with no [tap] = %v, %v; want %v", found, err, want)
	}
	if got := r.m.Commands(); len(got) != 0 {
		t.Errorf("CheckTap() of a pre-release ran %d commands, want none", len(got))
	}
}

func TestCheckTap_NeedsTheAccountsTap(t *testing.T) {
	t.Parallel()
	r := checked(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.Account.Tap = nil

	_, err := release.CheckTap(t.Context(), r.j)

	checkFailure(t, err, failure.KindConfig,
		"/Users/someone/.config/press/account.toml has no [tap] saying which Homebrew tap to push to, and .press.toml ships a formula",
		`add [tap] to it, with url = "git@github.com:owner/homebrew-tap.git"`)
}
