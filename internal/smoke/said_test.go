//go:build !smoke

package smoke_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/smoke"
)

const heading = "Would send example/homebrew-tools Formula/smoke.rb for 0.0.1, if v0.0.1 is the latest release, reading:"

func TestShown_IsTheFileIndentedAfterItsHeading(t *testing.T) {
	t.Parallel()
	said := "Would upload to v0.0.1:\n  smoke_0.0.1_darwin_arm64.tar.gz  10\n" + heading + "\n" +
		"    class Smoke < Formula\n" +
		"    \n" +
		"      version \"0.0.1\"\n" +
		"    end\n" +
		"Done.\n"

	got, err := smoke.Shown(said, heading)

	if err != nil {
		t.Fatalf("Shown() error = %v", err)
	}
	if want := "class Smoke < Formula\n\n  version \"0.0.1\"\nend\n"; got != want {
		t.Errorf("Shown() = %q, want %q", got, want)
	}
}

func TestShown_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		said string
		want string
	}{
		{name: "no heading", said: "    class Smoke < Formula\n", want: `press didn't say "` + heading + `"`},
		{name: "nothing indented after it", said: heading + "\nDone.\n", want: `press showed no file after "` + heading + `"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := smoke.Shown(tt.said, heading)
			if err == nil || err.Error() != tt.want {
				t.Errorf("Shown(%q) error = %v, want %q", tt.said, err, tt.want)
			}
		})
	}
}

func TestSaid_IsPresssOwnLinesWithTheFolderNamed(t *testing.T) {
	t.Parallel()
	dir := "/tmp/TestAuthorityAndTeam123/release"
	said := "$ codesign -dvv " + dir + "/smoke\nAuthority=nothing here\n" +
		"press: " + dir + "/smoke isn't signed as .press.toml says: not of team ABCDE12345\n" +
		"fix: sign it again\n"

	got := smoke.Said(said, dir)

	want := []string{"press: <folder>/smoke isn't signed as .press.toml says: not of team ABCDE12345", "fix: sign it again"}
	if !slices.Equal(got, want) {
		t.Errorf("Said() = %q, want %q", got, want)
	}
}

func TestFill_WritesEachPlaceholder(t *testing.T) {
	t.Parallel()
	template := `version "{{version}}"` + "\n" + `sha256 "{{sha256_darwin_arm64}}"` + "\n" + `#{version} {{other}}`

	got := smoke.Fill(template, map[string]string{"version": "0.0.1", "sha256_darwin_arm64": "abc"})

	if want := `version "0.0.1"` + "\n" + `sha256 "abc"` + "\n" + `#{version} {{other}}`; got != want {
		t.Errorf("Fill(%q) = %q, want %q", template, got, want)
	}
}

func TestLatestRelease_IsTheNewestThatIsntAPrerelease(t *testing.T) {
	t.Parallel()
	tags := "v1.3.0-rc.1\nv1.2.10\nv1.2.9\n"

	got, err := smoke.LatestRelease(tags)

	if err != nil || got != "v1.2.10" {
		t.Errorf("LatestRelease(%q) = %q, %v, want v1.2.10", tags, got, err)
	}
}

func TestLatestRelease_RefusesPrereleasesAlone(t *testing.T) {
	t.Parallel()

	_, err := smoke.LatestRelease("v1.0.0-rc.1\n")

	if want := "no release tag that isn't a pre-release"; err == nil || err.Error() != want {
		t.Errorf("LatestRelease() error = %v, want %q", err, want)
	}
}

func TestIdentities_AreThoseOfTheKindFindIdentityLists(t *testing.T) {
	t.Parallel()
	dev, devID := strings.Repeat("1", 40), strings.Repeat("2", 40)
	listed := "Policy: Code Signing\n  Matching identities\n" +
		"  1) " + dev + " \"Apple Development: Someone (FGHIJ67890)\"\n" +
		"  2) " + devID + " \"Developer ID Application: Example Ltd (ABCDE12345)\"\n" +
		"     2 valid identities found\n"

	got := smoke.Identities(listed, "Apple Development")

	want := []smoke.Identity{{SHA1: dev, Name: "Apple Development: Someone (FGHIJ67890)"}}
	if !slices.Equal(got, want) {
		t.Errorf("Identities(Apple Development) = %+v, want %+v", got, want)
	}
}
