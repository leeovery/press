package testguard

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The variables no test may see: press's own, which name its real config;
// mint's, which name a real release; Apple's, which hold the signing
// keychain's password; GitHub's and Homebrew's, which hold tokens; git's,
// which lead to a real repository; tmux's, which lead to the real tmux
// server; and proxies', as a proxy on loopback would carry a request past the
// dial guard to the network. scripts/test-isolated unsets the same before any
// test binary starts.
var (
	clearedPrefixes = []string{"PRESS_", "MINT_", "APPLE_", "GH_", "GITHUB_", "GIT_", "HOMEBREW_", "TMUX"}
	// clearedSuffix counts in either case, as proxies' lower-case names are
	// honoured too.
	clearedSuffix = "_PROXY"
)

// isolateEnv clears the variables no test may see, points HOME and XDG's base
// folders at home, and PATH at the stubs' folder alone.
func isolateEnv(home, stubs string) error {
	for _, variable := range os.Environ() {
		name, _, _ := strings.Cut(variable, "=")
		if !cleared(name) {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			return fmt.Errorf("clear %s: %w", name, err)
		}
	}
	for name, value := range map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_STATE_HOME":  filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"PATH":            stubs,
	} {
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("set %s: %w", name, err)
		}
	}
	return nil
}

func cleared(name string) bool {
	hasPrefix := func(prefix string) bool { return strings.HasPrefix(name, prefix) }
	return slices.ContainsFunc(clearedPrefixes, hasPrefix) || strings.HasSuffix(strings.ToUpper(name), clearedSuffix)
}
