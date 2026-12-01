package tap_test

import (
	"testing"

	"github.com/leeovery/press/internal/tap"
)

func TestVersionOf_IsTheVersionLinesVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, text string
		want       string
		wantFound  bool
	}{
		{name: "a formula", text: "class Kit < Formula\n  desc \"A tool\"\n  version \"0.5.5\"\n  license \"MIT\"\nend\n", want: "0.5.5", wantFound: true},
		{name: "a cask", text: "cask \"sitrep\" do\n  version \"0.11.0\"\n  sha256 \"" + zipSum + "\"\nend\n", want: "0.11.0", wantFound: true},
		{name: "the first of two", text: "class Kit < Formula\n  version \"1.2.3\"\n  version \"1.2.4\"\nend\n", want: "1.2.3", wantFound: true},
		{name: "a version deeper in", text: "class Kit < Formula\n    version \"1.2.3\"\nend\n"},
		{name: "none", text: "class Kit < Formula\nend\n"},
		{name: "no file", text: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got, found := tap.VersionOf(tt.text); got != tt.want || found != tt.wantFound {
				t.Errorf("VersionOf(%q) = %q, %v, want %q, %v", tt.text, got, found, tt.want, tt.wantFound)
			}
		})
	}
}
