package release

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
)

// commitRule is a kept release's commit: a SHA-1 or SHA-256 commit.
var commitRule = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Fits says why the release kept for j's version isn't its tag's, or ""
// where it is: what's kept is whole (keptWhole), and its commit is under
// the tag, which changes nothing since but mint's bookkeeping.
func Fits(ctx context.Context, j *job.Job) (why string, err error) {
	commit, why, err := keptWhole(j)
	if why != "" || err != nil {
		return why, err
	}
	under, err := j.Repo.IsAncestor(ctx, commit, j.Tag)
	if err != nil {
		return "", err
	}
	if !under {
		return commit + ", the commit built, isn't under " + j.Tag, nil
	}
	beyond, err := gitrepo.BookkeepingOnly(ctx, j.Repo, commit, j.Tag)
	if err != nil || beyond == "" {
		return "", err
	}
	return j.Tag + ", since " + commit + ", the commit built, " + beyond, nil
}

// keptWhole is the commit the release kept for j's version was built from,
// or why what's kept isn't that release whole: its commit, its sums and
// each archive matching its sum, with the submission Apple accepted where
// anything's notarised. It asks nothing of the tag, which a check build
// hasn't.
func keptWhole(j *job.Job) (commit, why string, err error) {
	kept := j.Work.Kept(j.Version)
	archives := archiveNames(j)
	listing := sumsFiles(j, archives)
	for _, name := range slices.Concat([]string{"commit"}, listing, archives) {
		if !isFile(filepath.Join(kept, name)) {
			return "", kept + " has no " + name, nil
		}
	}
	if why, err := matchSums(kept, listing, archives); why != "" || err != nil {
		return "", why, err
	}
	if why, err := notarised(j, kept); why != "" || err != nil {
		return "", why, err
	}
	commit, err = readRecord(kept, "commit")
	if err != nil {
		return "", "", err
	}
	if !commitRule.MatchString(commit) {
		return "", kept + "/commit holds no commit", nil
	}
	return commit, "", nil
}

// notarised says why what's kept may not be what Apple notarised, or ""
// where it is, or nothing needs notarising.
func notarised(j *job.Job, kept string) (string, error) {
	if !j.Project.NeedsNotarising() {
		return "", nil
	}
	id, err := readRecord(kept, "notarised")
	if err != nil || id != "" {
		return "", err
	}
	return kept + " has no notarised, the submission Apple accepted, so what's kept may be a build Apple never saw", nil
}

// matchSums says which of archives in kept its sums files, sumsFiles,
// don't list, or list another sum for, or "" where each matches.
func matchSums(kept string, sumsFiles, archives []string) (string, error) {
	sums := map[string]string{}
	for _, f := range sumsFiles {
		read, err := archive.ReadSums(filepath.Join(kept, f))
		if err != nil {
			return "", err
		}
		maps.Copy(sums, read)
	}
	for _, a := range archives {
		want, listed := sums[a]
		if !listed {
			return kept + "'s sums don't list " + a, nil
		}
		got, err := archive.SHA256(filepath.Join(kept, a))
		if err != nil {
			return "", err
		}
		if got != want {
			return a + " doesn't match its sum", nil
		}
	}
	return "", nil
}

// sumsFiles are the files holding the sums of archives, j's release's:
// its checksums file, else a .sha256 each.
func sumsFiles(j *job.Job, archives []string) []string {
	if name := j.Project.ChecksumsName(j.Version); name != "" {
		return []string{name}
	}
	files := make([]string, len(archives))
	for i, a := range archives {
		files[i] = a + ".sha256"
	}
	return files
}

// archiveNames are the names of the archives j's release ships.
func archiveNames(j *job.Job) []string {
	var names []string
	for _, a := range j.Project.Archives(j.Version) {
		names = append(names, a.Name)
	}
	return names
}

// readRecord is the record name kept beside a release, trimmed: "" where
// there's none.
func readRecord(kept, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(kept, name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read what's kept: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

// isFile reports whether path is a file.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
