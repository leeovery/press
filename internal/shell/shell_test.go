package shell_test

import (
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

func TestJoin_IsACommandLineAShellReadsBackWordForWord(t *testing.T) {
	t.Parallel()
	words := []string{"go", "build", "-ldflags", "-s -w -X main.version=1.2.3", "-o", "/Users/someone/it's/kit"}

	got := shell.Join(words)

	want := `go build -ldflags '-s -w -X main.version=1.2.3' -o '/Users/someone/it'"'"'s/kit'`
	if got != want {
		t.Errorf("Join(%q) = %s, want %s", words, got, want)
	}
}
