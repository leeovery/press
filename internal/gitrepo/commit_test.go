package gitrepo_test

import (
	"strings"
	"testing"

	"github.com/leeovery/press/internal/gitrepo"
)

func TestIsCommit_IsACommitsNameInFull(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "a SHA-1", in: strings.Repeat("a", 40), want: true},
		{name: "a SHA-256", in: strings.Repeat("0123456789abcdef", 4), want: true},
		{name: "a short name", in: "aaaaaaa"},
		{name: "upper case", in: strings.Repeat("A", 40)},
		{name: "between the two lengths", in: strings.Repeat("a", 50)},
		{name: "with a newline", in: strings.Repeat("a", 40) + "\n"},
		{name: "a tag", in: "v1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := gitrepo.IsCommit(tt.in); got != tt.want {
				t.Errorf("IsCommit(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
