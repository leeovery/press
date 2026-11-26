// Package release is a Developer ID release's upload: whether what's kept
// fits the tag, building it again where it doesn't, uploading it to the
// GitHub release, and telling the tap.
package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/version"
)

// TellFunc tells the tap of the release kept in kept.
type TellFunc func(ctx context.Context, j *job.Job, kept string) error

// Upload uploads the kept release to its GitHub release, building the tag
// again with rebuild where what's kept doesn't fit it, then tells the tap
// with tell. Under --dry-run it says what it would upload, build again or
// send, and sends nothing; a check build's, with no tag or release yet, as
// far as what's kept can tell. Upload never holds the work folder: rebuild
// holds it itself.
func Upload(ctx context.Context, j *job.Job, tell TellFunc, rebuild job.StepFunc) error {
	u := uploader{j: j, gh: github.Client{R: j.Runner, Dir: j.Repo.Root}, kept: j.Work.Kept(j.Version), tell: tell}
	s, err := u.standing(ctx)
	if err != nil {
		return err
	}
	if j.DryRun && s != standingReleased {
		return u.unreleased(ctx, s)
	}
	if err := ensureReleased(j, s); err != nil {
		return err
	}
	if err := ensureTellable(j); err != nil {
		return err
	}
	why, err := Fits(ctx, j)
	if err != nil {
		return err
	}
	if err := ensureRebuildable(j, why); err != nil {
		return err
	}
	if j.DryRun {
		return u.dryRun(ctx, why)
	}
	if err := u.rebuild(ctx, why, rebuild); err != nil {
		return err
	}
	if err := u.upload(ctx); err != nil {
		return err
	}
	return u.tellTap(ctx)
}

// ensureRebuildable refuses a release that what's kept doesn't fit, as why
// says, whose tag holds no .press.toml to build it again with: j has the
// checkout's config, and no commit.
func ensureRebuildable(j *job.Job, why string) error {
	if why == "" || j.Commit != "" {
		return nil
	}
	return failure.Fail(fmt.Sprintf("nothing kept fits %s, as %s, and %s has no .press.toml, so press can't build it again", j.Tag, why, j.Tag), "")
}

// uploader is one upload: its job, gh in its repository, the release kept
// for its version, and what tells the tap.
type uploader struct {
	j    *job.Job
	gh   github.Client
	kept string
	tell TellFunc
}

// standing is how far a release has come: its tag made, then its GitHub
// release.
type standing int

// The standings of a release.
const (
	standingUntagged standing = iota
	standingTagged
	standingReleased
)

// standing is how far the release has come.
func (u uploader) standing(ctx context.Context) (standing, error) {
	if u.j.Tag == "" {
		return standingUntagged, nil
	}
	tagged, err := u.j.Repo.Tagged(ctx, u.j.Tag)
	if err != nil || !tagged {
		return standingUntagged, err
	}
	released, err := u.gh.ReleaseExists(ctx, u.j.Tag)
	if err != nil || !released {
		return standingTagged, err
	}
	return standingReleased, nil
}

// ensureReleased refuses a release whose tag isn't made, or has no GitHub
// release, as when mint's publish fails.
func ensureReleased(j *job.Job, s standing) error {
	switch s {
	case standingUntagged:
		return failure.Fail("no tag "+j.Tag+": press upload uploads to a tagged release", "fetch the tags (git fetch --tags), or name a version mint has tagged")
	case standingTagged:
		return failure.Fail(
			"gh finds no GitHub release "+j.Tag+", as when mint's publish fails",
			"make it, as gh release create "+j.Tag+" --verify-tag, then press upload "+j.Version,
		)
	case standingReleased:
	}
	return nil
}

// ensureTellable refuses, before anything goes up, a release whose tap the
// account can't tell: one the tap is told of, which isn't a pre-release.
func ensureTellable(j *job.Job) error {
	_, err := tapOf(j)
	return err
}

// tapOf is the repository of the tap j's release tells, "" where it tells
// none: it has no tap output, or is a pre-release.
func tapOf(j *job.Job) (string, error) {
	out := j.Project.Outputs.Tap()
	if out == nil || version.Prerelease(j.Version) {
		return "", nil
	}
	tap, err := j.Account.TapFor(*out)
	return tap.Repo, err
}

// unreleased says, for a dry run of a check build, whose tag isn't made or
// has no GitHub release, what would go up once it has, from what's kept,
// and what the tap would be sent.
func (u uploader) unreleased(ctx context.Context, s standing) error {
	j := u.j
	missing := "isn't tagged"
	if s == standingTagged {
		missing = "has no GitHub release"
	}
	j.Log.Sayf("%s %s, so this says only what press would upload once it is.", j.Tag, missing)
	_, why, err := keptWhole(j)
	if err != nil {
		return err
	}
	if why != "" {
		return failure.Fail("nothing kept to upload, as "+why, "press prepare "+j.Version+" builds and keeps it")
	}
	if err := u.sayFiles(); err != nil {
		return err
	}
	if err := ensureTellable(j); err != nil {
		return err
	}
	return u.tellTap(ctx)
}

