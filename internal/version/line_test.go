package version_test

import (
	"testing"

	"github.com/leeovery/press/internal/version"
)

func TestLine_WithVersionSetsEachMatchingLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		line version.Line
		text string
		want string
	}{
		{name: "nothing after the version", line: "VERSION = {version}", text: "x\nVERSION = 1.2.2\ny\n", want: "x\nVERSION = 1.2.3\ny\n"},
		{name: "text after the version", line: `"version": "{version}"`, text: `{"version": "1.2.2",}`, want: `{"version": "1.2.3",}`},
		{name: "each line it matches", line: "MARKETING_VERSION = {version};", text: "MARKETING_VERSION = 1.0;\nx\nMARKETING_VERSION = 1.2.2;\n", want: "MARKETING_VERSION = 1.2.3;\nx\nMARKETING_VERSION = 1.2.3;\n"},
		{name: "partway along a line", line: `const Version = "{version}"`, text: "\tconst Version = \"1.2.2\" // set by the release\n", want: "\tconst Version = \"1.2.3\" // set by the release\n"},
		{name: "a backslash in the line", line: "v={version}", text: "v=1\\2\n", want: "v=1.2.3\n"},
		{name: "a pattern's special characters", line: "(v) = [{version}]", text: "(v) = [1.2.2]\n", want: "(v) = [1.2.3]\n"},
		{name: "a version the release's is the start of", line: `"version": "{version}"`, text: "\"version\": \"1.2.30\"\n", want: "\"version\": \"1.2.3\"\n"},
		{name: "no line it matches", line: "VERSION = {version}", text: "x\n", want: "x\n"},
		{name: "a version line emptied, left as it is", line: "VERSION = {version}", text: "VERSION = \n", want: "VERSION = \n"},
		{name: "the version alone, each line it is", line: "{version}", text: "1.2.2\n", want: "1.2.3\n"},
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

func TestLine_MatchingNoLine(t *testing.T) {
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
		{name: "the version alone, in a file of an empty line", line: "{version}", text: "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.line.Matches(tt.text) {
				t.Errorf("Line(%q).Matches(%q) = true, want false", tt.line, tt.text)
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
		{name: "a line ending in \\r\\n", line: "VERSION = {version}", text: "VERSION = 1.2.3\r\n"},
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
