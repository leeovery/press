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
	tests := []struct{ name, text string }{
		{name: "an empty file", text: ""},
		{name: "other lines", text: "x\n"},
		{name: "the version on a line of other text", text: "version = 1.2.3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if version.Line("VERSION = {version}").Holds(tt.text, "1.2.3") {
				t.Errorf("Line(VERSION = {version}).Holds(%q, 1.2.3) = true, want false: no line matches", tt.text)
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
