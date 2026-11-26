package tap_test

import (
	"testing"

	"github.com/leeovery/press/internal/tap"
)

func TestFormulaClass_IsHomebrewsClassForTheToken(t *testing.T) {
	t.Parallel()
	tests := []struct {
		token, want string
		wantOK      bool
	}{
		{token: "kit", want: "Kit", wantOK: true},
		{token: "example-tool", want: "ExampleTool", wantOK: true},
		{token: "stitch-bash", want: "StitchBash", wantOK: true},
		{token: "a1-2b", want: "A12b", wantOK: true},
		{token: "kit--cli", want: "Kit-Cli"},
		{token: "kit-", want: "Kit-"},
		{token: "1kit", want: "1kit"},
		{token: "7-zip", want: "7Zip"},
	}
	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			t.Parallel()
			if got, ok := tap.FormulaClass(tt.token); got != tt.want || ok != tt.wantOK {
				t.Errorf("FormulaClass(%q) = %q, %t; want %q, %t", tt.token, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
