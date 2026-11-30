package version_test

import (
	"testing"

	"github.com/leeovery/press/internal/version"
)

func TestLine_BlanksTheVersionOnEachMatchingLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line version.Line
		text string
		want string
	}{
		{name: "nothing after the version", line: "VERSION = {version}", text: "x\nVERSION = 1.2.3\ny\n", want: "x\nVERSION = \ny\n"},
		{name: "text after the version", line: `"version": "{version}"`, text: `{"version": "1.2.3",}`, want: `{"version": "",}`},
		{name: "each line it matches", line: "MARKETING_VERSION = {version};", text: "MARKETING_VERSION = 1.2.3;\nx\nMARKETING_VERSION = 1.2.2;\n", want: "MARKETING_VERSION = ;\nx\nMARKETING_VERSION = ;\n"},
		{name: "partway along a line", line: `const Version = "{version}"`, text: "\tconst Version = \"1.2.3\" // set by the release\n", want: "\tconst Version = \"\" // set by the release\n"},
		{name: "a backslash in the line", line: "v={version}", text: "v=1\\2\n", want: "v=\n"},
		{name: "a pattern's special characters", line: "(v) = [{version}]", text: "(v) = [1.2.3]\n", want: "(v) = []\n"},
		{name: "no line it matches", line: "VERSION = {version}", text: "x\n", want: "x\n"},
		{name: "the version alone, each line it is", line: "{version}", text: "1.2.3\n", want: "\n"},
		{name: "lines ending in \\r\\n", line: "VERSION = {version}", text: "x\r\nVERSION = 1.2.3\r\ny\r\n", want: "x\r\nVERSION = \r\ny\r\n"},
		{name: "lines ending in \\r\\n, text after the version", line: `"version": "{version}"`, text: "{\r\n  \"version\": \"1.2.3\"\r\n}\r\n", want: "{\r\n  \"version\": \"\"\r\n}\r\n"},
		{name: "a version line already blank", line: "VERSION = {version}", text: "VERSION = \n", want: "VERSION = \n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.line.Blank(tt.text); got != tt.want {
				t.Errorf("Line(%q).Blank(%q) = %q, want %q", tt.line, tt.text, got, tt.want)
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

func TestLine_HoldsTheVersionOnEveryMatchingLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line version.Line
		text string
		want bool
	}{
		{name: "one line", line: "VERSION = {version}", text: "x\nVERSION = 1.2.3\n", want: true},
		{name: "text after the version", line: `"version": "{version}"`, text: "{\n  \"version\": \"1.2.3\",\n}\n", want: true},
		{name: "every line it matches", line: "MARKETING_VERSION = {version};", text: "MARKETING_VERSION = 1.2.3;\nx\nMARKETING_VERSION = 1.2.3;\n", want: true},
		{name: "a line of another version", line: "VERSION = {version}", text: "VERSION = 1.2.4\n"},
		{name: "one line of two of another version", line: "MARKETING_VERSION = {version};", text: "MARKETING_VERSION = 1.2.3;\nMARKETING_VERSION = 1.2.2;\n"},
		{name: "more after a version that ends its line", line: "VERSION = {version}", text: "VERSION = 1.2.3 # the release's\n"},
		{name: "a pre-release, of the version's numbers", line: "VERSION = {version}", text: "VERSION = 1.2.3-rc.1\n"},
		{name: "the version alone", line: "{version}", text: "1.2.3\n", want: true},
		{name: "the version alone, with no newline", line: "{version}", text: "1.2.3", want: true},
		{name: "the version alone, beside another line", line: "{version}", text: "1.2.3\nnotes\n"},
		{name: "a line ending in \\r\\n", line: "VERSION = {version}", text: "x\r\nVERSION = 1.2.3\r\n", want: true},
		{name: "a line ending in \\r\\n, text after the version", line: `"version": "{version}"`, text: "{\r\n  \"version\": \"1.2.3\"\r\n}\r\n", want: true},
		{name: "a version the release's is the start of", line: `"version": "{version}"`, text: "{\n  \"version\": \"1.2.30\"\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.line.Holds(tt.text, "1.2.3"); got != tt.want {
				t.Errorf("Line(%q).Holds(%q, 1.2.3) = %v, want %v", tt.line, tt.text, got, tt.want)
			}
		})
	}
}

func TestLine_MatchingNoLineHoldsNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line version.Line
		text string
	}{
		{name: "an empty file", line: "VERSION = {version}", text: ""},
		{name: "other lines", line: "VERSION = {version}", text: "x\n"},
		{name: "the version on a line of other text", line: "VERSION = {version}", text: "version = 1.2.3\n"},
		{name: "an empty version", line: "VERSION = {version}", text: "VERSION = \n"},
		{name: "an empty version, text after it", line: `"version": "{version}"`, text: "\"version\": \"\"\n"},
		{name: "the version alone, in an empty file", line: "{version}", text: "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.line.Matches(tt.text) || tt.line.Holds(tt.text, "1.2.3") {
				t.Errorf("Line(%q) of %q: Matches = %v, Holds(1.2.3) = %v, want neither: no line matches", tt.line, tt.text, tt.line.Matches(tt.text), tt.line.Holds(tt.text, "1.2.3"))
			}
		})
	}
}

func TestLine_MatchesALineHoldingAnyVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line version.Line
		text string
	}{
		{name: "the release's", line: "VERSION = {version}", text: "x\nVERSION = 1.2.3\n"},
		{name: "another", line: "VERSION = {version}", text: "VERSION = 1.2.4\n"},
		{name: "text after the version", line: `"version": "{version}"`, text: "\"version\": \"1.2.30\",\n"},
		{name: "the version alone", line: "{version}", text: "1.2.3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !tt.line.Matches(tt.text) {
				t.Errorf("Line(%q).Matches(%q) = false, want true", tt.line, tt.text)
			}
		})
	}
}

func TestLine_FillIsTheLineReadingTheVersion(t *testing.T) {
	t.Parallel()
	line := version.Line(`const Version = "{version}"`)
	if got, want := line.Fill("1.2.3"), `const Version = "1.2.3"`; got != want {
		t.Errorf("Line(%q).Fill(1.2.3) = %q, want %q", line, got, want)
	}
}
