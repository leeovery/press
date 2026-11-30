package version_test

import (
	"testing"

	"github.com/leeovery/press/internal/version"
)

func TestLine_WithVersionSetsEachVersionWhereItMatches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line version.Line
		text string
		want string
	}{
		{name: "nothing after the version", line: "VERSION = {version}", text: "x\nVERSION = 1.2.2\ny\n", want: "x\nVERSION = 1.2.3\ny\n"},
		{name: "text after the version", line: `"version": "{version}"`, text: `{"version": "1.2.2",}`, want: `{"version": "1.2.3",}`},
		{name: "a plugin's manifest", line: `"version": "{version}",`, text: "{\n  \"name\": \"x\",\n  \"version\": \"0.13.1\",\n}\n", want: "{\n  \"name\": \"x\",\n  \"version\": \"1.2.3\",\n}\n"},
		{name: "an xcconfig's marketing version", line: "MARKETING_VERSION = {version}", text: "MARKETING_VERSION = 0.3.1\nCURRENT_PROJECT_VERSION = 1\n", want: "MARKETING_VERSION = 1.2.3\nCURRENT_PROJECT_VERSION = 1\n"},
		{name: "each of a project's build settings", line: "MARKETING_VERSION = {version};", text: "Debug\n\tMARKETING_VERSION = 1.0;\nRelease\n\tMARKETING_VERSION = 1.0;\n", want: "Debug\n\tMARKETING_VERSION = 1.2.3;\nRelease\n\tMARKETING_VERSION = 1.2.3;\n"},
		{name: "partway along a line", line: `const Version = "{version}"`, text: "\tconst Version = \"1.2.2\" // set by the release\n", want: "\tconst Version = \"1.2.3\" // set by the release\n"},
		{name: "text after a version with nothing after it, left as it is", line: "VERSION = {version}", text: "VERSION = 1.2.2 # set by the release\n", want: "VERSION = 1.2.3 # set by the release\n"},
		{name: "a pre-release", line: "VERSION = {version}", text: "VERSION = 1.2.2-rc.1\n", want: "VERSION = 1.2.3\n"},
		{name: "a build", line: "VERSION = {version}", text: "VERSION = 1.2.2+5\n", want: "VERSION = 1.2.3\n"},
		{name: "text after starting with .", line: "version {version}.", text: "version 1.2.2.\n", want: "version 1.2.3.\n"},
		{name: "text after starting with -", line: "v{version}-x", text: "v1.2.2-x\n", want: "v1.2.3-x\n"},
		{name: "a pattern's special characters", line: "(v) = [{version}]", text: "(v) = [1.2.2]\n", want: "(v) = [1.2.3]\n"},
		{name: "a pattern read literally", line: "V=${PREFIX}{version}", text: "V=${PREFIX}1.2.2\n", want: "V=${PREFIX}1.2.3\n"},
		{name: "a version the release's is the start of", line: `"version": "{version}"`, text: "\"version\": \"1.2.30\"\n", want: "\"version\": \"1.2.3\"\n"},
		{name: "a slot holding other text, left as it is", line: "<string>{version}</string>", text: "<string>1.2.2</string><string>YES</string>\n", want: "<string>1.2.3</string><string>YES</string>\n"},
		{name: "a slot holding a setting, left as it is", line: "MARKETING_VERSION = {version};", text: "MARKETING_VERSION = $(BASE);\n", want: "MARKETING_VERSION = $(BASE);\n"},
		{name: "an empty slot, left as it is", line: "VERSION = {version}", text: "VERSION = \n", want: "VERSION = \n"},
		{name: "no line it matches", line: "VERSION = {version}", text: "x\n", want: "x\n"},
		{name: "the version alone", line: "{version}", text: "1.2.2\n", want: "1.2.3\n"},
		{name: "lines ending in \\r\\n", line: "VERSION = {version}", text: "x\r\nVERSION = 1.2.2\r\ny\r\n", want: "x\r\nVERSION = 1.2.3\r\ny\r\n"},
		{name: "lines ending in \\r\\n, text after the version", line: `"version": "{version}"`, text: "{\r\n  \"version\": \"1.2.2\"\r\n}\r\n", want: "{\r\n  \"version\": \"1.2.3\"\r\n}\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.line.WithVersion(tt.text, "1.2.3"); got != tt.want {
				t.Errorf("Line(%q).WithVersion(%q, 1.2.3) = %q, want %q", tt.line, tt.text, got, tt.want)
			}
		})
	}
}

