package devid

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/runner"
)

// Embed signs the embedded app built at built inside out, with a secure
// timestamp, and zips it into the tree at its embed path, for the binaries
// built after it to hold. The build says it did.
func Embed(ctx context.Context, j *job.Job, app config.App, built string) error {
	s, err := signer(ctx, j)
	if err != nil {
		return err
	}
	if _, err := signApp(ctx, s, locatedApp{at: built, app: app}, j.Work.Tree, codesign.TimestampSecure); err != nil {
		return err
	}
	into := filepath.Join(j.Work.Tree, app.Embed)
	if err := os.MkdirAll(filepath.Dir(into), 0o755); err != nil {
		return fmt.Errorf("zip %s into %s: %w", app.Path, app.Embed, err)
	}
	if err := os.Remove(into); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("zip %s into %s: %w", app.Path, app.Embed, err)
	}
	return zipWithParent(ctx, j, built, into, fmt.Sprintf("ditto couldn't zip %s into %s", app.Path, app.Embed))
}

// zipWithParent zips what's at path, itself and all it holds, into the zip
// at into, as Apple takes it: without resource forks, extended attributes,
// quarantine or access lists. why is press's words for a failure.
func zipWithParent(ctx context.Context, j *job.Job, path, into, why string) error {
	c := runner.Command{Name: "ditto", Args: []string{"-c", "-k", "--norsrc", "--noextattr", "--noqtn", "--noacl", "--keepParent", path, into}}
	_, err := runner.Must(ctx, j.Runner, c, why)
	return err
}
