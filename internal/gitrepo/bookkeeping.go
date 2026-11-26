package gitrepo

import (
	"context"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/mintcfg"
)

// BookkeepingOnly says what tag changes since commit beyond the bookkeeping
// mint commits between a build and its tag, CHANGELOG.md, .mint.toml and the
// version file's version line, or "" where it changes nothing more: then
// what was built from commit is tag's release.
func BookkeepingOnly(ctx context.Context, repo *Repo, commit, tag string) (why string, err error) {
	mint, _, err := repo.Show(ctx, tag, ".mint.toml")
	if err != nil {
		return "", err
	}
	file, pattern, err := mintcfg.VersionFile(mint)
	if err != nil {
		return "", failure.Failf("%s's .mint.toml can't be read: %w", tag, err)
	}
	exclude := []string{"CHANGELOG.md", ".mint.toml"}
	if file != "" {
		exclude = append(exclude, file)
	}
	others, err := repo.ChangedBeyond(ctx, commit, tag, exclude)
	if err != nil {
		return "", err
	}
	if len(others) > 0 {
		return "changes more than mint's bookkeeping:\n" + strings.Join(others, "\n"), nil
	}
	if file == "" || pattern == "" {
		return "", nil
	}
	return versionLineOnly(ctx, repo, commit, tag, versionFile{path: file, pattern: pattern})
}

// versionFile is the file mint writes the version into, and the pattern of
// the line it writes.
type versionFile struct{ path, pattern string }

// versionLineOnly says how the version file differs between commit and tag
// beyond its version line, or "" where it doesn't.
func versionLineOnly(ctx context.Context, repo *Repo, commit, tag string, f versionFile) (string, error) {
	before, inCommit, err := repo.Show(ctx, commit, f.path)
	if err != nil {
		return "", err
	}
	after, inTag, err := repo.Show(ctx, tag, f.path)
	if err != nil {
		return "", err
	}
	if inCommit != inTag || mintcfg.Unversioned(before, f.pattern) != mintcfg.Unversioned(after, f.pattern) {
		return "changes " + f.path + " beyond its version line", nil
	}
	return "", nil
}
