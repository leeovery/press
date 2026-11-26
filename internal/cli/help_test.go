package cli_test

import (
	"path/filepath"
	"testing"
)

func TestHelp_PinnedText(t *testing.T) {
	t.Parallel()
	for _, name := range append([]string{"press"}, verbs...) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			args := []string{name, "--help"}
			if name == "press" {
				args = []string{"--help"}
			}

			code, stdout, stderr := run(t.Context(), t, args...)

			if code != 0 || stderr != "" {
				t.Errorf("press %q = %d, saying %q, want 0 and nothing said", args, code, stderr)
			}
			checkGolden(t, filepath.Join("help", name), stdout)
		})
	}
}
