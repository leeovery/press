package release

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/shell"
)

// served is what the release serves of what press would upload: each asset
// it lists, downloaded into dir, and its sha256, by name.
type served struct {
	dir  string
	sums map[string]string
}

// remove removes what was downloaded.
func (s served) remove() {
	if s.dir != "" {
		_ = os.RemoveAll(s.dir)
	}
}

// sum is a sum function of the archives as they're served.
func (s served) sum(tag string) func(name string) (string, error) {
	return func(name string) (string, error) {
		if sum, ok := s.sums[name]; ok {
			return sum, nil
		}
		return "", fmt.Errorf("%s serves no %s", tag, name)
	}
}

// ensureFinished refuses, before anything, a release listing any of what
// press would upload in a state but uploaded: an upload never finished,
// whose bytes GitHub doesn't hold whole.
func (u uploader) ensureFinished(listed map[string]github.Asset) error {
	for _, name := range u.files() {
		if a, on := listed[name]; on && !a.Uploaded() {
			return failure.Fail(
				fmt.Sprintf("%s lists %s as %s, an upload never finished", u.j.Tag, name, a.State),
				u.deleteAssets(name),
			)
		}
	}
	return nil
}

// read downloads each of what press would upload that the release lists,
// and sums it.
func (u uploader) read(ctx context.Context, listed map[string]github.Asset) (served, error) {
	held := u.held(listed)
	if len(held) == 0 {
		return served{}, nil
	}
	// In the work folder's temp, which the next build clears, so what a
	// second Ctrl-C leaves goes then.
	if err := os.MkdirAll(u.j.Work.Temp, 0o700); err != nil {
		return served{}, fmt.Errorf("read what %s serves: %w", u.j.Tag, err)
	}
	dir, err := os.MkdirTemp(u.j.Work.Temp, "press-served-")
	if err != nil {
		return served{}, fmt.Errorf("read what %s serves: %w", u.j.Tag, err)
	}
	s := served{dir: dir, sums: map[string]string{}}
	for _, name := range held {
		path := filepath.Join(dir, name)
		if err := u.gh.Download(ctx, u.j.Tag, name, path); err != nil {
			s.remove()
			return served{}, err
		}
		if s.sums[name], err = archive.SHA256(path); err != nil {
			s.remove()
			return served{}, err
		}
	}
	return s, nil
}

// held are the names of what press would upload that the release lists.
func (u uploader) held(listed map[string]github.Asset) []string {
	var held []string
	for _, name := range u.files() {
		if _, on := listed[name]; on {
			held = append(held, name)
		}
	}
	return held
}

// listsEvery reports whether listed, what the release lists, holds every
// file the upload would send.
func (u uploader) listsEvery(listed map[string]github.Asset) bool {
	return len(u.held(listed)) == len(u.files())
}

// published hands on a release that lists every asset already: press
// builds and uploads nothing, as it never replaces a published build. The
// archives served must agree with the checksums served, and the sums handed
// on, for tap, are those of the archives as served. Where what's kept isn't
// what's served, it says so.
func (u uploader) published(ctx context.Context, s served) error {
	j := u.j
	does := "builds and uploads"
	if j.DryRun {
		does = "would build and upload"
	}
	j.Log.Sayf("%s lists every asset already, so press %s nothing: it never replaces a published build.", j.Tag, does)
	if err := u.checkServed(s); err != nil {
		return err
	}
	if j.Project.Outputs.Tap() == nil {
		return nil
	}
	commit, err := u.tagCommit(ctx)
	if err != nil {
		return u.finishing("reading what "+j.Tag+" serves", err)
	}
	j.Published = &job.Published{Commit: commit, Sum: s.sum(j.Tag)}
	return nil
}

// served is the release the tag's GitHub release serves, as the tap is
// told of it, read as published reads it: refused, before anything's
// downloaded, where an upload never finished, or it doesn't serve every
// file github-release uploads.
func (u uploader) served(ctx context.Context) (job.Published, error) {
	j := u.j
	listed, err := u.gh.Assets(ctx, j.Tag)
	if err != nil {
		return job.Published{}, err
	}
	if err := u.ensureFinished(listed); err != nil {
		return job.Published{}, err
	}
	if missing := u.unserved(listed); len(missing) > 0 {
		return job.Published{}, u.notServed(missing)
	}
	s, err := u.read(ctx, listed)
	if err != nil {
		return job.Published{}, err
	}
	defer s.remove()
	if err := u.checkServed(s); err != nil {
		return job.Published{}, err
	}
	commit, err := u.tagCommit(ctx)
	if err != nil {
		return job.Published{}, err
	}
	return job.Published{Commit: commit, Sum: s.sum(j.Tag)}, nil
}

