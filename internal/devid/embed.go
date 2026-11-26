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
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/runner"
)

// Embed signs the embedded app built at built inside out, with a secure
// timestamp, and zips it into the tree at its embed path, for the binaries
// built after it to hold. The build says it did. An embed path out of the
// tree, which schema 1 reads as it's given, is refused before anything is
// signed.
func Embed(ctx context.Context, j *job.Job, app config.App, built string) error {
	if !filepath.IsLocal(app.Embed) {
		return failure.Fail(
			fmt.Sprintf(".press.toml embeds %s at %s, which isn't a path in the repository", app.Path, app.Embed),
			"embed it at a path in the repository, with no .. in it",
		)
	}
	s, err := signer(ctx, j)
	if err != nil {
		return err
	}
	if _, err := signApp(ctx, s, locatedApp{at: built, app: app}, j.Work.Tree, codesign.TimestampSecure); err != nil {
		return err
	}
	into, err := readyFor(j.Work.Tree, app.Embed)
	if err != nil {
		return err
	}
	return zipWithParent(ctx, j, built, into, fmt.Sprintf("ditto couldn't zip %s into %s", app.Path, app.Embed))
}

// readyFor readies the tree for a file at path, relative to it, and gives
// the file's path: its folders made, none of them a link the write would go
// through, and nothing at path, all through the tree's os.Root, so nothing
// outside the tree is touched.
func readyFor(tree, path string) (string, error) {
	why := "zip into the worktree's " + path
	root, err := os.OpenRoot(tree)
	if err != nil {
		return "", fmt.Errorf("%s: %w", why, err)
	}
	defer func() { _ = root.Close() }()
	dir, err := files.LinkedParent(root, path)
	switch {
	case err != nil:
		return "", fmt.Errorf("%s: %w", why, err)
	case dir != "":
		return "", failure.Fail(
			fmt.Sprintf("the worktree holds %s as a link, which zipping into %s would write through", filepath.ToSlash(dir), path),
			"make "+filepath.ToSlash(dir)+" a folder in the repository, not a link",
		)
	}
	if err := root.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("%s: %w", why, err)
	}
	if err := root.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s: %w", why, err)
	}
	return filepath.Join(tree, path), nil
}

// zipWithParent zips what's at path, itself and all it holds, into the zip
// at into, as Apple takes it: without resource forks, extended attributes,
// quarantine or access lists. why is press's words for a failure.
func zipWithParent(ctx context.Context, j *job.Job, path, into, why string) error {
	c := runner.Command{Name: "ditto", Args: []string{"-c", "-k", "--norsrc", "--noextattr", "--noqtn", "--noacl", "--keepParent", path, into}}
	_, err := runner.Must(ctx, j.Runner, c, why)
	return err
}
