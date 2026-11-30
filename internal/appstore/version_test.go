package appstore_test

import (
	"strings"
	"testing"

	"github.com/leeovery/press/internal/appstore"
)

func TestReleaseVersion_GivenElseTheProjectsOwnWithNoTag(t *testing.T) {
	t.Parallel()
	mints := map[string]string{"MINT_NEW_VERSION": "9.9.9", "MINT_VERSION_TAG": "release-9.9.9"}
	tagged := strings.Replace(ferry, `name = "Ferry"`, `name = "Ferry"`+"\ntag = \"ferry-{version}\"", 1)
	tests := []struct {
		name             string
		project          string
		given            string
		env              map[string]string
		wantVersion, tag string
	}{
		{name: "given", project: ferry, given: "1.2.3", env: mints, wantVersion: "1.2.3", tag: "v1.2.3"},
		{name: "given, by the project's tag pattern", project: tagged, given: "1.2.3", wantVersion: "1.2.3", tag: "ferry-1.2.3"},
		{name: "a pre-release", project: ferry, given: "1.3.0-rc.1", wantVersion: "1.3.0-rc.1", tag: "v1.3.0-rc.1"},
		{name: "the project's own", project: ferry, wantVersion: "1.2"},
		{name: "the project's own, mint's ignored", project: ferry, env: mints, wantVersion: "1.2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferry)
			j, _ := newJob(t, m, s, tt.env)
			use(t, j, tt.project)

			v, tag, err := appstore.ReleaseVersion(t.Context(), j, "archive", tt.given)

			if err != nil || v != tt.wantVersion || tag != tt.tag {
				t.Errorf("ReleaseVersion(%q) = %q, %q, %v, want %q, %q", tt.given, v, tag, err, tt.wantVersion, tt.tag)
			}
		})
	}
}

func TestReleaseVersion_TheProjectsOwnIsReadInTheCheckout(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	if _, _, err := appstore.ReleaseVersion(t.Context(), j, "archive", ""); err != nil {
		t.Fatalf("ReleaseVersion() error = %v", err)
	}

	if ran := commandsOf(m, "xcodebuild", "-showBuildSettings"); len(ran) != 1 || ran[0].Dir != m.Repo.Root {
		t.Errorf("ReleaseVersion() read the settings %v, want them read once, in the checkout %s", ran, m.Repo.Root)
	}
}

func TestReleaseVersion_Refusals(t *testing.T) {
	t.Parallel()
	const fix = "give it, as press archive 1.2.3"
	tests := []struct {
		name      string
		given     string
		marketing string
		wantWhat  string
		wantFix   string
	}{
		{name: "a given version not of a release's shape", given: "1.2", marketing: "1.2", wantWhat: "1.2 isn't a version, as 1.2.3 or 1.2.3-check"},
		{name: "no MARKETING_VERSION", wantWhat: "no version: Ferry.xcodeproj's MARKETING_VERSION is unset, not a version Apple reads, as 1.2 or 1.2.3", wantFix: fix},
		{name: "four numbers", marketing: "1.2.3.4", wantWhat: "no version: Ferry.xcodeproj's MARKETING_VERSION is 1.2.3.4, not a version Apple reads, as 1.2 or 1.2.3", wantFix: fix},
		{name: "a setting unresolved", marketing: "$(VERSION)", wantWhat: "no version: Ferry.xcodeproj's MARKETING_VERSION is $(VERSION), not a version Apple reads, as 1.2 or 1.2.3", wantFix: fix},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferry)
			m.Xcode.Projects["Ferry.xcodeproj"].Targets[0].Version = tt.marketing
			j, _ := newJob(t, m, s, nil)
			use(t, j, ferry)

			_, _, err := appstore.ReleaseVersion(t.Context(), j, "archive", tt.given)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestReleaseVersion_SettingsXcodebuildCantReadFail(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.Xcode.Projects["Ferry.xcodeproj"].Schemes = []string{"FerryDev"}
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	_, _, err := appstore.ReleaseVersion(t.Context(), j, "archive", "")

	refusedWith(t, err, `xcodebuild can't read the build settings of Ferry.xcodeproj's scheme Ferry: xcodebuild: error: The project named "Ferry" does not contain a scheme named "Ferry". The "-list" option can be used to find the names of the schemes in the project.`, "")
}