func TestLine_ASlotHoldsEachReleasesVersion(t *testing.T) {
	t.Parallel()
	line := version.Line(`"version": "{version}"`)
	for _, v := range []string{"1.2.3", "10.20.30", "1.2.3-rc.1", "1.2.3-beta-2.x"} {
		t.Run(v, func(t *testing.T) {
			t.Parallel()
			if err := version.Check(v); err != nil {
				t.Fatalf("Check(%s) = %v, want a release's version", v, err)
			}
			text := "\"version\": \"" + v + "\"\n"
			if got := line.WithVersion(text, "9.9.9"); got != "\"version\": \"9.9.9\"\n" {
				t.Errorf("Line(%q).WithVersion(%q, 9.9.9) = %q, want %s read as a version", line, text, got, v)
			}
		})
	}
}

func TestLine_TwoTextsDifferingOnlyByTheVersionBlankTheSame(t *testing.T) {
	t.Parallel()
	line := version.Line(`"version": "{version}"`)
	before := "{\n  \"name\": \"x\",\n  \"version\": \"1.2.2\"\n}\n"
	after := "{\n  \"name\": \"x\",\n  \"version\": \"1.2.3\"\n}\n"

	if a, b := line.Blank(before), line.Blank(after); a != b {
		t.Errorf("Line(%q).Blank gives %q and %q, want one text", line, a, b)
	}
}

func TestLine_AVersionLineEmptiedDoesntBlankAsAVersion(t *testing.T) {
	t.Parallel()
	line := version.Line("MARKETING_VERSION = {version};")
	before := "Debug\n\tMARKETING_VERSION = 1.0;\nRelease\n\tMARKETING_VERSION = 1.0;\n"
	after := "Debug\n\tMARKETING_VERSION = 1.2.3;\nRelease\n\tMARKETING_VERSION = ;\n"

	if a := line.Blank(before); a == line.Blank(after) {
		t.Errorf("Line(%q).Blank gives %q of both %q and %q, want them apart: a version emptied isn't a version", line, a, before, after)
	}
}

func TestLine_CountsEachVersionWhereItMatches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line version.Line
		text string
		want int
	}{
		{name: "an empty file", line: "VERSION = {version}", text: ""},
		{name: "other lines", line: "VERSION = {version}", text: "x\n"},
		{name: "the version on a line of other text", line: "VERSION = {version}", text: "version = 1.2.3\n"},
		{name: "an empty slot", line: "VERSION = {version}", text: "VERSION = \n"},
		{name: "an empty slot, text after it", line: `"version": "{version}"`, text: "\"version\": \"\"\n"},
		{name: "a slot holding other text", line: "<string>{version}</string>", text: "<string>YES</string>\n"},
		{name: "the version alone, in a file of an empty line", line: "{version}", text: "\n"},
		{name: "one line", line: "VERSION = {version}", text: "x\nVERSION = 1.2.4\n", want: 1},
		{name: "text after the version", line: `"version": "{version}"`, text: "\"version\": \"1.2.30\",\n", want: 1},
		{name: "a line ending in \\r\\n", line: "VERSION = {version}", text: "VERSION = 1.2.3\r\n", want: 1},
		{name: "one of two slots a version", line: "<string>{version}</string>", text: "<string>1.0</string><string>YES</string>\n", want: 1},
		{name: "each of a project's build settings", line: "MARKETING_VERSION = {version};", text: "MARKETING_VERSION = 1.0;\nMARKETING_VERSION = 1.0;\n", want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.line.Count(tt.text); got != tt.want {
				t.Errorf("Line(%q).Count(%q) = %d, want %d", tt.line, tt.text, got, tt.want)
			}
		})
	}
}
