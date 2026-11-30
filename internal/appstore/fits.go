package appstore

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/xcode"
)

// Fits says why what's kept of j's version isn't its release's build, ""
// where it is: an archive is kept with the commit it was built from, its app
// named at the version; and, for a release tagged, that commit is under the
// tag, which changes nothing since but the bookkeeping its config lists.
func Fits(ctx context.Context, j *job.Job) (string, error) {
	kept := j.Work.Kept(j.Version)
	archive := archivePath(kept, j.Project)
	name := filepath.Base(archive)
	if !files.IsRegular(filepath.Join(archive, "Info.plist")) {
		return kept + " has no " + name, nil
	}
	commit, found := keptCommit(kept)
	if !found {
		return kept + " has no commit, the one built", nil
	}
	info, err := xcode.ReadInfo(ctx, j.Runner, archive)
	if err != nil {
		return "", err
	}
	if info.App.BundleID == "" || info.App.Build == "" {
		return name + " names no app", nil
	}
	if want := version.Plain(j.Version); info.App.Version != want {
		return fmt.Sprintf("%s holds version %s, not %s", name, cmp.Or(info.App.Version, "none"), want), nil
	}
	tagged, err := j.Tagged(ctx)
	if err != nil || !tagged {
		return "", err
	}
	under, err := j.Repo.IsAncestor(ctx, commit, j.Tag)
	if err != nil {
		return "", err
	}
	if !under {
		return fmt.Sprintf("%s, the commit built, isn't under %s", commit, j.Tag), nil
	}
	why, err := j.Repo.Beyond(ctx, commit, gitrepo.Release{Tag: j.Tag, Version: j.Version, Bookkeeping: j.Project.Bookkeeping})
	if err != nil || why == "" {
		return "", err
	}
	return fmt.Sprintf("%s, since %s, the commit built, %s", j.Tag, commit, why), nil
}

// keptCommit is the commit the release kept in kept was built from, and
// whether it names one.
func keptCommit(kept string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(kept, "commit"))
	commit := strings.TrimSpace(string(data))
	return commit, err == nil && gitrepo.IsCommit(commit)
}
