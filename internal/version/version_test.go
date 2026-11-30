package version_test

import (
	"errors"
	"testing"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/version"
)

func TestCheck_Versions(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"1.2.3", "0.0.0-check", "1.2.3-rc.1", "10.20.30-beta-2"} {
		t.Run(v, func(t *testing.T) {
			t.Parallel()
			if err := version.Check(v); err != nil {
				t.Errorf("Check(%q) = %v, want nil", v, err)
			}
			if err := version.Required("run prepare", v); err != nil {
				t.Errorf("Required(prepare, %q) = %v, want nil", v, err)
			}
		})
	}
}

func TestRequired_RefusesNoneOrWhatIsntAVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		verb     string
		in       string
		wantWhat string
		wantFix  string
	}{
		{name: "none, to a workflow", verb: "run prepare", in: "", wantWhat: "no version", wantFix: "give it, as press run prepare 1.2.3"},
		{name: "none, to a block", verb: "tap", in: "", wantWhat: "no version", wantFix: "give it, as press tap 1.2.3"},
		{name: "two numbers", verb: "build", in: "1.2", wantWhat: "1.2 isn't a version, as 1.2.3 or 1.2.3-check"},
		{name: "a tag", verb: "build", in: "v1.2.3", wantWhat: "v1.2.3 isn't a version, as 1.2.3 or 1.2.3-check"},
		{name: "an empty suffix", verb: "build", in: "1.2.3-", wantWhat: "1.2.3- isn't a version, as 1.2.3 or 1.2.3-check"},
		{name: "a trailing space", verb: "build", in: "1.2.3 ", wantWhat: "1.2.3  isn't a version, as 1.2.3 or 1.2.3-check"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := version.Required(tt.verb, tt.in)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.Kind != failure.KindUsage {
				t.Fatalf("Required(%q, %q) = %v, want a usage failure: the version is given on the command line", tt.verb, tt.in, err)
			}
			if e.What != tt.wantWhat || e.Fix != tt.wantFix {
				t.Errorf("Required(%q, %q) = %q, fix %q, want %q, fix %q", tt.verb, tt.in, e.What, e.Fix, tt.wantWhat, tt.wantFix)
			}
		})
	}
}

func TestTag_IsTheProjectsPatternFilled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		pattern string
		version string
		want    string
	}{
		{name: "the default", pattern: version.DefaultTag, version: "1.2.3", want: "v1.2.3"},
		{name: "a pattern of the project's", pattern: "release/{version}-final", version: "1.2.3-rc.1", want: "release/1.2.3-rc.1-final"},
		{name: "the version alone", pattern: "{version}", version: "0.1.0", want: "0.1.0"},
		{name: "schema 1's, which gives none", pattern: "", version: "1.2.3", want: "v1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := version.Tag(tt.pattern, tt.version)

			if got != tt.want {
				t.Errorf("Tag(%q, %q) = %q, want %q", tt.pattern, tt.version, got, tt.want)
			}
		})
	}
}

func TestBuildNumber_IsUTCToTheMinute(t *testing.T) {
	t.Parallel()
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{name: "UTC", at: time.Date(2026, 11, 25, 21, 33, 59, 0, time.UTC), want: "2611252133"},
		{name: "London in summer, an hour ahead", at: time.Date(2026, 7, 2, 0, 30, 0, 0, london), want: "2607012330"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := version.BuildNumber(tt.at); got != tt.want {
				t.Errorf("BuildNumber(%v) = %q, want %q", tt.at, got, tt.want)
			}
		})
	}
}

func TestBuildNumber_RisesThroughTheHourTheClocksGoBack(t *testing.T) {
	t.Parallel()
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	// 01:50 BST, then 01:10 GMT twenty minutes later: London's clocks
	// read lower the second time.
	first := time.Date(2026, 10, 25, 0, 50, 0, 0, time.UTC).In(london)
	later := first.Add(20 * time.Minute)

	if a, b := version.BuildNumber(first), version.BuildNumber(later); a >= b {
		t.Errorf("BuildNumber() at %v = %s, then at %v = %s, want the later number higher", first, a, later, b)
	}
}

func TestPlain_DropsThePrereleaseSuffix(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want       string
		wantPrerelease bool
	}{
		{in: "1.2.3", want: "1.2.3"},
		{in: "1.2.3-rc.1", want: "1.2.3", wantPrerelease: true},
		{in: "0.0.0-check-2", want: "0.0.0", wantPrerelease: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if got := version.Plain(tt.in); got != tt.want {
				t.Errorf("Plain(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if got := version.Prerelease(tt.in); got != tt.wantPrerelease {
				t.Errorf("Prerelease(%q) = %v, want %v", tt.in, got, tt.wantPrerelease)
			}
		})
	}
}

func TestIsRelease_AVersionOrAnAppStoreProjectsOwn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in            string
		wantRelease   bool
		wantMarketing bool
	}{
		{in: "1.2.3", wantRelease: true, wantMarketing: true},
		{in: "1.2.3-rc.1", wantRelease: true},
		{in: "0.2", wantRelease: true, wantMarketing: true},
		{in: "2026", wantRelease: true, wantMarketing: true},
		{in: "1.2.3.4"},
		{in: "notes"},
		{in: "v1.2.3"},
		{in: ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			if got := version.IsRelease(tt.in); got != tt.wantRelease {
				t.Errorf("IsRelease(%q) = %v, want %v", tt.in, got, tt.wantRelease)
			}
			if got := version.IsMarketing(tt.in); got != tt.wantMarketing {
				t.Errorf("IsMarketing(%q) = %v, want %v", tt.in, got, tt.wantMarketing)
			}
		})
	}
}

func TestNewer_ComparesByNumbersThenAReleaseOverItsPreRelease(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want bool
	}{
		{a: "1.3.0", b: "1.2.3", want: true},
		{a: "1.10.0", b: "1.9.9", want: true},
		{a: "2.0.0", b: "1.99.99", want: true},
		{a: "1.2.3", b: "1.2.3"},
		{a: "1.2.2", b: "1.2.3"},
		{a: "1.2.3", b: "1.2.3-rc.1", want: true},
		{a: "1.2.3-rc.1", b: "1.2.3"},
		{a: "1.2.3-rc.2", b: "1.2.3-rc.1"},
		{a: "1.3.0-rc.1", b: "1.2.3", want: true},
		{a: "main", b: "1.2.3"},
		{a: "1.3.0", b: "1.2"},
	}
	for _, tt := range tests {
		t.Run(tt.a+" over "+tt.b, func(t *testing.T) {
			t.Parallel()
			if got := version.Newer(tt.a, tt.b); got != tt.want {
				t.Errorf("Newer(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestTagPattern_IsTheProjectsElseTheDefault(t *testing.T) {
	t.Parallel()
	if got := version.TagPattern(""); got != version.DefaultTag {
		t.Errorf("TagPattern(\"\") = %q, want %q", got, version.DefaultTag)
	}
	if got := version.TagPattern("release/v{version}"); got != "release/v{version}" {
		t.Errorf("TagPattern(release/v{version}) = %q, want it as given", got)
	}
}
