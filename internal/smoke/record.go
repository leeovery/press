package smoke

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Record adds to the record at path the repository repo beside the smoke
// folder folder, a line "<repo>\t<folder>", before the smoke test runs press
// there: scripts/smoke clears each recorded repository's worktrees in its
// folder, however the run ends, or at the next run's start.
func Record(path, repo, folder string) error {
	if strings.ContainsAny(repo+folder, "\t\n") {
		return fmt.Errorf("record %s beside %s: a tab or a line break would split its line", repo, folder)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("record %s beside %s: %w", repo, folder, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("record %s beside %s: %w", repo, folder, err)
	}
	_, err = fmt.Fprintf(f, "%s\t%s\n", repo, folder)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("record %s beside %s: %w", repo, folder, err)
	}
	return nil
}
