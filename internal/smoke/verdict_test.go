//go:build !smoke

package smoke_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/smoke"
)

func TestAccepted_TakesAnAppGatekeeperAcceptsAsNotarised(t *testing.T) {
	t.Parallel()
	spctl := "/tmp/judge/Smoke.app: accepted\nsource=Notarized Developer ID\norigin=Developer ID Application: Example Ltd (ABCDE12345)\n"

	if err := smoke.Accepted(spctl); err != nil {
		t.Errorf("Accepted(%q) = %v, want nil", spctl, err)
	}
}

func TestAccepted_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		spctl string
		want  string
	}{
		{
			name:  "an app Gatekeeper rejected",
			spctl: "/tmp/judge/Smoke.app: rejected\nsource=Unnotarized Developer ID\n",
			want:  "gatekeeper didn't accept it: /tmp/judge/Smoke.app: rejected\nsource=Unnotarized Developer ID",
		},
		{
			name:  "an app accepted, but not as notarised",
			spctl: "/tmp/judge/Smoke.app: accepted\nsource=Developer ID\n",
			want:  "gatekeeper accepted it, but not as notarised (source=Notarized Developer ID): /tmp/judge/Smoke.app: accepted\nsource=Developer ID",
		},
		{
			name:  "a source naming Apple's notarising only in passing",
			spctl: "/tmp/judge/Smoke.app: accepted\nsource=Notarized Developer ID, revoked\n",
			want:  "gatekeeper accepted it, but not as notarised (source=Notarized Developer ID): /tmp/judge/Smoke.app: accepted\nsource=Notarized Developer ID, revoked",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := smoke.Accepted(tt.spctl)
			if err == nil || err.Error() != tt.want {
				t.Errorf("Accepted(%q) = %v, want %q", tt.spctl, err, tt.want)
			}
		})
	}
}

func TestSums_ReadsEachArchivesSum(t *testing.T) {
	t.Parallel()
	arm, intel := strings.Repeat("a", 64), strings.Repeat("b", 64)
	text := arm + "  smoke_0.0.1_darwin_arm64.tar.gz\n" + intel + "  smoke_0.0.1_darwin_amd64.tar.gz\n"

	got, err := smoke.Sums(text)

	if err != nil {
		t.Fatalf("Sums(%q) error = %v", text, err)
	}
	want := map[string]string{"smoke_0.0.1_darwin_arm64.tar.gz": arm, "smoke_0.0.1_darwin_amd64.tar.gz": intel}
	if !maps.Equal(got, want) {
		t.Errorf("Sums(%q) = %v, want %v", text, got, want)
	}
}

func TestSums_Refusals(t *testing.T) {
	t.Parallel()
	sum := strings.Repeat("a", 64)
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "an empty file", text: "", want: "the sums file is empty"},
		{name: "one space between", text: sum + " smoke.tar.gz\n", want: `a sums line isn't as shasum -a 256 writes it: "` + sum + ` smoke.tar.gz"`},
		{name: "a short sum", text: "abc  smoke.tar.gz\n", want: `a sums line isn't as shasum -a 256 writes it: "abc  smoke.tar.gz"`},
		{name: "a name twice", text: sum + "  smoke.tar.gz\n" + sum + "  smoke.tar.gz\n", want: "the sums name smoke.tar.gz twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := smoke.Sums(tt.text)
			if err == nil || err.Error() != tt.want {
				t.Errorf("Sums(%q) error = %v, want %q", tt.text, err, tt.want)
			}
		})
	}
}
