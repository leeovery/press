package shell_test

import (
	"slices"
	"testing"

	"github.com/leeovery/press/internal/shell"
)

func TestQuote_LeavesABareWordAndQuotesTheRest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "a bare word", in: "./cmd/kit", want: "./cmd/kit"},
		{name: "a flag with a value", in: "--timestamp=none", want: "--timestamp=none"},
		{name: "an empty word", in: "", want: "''"},
		{name: "a space", in: "/Users/someone/a folder", want: "'/Users/someone/a folder'"},
		{name: "a single quote", in: "it's", want: `'it'"'"'s'`},
		{name: "a variable", in: "$HOME", want: "'$HOME'"},
		{name: "a glob", in: "*.app", want: "'*.app'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := shell.Quote(tt.in); got != tt.want {
				t.Errorf("Quote(%q) = %s, want %s", tt.in, got, tt.want)
			}
		})
	}
}

func TestSplit_ReadsWordsAsAShellDoes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{name: "words", in: "--version --plain", want: []string{"--version", "--plain"}},
		{name: "one word", in: "version", want: []string{"version"}},
		{name: "runs of space", in: "  a \t b\r\nc\n", want: []string{"a", "b", "c"}},
		{name: "nothing", in: "", want: nil},
		{name: "single quotes", in: `'a b' c`, want: []string{"a b", "c"}},
		{name: "double quotes", in: `"a \"b\" \\c"`, want: []string{`a "b" \c`}},
		{name: "in double quotes, a backslash escapes only a quote or a backslash", in: "\"\\$c \\` \\d\"", want: []string{"\\$c \\` \\d"}},
		{name: "a backslash outside quotes", in: `a\ b c`, want: []string{"a b", "c"}},
		{name: "an empty word", in: `'' x`, want: []string{"", "x"}},
		{name: "quotes inside a word", in: `--x='1 2'3`, want: []string{"--x=1 23"}},
		{name: "a backslash before a newline keeps it", in: "a\\\nb", want: []string{"a\nb"}},
		{name: "in double quotes, a backslash before a newline stays", in: "\"a\\\nb\"", want: []string{"a\\\nb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := shell.Split(tt.in)
			if err != nil {
				t.Fatalf("Split(%q) error = %v", tt.in, err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Split(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestSplit_ReadsBackWhatJoinWrites(t *testing.T) {
	t.Parallel()
	words := []string{"go", "-ldflags", "-s -w", "it's", "", "$HOME", "*.app"}

	got, err := shell.Split(shell.Join(words))

	if err != nil || !slices.Equal(got, words) {
		t.Errorf("Split(Join(%q)) = %q, %v, want the words back", words, got, err)
	}
}

func TestSplit_RefusesAQuoteLeftOpen(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`'a`, `"a`, `a\`} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			if got, err := shell.Split(in); err == nil {
				t.Errorf("Split(%q) = %q, want an error", in, got)
			}
		})
	}
}

func TestJoin_IsACommandLineAShellReadsBackWordForWord(t *testing.T) {
	t.Parallel()
	words := []string{"go", "build", "-ldflags", "-s -w -X main.version=1.2.3", "-o", "/Users/someone/it's/kit"}

	got := shell.Join(words)

	want := `go build -ldflags '-s -w -X main.version=1.2.3' -o '/Users/someone/it'"'"'s/kit'`
	if got != want {
		t.Errorf("Join(%q) = %s, want %s", words, got, want)
	}
}