// dryRun says what the upload would do: build the tag again, as why says,
// and upload what that makes; or upload what's kept, beside what the
// release holds already, and tell the tap.
func (u uploader) dryRun(ctx context.Context, why string) error {
	j := u.j
	if why == "" {
		if err := u.sayFiles(); err != nil {
			return err
		}
		if err := u.sayListed(ctx); err != nil {
			return err
		}
		return u.tellTap(ctx)
	}
	j.Log.Sayf("Would build %s again, as %s.", j.Tag, why)
	j.Log.Sayf("Would upload to %s, once built:", j.Tag)
	for _, name := range u.files() {
		j.Log.Say("  " + name)
	}
	repo, err := tapOf(j)
	if err != nil || repo == "" {
		return err
	}
	j.Log.Sayf("Would tell %s the rebuilt release's sums, if %s is the latest release.", repo, j.Tag)
	return nil
}

// rebuild builds the tag again with build, where what's kept doesn't fit
// it, as why says.
func (u uploader) rebuild(ctx context.Context, why string, build job.StepFunc) error {
	if why == "" {
		return nil
	}
	u.j.Log.Sayf("Building %s again, as %s.", u.j.Tag, why)
	if err := build(ctx, u.j); err != nil {
		return u.finishing(fmt.Errorf("build %s again: %w", u.j.Tag, err))
	}
	return nil
}

// sayFiles says what would go up, each file kept with its size.
func (u uploader) sayFiles() error {
	u.j.Log.Sayf("Would upload to %s:", u.j.Tag)
	for _, name := range u.files() {
		size, err := u.size(name)
		if err != nil {
			return err
		}
		u.j.Log.Sayf("  %s  %d", name, size)
	}
	return nil
}

// sayListed says which of the files the release holds already, and
// whether at the size kept.
func (u uploader) sayListed(ctx context.Context) error {
	listed, err := u.gh.Assets(ctx, u.j.Tag)
	if err != nil {
		return err
	}
	for _, name := range u.files() {
		on, held := listed[name]
		if !held {
			continue
		}
		size, err := u.size(name)
		if err != nil {
			return err
		}
		same := "the same size"
		if on != size {
			same = fmt.Sprintf("%d bytes, not %d", on, size)
		}
		u.j.Log.Sayf("  %s is on %s already, %s", name, u.j.Tag, same)
	}
	return nil
}

// upload uploads what's kept to the release, then checks GitHub lists each
// file at the size kept.
func (u uploader) upload(ctx context.Context) error {
	j, names := u.j, u.files()
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(u.kept, name)
	}
	if err := u.gh.Upload(ctx, j.Tag, paths); err != nil {
		return u.finishing(err)
	}
	listed, err := u.gh.Assets(ctx, j.Tag)
	if err != nil {
		return u.finishing(err)
	}
	for _, name := range names {
		size, err := u.size(name)
		if err != nil {
			return u.finishing(err)
		}
		if on, held := listed[name]; !held || on != size {
			said := "missing"
			if held {
				said = fmt.Sprint(on)
			}
			return failure.Fail(fmt.Sprintf("GitHub lists %s on %s as %s, not %d bytes", name, j.Tag, said, size), u.finish())
		}
	}
	j.Log.Sayf("Uploaded %s to %s", strings.Join(names, ", "), j.Tag)
	return nil
}

// tellTap hands what's kept to tell, where the release has a tap output.
func (u uploader) tellTap(ctx context.Context) error {
	if u.j.Project.Outputs.Tap() == nil {
		return nil
	}
	return u.tell(ctx, u.j, u.kept)
}

// files are the names of what goes up: the checksums file, where there's
// one, then each archive. A .sha256 of an archive stays kept.
func (u uploader) files() []string {
	names := archiveNames(u.j)
	if checksums := u.j.Project.ChecksumsName(u.j.Version); checksums != "" {
		names = append([]string{checksums}, names...)
	}
	return names
}

// size is the size of the file name kept.
func (u uploader) size(name string) (int64, error) {
	info, err := os.Stat(filepath.Join(u.kept, name))
	if err != nil {
		return 0, fmt.Errorf("read what's kept: %w", err)
	}
	return info.Size(), nil
}

// finish is how a release that failed partway is finished.
func (u uploader) finish() string {
	return "press upload " + u.j.Version + ", run again, finishes the release"
}

// finishing is err, a failure partway through the release, of its own
// kind, with how to finish the release after its own fix.
func (u uploader) finishing(err error) error {
	kind, fix := failure.KindFailed, u.finish()
	if e, ok := errors.AsType[*failure.Error](err); ok {
		kind = e.Kind
		if e.Fix != "" {
			fix = e.Fix + "; then " + fix
		}
	}
	return &failure.Error{Kind: kind, What: err.Error(), Fix: fix, Err: err}
}
