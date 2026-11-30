// Package release is a Developer ID release's upload: whether what's kept
// fits the tag, building it again where it doesn't, uploading it to the
// GitHub release, and pushing its formula or cask to the tap.
package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/version"
)

// TellFunc tells the tap of the release r.
type TellFunc func(ctx context.Context, j *job.Job, r Told) error

// Upload uploads the kept release to its GitHub release, building the tag
// again with rebuild where what's kept doesn't fit it, then tells the tap
// with tell. It never replaces a published build, and judges what the
// release lists by its bytes, each downloaded and summed:
//   - an asset listed whose upload never finished is refused;
//   - a release that lists every asset gets nothing built or uploaded,
//     its archives agreeing with its checksums, and the tap is told the
//     sums of the archives it serves;
//   - one that lists some gets the rest, where what's kept fits the tag and
//     each listed is what's kept; else it's refused, as a build made again
//     can't be what's published;
//   - one that lists none gets them all, built again where nothing kept
//     fits.
//
// Under --dry-run it says what it would upload, build again or send, and
// sends nothing; a check build's, with no tag or release yet, as far as
// what's kept can tell. Upload never holds the work folder: rebuild holds
// it itself. An interrupt says what it stopped and how to finish.
func Upload(ctx context.Context, j *job.Job, tell TellFunc, rebuild job.StepFunc) error {
	u := uploader{j: j, gh: github.Client{R: j.Runner, Dir: j.Repo.Root}, kept: j.Work.Kept(j.Version), tell: tell}
	s, err := u.standing(ctx)
	if err != nil {
		return u.stopped("finding the release "+j.Tag, err)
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
	listed, err := u.gh.Assets(ctx, j.Tag)
	if err != nil {
		return u.finishing("reading what "+j.Tag+" lists", err)
	}
	if err := u.ensureFinished(listed); err != nil {
		return err
	}
	served, err := u.read(ctx, listed)
	if err != nil {
		return u.finishing("reading what "+j.Tag+" serves", err)
	}
	defer served.remove()
	if u.listsEvery(listed) {
		return u.published(ctx, served)
	}
	why, err := Fits(ctx, j)
	if err != nil {
		return u.stopped("reading what's kept of "+j.Tag, err)
	}
	if why != "" {
		return u.buildAgain(ctx, why, listed, rebuild)
	}
	if err := u.ensureKeptServed(served); err != nil {
		return err
	}
	if j.DryRun {
		if err := u.sayFiles(listed); err != nil {
			return err
		}
		return u.tellKept(ctx)
	}
	if err := u.upload(ctx, listed); err != nil {
		return err
	}
	return u.tellKept(ctx)
}

// buildAgain builds the tag again, as why says nothing kept fits it, and
// uploads all it makes; or, under --dry-run, says it would. A release that
// lists any of it already is refused first: a build made again is signed,
// timestamped and notarised anew, so it can't be what's published.
func (u uploader) buildAgain(ctx context.Context, why string, listed map[string]github.Asset, rebuild job.StepFunc) error {
	j := u.j
	if held := u.held(listed); len(held) > 0 {
		return failure.Fail(
			fmt.Sprintf("nothing kept fits %s, as %s, and %s lists %s already: a build made again is signed and notarised anew, so it can't be what's published", j.Tag, why, j.Tag, strings.Join(held, ", ")),
			u.deleteAssets(held...),
		)
	}
	if err := ensureRebuildable(j, why); err != nil {
		return err
	}
	if j.DryRun {
		return u.sayBuildAgain(why)
	}
	j.Log.Sayf("Building %s again, as %s.", j.Tag, why)
	if err := rebuild(ctx, j); err != nil {
		return u.finishing("building "+j.Tag+" again", fmt.Errorf("build %s again: %w", j.Tag, err))
	}
	if err := u.upload(ctx, nil); err != nil {
		return err
	}
	return u.tellKept(ctx)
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
	tagged, err := u.j.Tagged(ctx)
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
		return failure.Fail("no tag "+j.Tag+": press upload uploads to a tagged release", "fetch the tags (git fetch --tags), or name a version that's tagged; a release tagged before .press.toml's tag pattern changed uploads from a checkout of its tag")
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
// account names none of: one the tap is told of, which isn't a
// pre-release.
func ensureTellable(j *job.Job) error {
	_, _, err := tapOf(j)
	return err
}

// tapOf is the tap j's release is pushed to, and the file it pushes there;
// none where it pushes none: it has no tap output, or is a pre-release.
func tapOf(j *job.Job) (to config.Tap, path string, err error) {
	out := j.Project.Outputs.Tap()
	if out == nil || version.Prerelease(j.Version) {
		return config.Tap{}, "", nil
	}
	if to, err = accountTap(j, *out); err != nil {
		return config.Tap{}, "", err
	}
	return to, to.File(out.Kind, out.Token), nil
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
	if err := u.sayFiles(nil); err != nil {
		return err
	}
	if err := ensureTellable(j); err != nil {
		return err
	}
	return u.tellKept(ctx)
}

// sayBuildAgain says what a release that lists nothing would be given,
// built again as why says: everything that build makes, and the tap told.
func (u uploader) sayBuildAgain(why string) error {
	j := u.j
	j.Log.Sayf("Would build %s again, as %s.", j.Tag, why)
	j.Log.Sayf("Would upload to %s, once built:", j.Tag)
	for _, name := range u.files() {
		j.Log.Say("  " + name)
	}
	to, path, err := tapOf(j)
	if err != nil || path == "" {
		return err
	}
	j.Log.Sayf("Would push %s at %s, with the rebuilt release's sums, to the tap, %s.", path, j.Version, to.Shown())
	return nil
}

// sayFiles says what would go up, each file kept with its size, but those
// listed, which the release holds already as kept.
func (u uploader) sayFiles(listed map[string]github.Asset) error {
	u.j.Log.Sayf("Would upload to %s:", u.j.Tag)
	for _, name := range u.files() {
		size, err := u.size(name)
		if err != nil {
			return err
		}
		if _, on := listed[name]; on {
			u.j.Log.Sayf("  %s is on %s already, as kept", name, u.j.Tag)
			continue
		}
		u.j.Log.Sayf("  %s  %d", name, size)
	}
	return nil
}

// upload uploads what's kept that the release doesn't list, then checks
// GitHub lists each file whole: uploaded, at the size kept.
func (u uploader) upload(ctx context.Context, listed map[string]github.Asset) error {
	j := u.j
	var missing []string
	for _, name := range u.files() {
		if _, on := listed[name]; !on {
			missing = append(missing, name)
		}
	}
	paths := make([]string, len(missing))
	for i, name := range missing {
		paths[i] = filepath.Join(u.kept, name)
	}
	doing := "uploading to " + j.Tag
	if err := u.gh.Upload(ctx, j.Tag, paths); err != nil {
		return u.finishing(doing, err)
	}
	after, err := u.gh.Assets(ctx, j.Tag)
	if err != nil {
		return u.finishing(doing, err)
	}
	for _, name := range u.files() {
		size, err := u.size(name)
		if err != nil {
			return u.finishing(doing, err)
		}
		if err := u.ensureWhole(name, after, size); err != nil {
			return err
		}
	}
	j.Log.Sayf("Uploaded %s to %s", strings.Join(missing, ", "), j.Tag)
	return nil
}

// ensureWhole refuses name where GitHub, listing after, doesn't list it as
// uploaded at size. One uploaded at another size is taken off before the
// release is finished: run again, it's listed, and a project with no
// checksums has nothing to judge it by but what's kept.
func (u uploader) ensureWhole(name string, after map[string]github.Asset, size int64) error {
	on, held := after[name]
	said, fix := "", u.finish()
	switch {
	case !held:
		said = fmt.Sprintf("as missing, not %d bytes", size)
	case !on.Uploaded():
		said = fmt.Sprintf("as %s, an upload not finished", on.State)
	case on.Size != size:
		said, fix = fmt.Sprintf("as %d, not %d bytes", on.Size, size), u.deleteAssets(name)
	default:
		return nil
	}
	return failure.Fail(fmt.Sprintf("GitHub lists %s on %s %s", name, u.j.Tag, said), fix)
}

// tellKept hands the release kept to tell, where the release has a tap
// output.
func (u uploader) tellKept(ctx context.Context) error {
	if u.j.Project.Outputs.Tap() == nil {
		return nil
	}
	r, err := Kept(u.kept)
	if err != nil && !u.j.DryRun {
		return untold(u.j, err)
	}
	if err != nil {
		return err
	}
	return u.tell(ctx, u.j, r)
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
// kind, with how to finish the release after its own fix. An interrupt
// press hasn't worded is said as one, met while doing.
func (u uploader) finishing(doing string, err error) error {
	kind, what, fix := failure.KindFailed, err.Error(), u.finish()
	if e, ok := errors.AsType[*failure.Error](err); ok {
		kind = e.Kind
		if e.Fix != "" {
			fix = e.Fix + "; then " + fix
		}
	}
	if isInterrupt(err) && kind != failure.KindInterrupted {
		kind, what = failure.KindInterrupted, "interrupted "+doing
	}
	return &failure.Error{Kind: kind, What: what, Fix: fix, Err: err}
}

// stopped is err, but an interrupt met while doing, which says so, and how
// to finish the release.
func (u uploader) stopped(doing string, err error) error {
	if !isInterrupt(err) {
		return err
	}
	return u.finishing(doing, err)
}