// unserved are the files github-release uploads that listed, what the
// release lists, doesn't hold.
func (u uploader) unserved(listed map[string]github.Asset) []string {
	var missing []string
	for _, name := range u.files() {
		if _, on := listed[name]; !on {
			missing = append(missing, name)
		}
	}
	return missing
}

// notServed refuses a release missing files github-release uploads: an
// archive, which the formula or cask would point at, or the checksums
// alone, which leave the upload unfinished.
func (u uploader) notServed(missing []string) error {
	j := u.j
	archives := archiveNames(j)
	what := fmt.Sprintf("%s doesn't serve %s, so its upload is unfinished, and the tap isn't told", j.Tag, strings.Join(missing, ", "))
	if slices.ContainsFunc(missing, func(name string) bool { return slices.Contains(archives, name) }) {
		what = fmt.Sprintf("%s doesn't serve %s, so the tap isn't told: the %s would point at files GitHub doesn't have", j.Tag, strings.Join(missing, ", "), j.Project.Outputs.Tap().Kind)
	}
	return failure.Fail(what, publishing(j))
}

// checkServed refuses s, what the release serves of every file, where its
// archives aren't what its checksums list, and says where what's kept
// isn't what's served.
func (u uploader) checkServed(s served) error {
	if err := u.ensureServedAgree(s); err != nil {
		return err
	}
	return u.sayKeptApart(s)
}

// ensureServedAgree refuses a release whose archives, as served, aren't
// what its checksums, as served, list, naming the first that isn't: one of
// them is cut short, or of another build. A project with no checksums file
// has nothing of the release's own to judge its archives by.
func (u uploader) ensureServedAgree(s served) error {
	name := u.j.Project.ChecksumsName(u.j.Version)
	if name == "" {
		return nil
	}
	listed, err := archive.ReadSums(filepath.Join(s.dir, name))
	if err != nil {
		return err
	}
	for _, a := range archiveNames(u.j) {
		sum, ok := listed[a]
		switch {
		case !ok:
			return failure.Fail(fmt.Sprintf("%s serves %s, and its %s lists no sum of it", u.j.Tag, a, name), u.deleteAssets(name))
		case sum != s.sums[a]:
			return failure.Fail(
				fmt.Sprintf("%s serves %s, and it isn't what its %s lists: one of them is cut short, or of another build", u.j.Tag, a, name),
				u.deleteAssets(a),
			)
		}
	}
	return nil
}

// sayKeptApart says which archive kept, where what's kept is whole, isn't
// the one the release serves, by its sum.
func (u uploader) sayKeptApart(s served) error {
	if _, why, err := keptWhole(u.j); why != "" || err != nil {
		return err
	}
	for _, a := range archiveNames(u.j) {
		kept, err := archive.SHA256(filepath.Join(u.kept, a))
		if err != nil {
			return err
		}
		if kept != s.sums[a] {
			u.j.Log.Sayf("%s kept in %s isn't the one %s serves, by its sum: the tap is told the one served, and nothing is replaced.", a, u.kept, u.j.Tag)
		}
	}
	return nil
}

// ensureKeptServed refuses, before anything goes up, a release listing any
// of what's kept as other bytes, by sum: what goes up beside it would be
// another build's. An archive that differs is named before the checksums,
// which differ because it does.
func (u uploader) ensureKeptServed(s served) error {
	names := archiveNames(u.j)
	if checksums := u.j.Project.ChecksumsName(u.j.Version); checksums != "" {
		names = append(names, checksums)
	}
	for _, name := range names {
		sum, on := s.sums[name]
		if !on {
			continue
		}
		kept, err := archive.SHA256(filepath.Join(u.kept, name))
		if err != nil {
			return err
		}
		if kept != sum {
			return failure.Fail(
				fmt.Sprintf("%s lists %s already, and it isn't what's kept: press never replaces a published build", u.j.Tag, name),
				u.deleteAssets(name),
			)
		}
	}
	return nil
}

// tagCommit is the commit the tag names, whose tap template the tap is
// filled from where nothing kept says which was built.
func (u uploader) tagCommit(ctx context.Context) (string, error) {
	if u.j.Commit != "" {
		return u.j.Commit, nil
	}
	return u.j.Repo.Commit(ctx, u.j.Tag)
}

// deleteAssets is the fix that takes the assets names off the release, so
// the upload, run again, sends what's kept.
func (u uploader) deleteAssets(names ...string) string {
	commands := make([]string, len(names))
	for i, name := range names {
		commands[i] = shell.Join([]string{"gh", "release", "delete-asset", u.j.Tag, name, "-R", u.gh.Repo})
	}
	they := "it's"
	if len(names) > 1 {
		they = "they're"
	}
	return fmt.Sprintf("where %s to go, %s, then %s", they, strings.Join(commands, "; "), u.then)
}
