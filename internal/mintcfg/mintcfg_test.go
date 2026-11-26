package mintcfg_test

import (
	"testing"

	"github.com/leeovery/press/internal/mintcfg"
)

func TestVersionFile_ReadsTheReleaseKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		text        string
		wantFile    string
		wantPattern string
	}{
		{
			name:        "both",
			text:        "[release]\nversion_file = 'plugin.json'\nversion_pattern = '\"version\": \"{version}\"'\n",
			wantFile:    "plugin.json",
			wantPattern: `"version": "{version}"`,
		},
		{name: "a release with neither", text: "[release]\ndiff_exclude = ['go.sum']\n"},
		{name: "no release", text: "diff_exclude = ['go.sum']\n"},
		{name: "no .mint.toml", text: ""},
		{name: "a version file that isn't a string", text: "[release]\nversion_file = 5\nversion_pattern = '{version}'\n", wantPattern: "{version}"},
		{name: "a pattern that isn't a string", text: "[release]\nversion_file = 'VERSION'\nversion_pattern = ['{version}']\n", wantFile: "VERSION"},
		{name: "a release that isn't a table", text: "release = 'yes'\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			file, pattern, err := mintcfg.VersionFile(tt.text)

			if err != nil {
				t.Fatalf("VersionFile(%q) error = %v", tt.text, err)
			}
			if file != tt.wantFile || pattern != tt.wantPattern {
				t.Errorf("VersionFile(%q) = %q, %q, want %q, %q", tt.text, file, pattern, tt.wantFile, tt.wantPattern)
			}
		})
	}
}

func TestVersionFile_RefusesWhatIsntTOML(t *testing.T) {
	t.Parallel()
	if _, _, err := mintcfg.VersionFile("[release\n"); err == nil {
		t.Error("VersionFile(\"[release\") = nil, want an error")
	}
}

func TestUnversioned_BlanksAVersionEndingItsLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		pattern string
		text    string
		want    string
	}{
		{name: "ends the pattern", pattern: "VERSION = {version}", text: "x\nVERSION = 1.2.3\ny\n", want: "x\nVERSION = \ny\n"},
		{name: "inside it", pattern: `"version": "{version}"`, text: `{"version": "1.2.3",}`, want: `{"version": "",}`},
		{name: "a backslash in the line", pattern: "v={version}", text: "v=1\\2\n", want: "v=\n"},
		{name: "a pattern's special characters", pattern: "(v) = [{version}]", text: "(v) = [1.2.3]\n", want: "(v) = []\n"},
		{name: "no version line", pattern: "VERSION = {version}", text: "x\n", want: "x\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := mintcfg.Unversioned(tt.text, tt.pattern); got != tt.want {
				t.Errorf("Unversioned(%q, %q) = %q, want %q", tt.text, tt.pattern, got, tt.want)
			}
		})
	}
}

func TestUnversioned_TwoVersionsOfAFileReadTheSame(t *testing.T) {
	t.Parallel()
	pattern := `"version": "{version}"`
	before := "{\n  \"name\": \"x\",\n  \"version\": \"1.2.2\"\n}\n"
	after := "{\n  \"name\": \"x\",\n  \"version\": \"1.2.3\"\n}\n"

	if a, b := mintcfg.Unversioned(before, pattern), mintcfg.Unversioned(after, pattern); a != b {
		t.Errorf("Unversioned gives %q and %q, want one text", a, b)
	}
}
