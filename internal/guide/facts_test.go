package guide

import (
	"slices"
	"testing"
)

func TestHeader_LaysTheFactsOutAsPressCheckDoes(t *testing.T) {
	t.Parallel()
	got := Header(
		Section{Heading: "This Mac", Facts: []Fact{
			{Label: "press", Text: "0.2.0"},
			{Label: "account.toml", Text: "schema 2: team A1B2C3D4E5, App Store Connect key ABC123DEFG, tap git@github.com:acme/homebrew-tap.git"},
			{Label: "processes.toml", Text: "schema 2"},
			{Label: "  go-tool"},
			{Label: "    prepare", Text: "build, sign"},
			{Label: "a label over eighteen", Text: "its text"},
			{Text: "fix: under the fact before"},
		}},
		Section{Heading: "This project", Facts: []Fact{{Label: "project", Text: "none: ~/somewhere is in no git checkout"}}},
	)

	want := "press agent: how an agent sets up and changes a release through press\n" +
		"\n" +
		"This Mac\n" +
		"  press             0.2.0\n" +
		"  account.toml      schema 2: team A1B2C3D4E5, App Store Connect key ABC123DEFG,\n" +
		"                    tap git@github.com:acme/homebrew-tap.git\n" +
		"  processes.toml    schema 2\n" +
		"    go-tool\n" +
		"      prepare       build, sign\n" +
		"  a label over eighteen  its text\n" +
		"                    fix: under the fact before\n" +
		"\n" +
		"This project\n" +
		"  project           none: ~/somewhere is in no git checkout\n" +
		"\n"
	if got != want {
		t.Errorf("Header() =\n%s\nwant\n%s", got, want)
	}
}

func TestWrap_NeverCutsAWord(t *testing.T) {
	t.Parallel()
	address := "https://github.com/leeovery/press/blob/main/docs/reference/account-toml.md"

	got := Wrap("write one ("+address+"); PRESS_CONFIG_DIR names another", 30)

	want := []string{"write one", "(" + address + ");", "PRESS_CONFIG_DIR names another"}
	if !slices.Equal(got, want) {
		t.Errorf("Wrap() = %q, want %q", got, want)
	}
}
