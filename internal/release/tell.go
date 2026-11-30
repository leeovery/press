package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/tap"
	"github.com/leeovery/press/internal/taprepo"
	"github.com/leeovery/press/internal/version"
)

// Kept is the release kept in kept as the tap is told of it: the commit it
// was built from, and its archives' own sums.
func Kept(kept string) (job.Published, error) {
	commit, err := keptCommit(kept)
	return job.Published{Commit: commit, Sum: keptSum(kept)}, err
}

// keptCommit is the commit the release kept in kept was built from.
func keptCommit(kept string) (string, error) {
	data, err := os.ReadFile(filepath.Join(kept, "commit"))
	if err != nil {
		return "", fmt.Errorf("read the commit kept with the release: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

// Tap is the tap block: it pushes the release's formula or cask to the
// account's tap, from press's own clone of it, where the version isn't a
// pre-release. It's filled with the sums github-release handed on in j,
// else those of what the tag's GitHub release serves, which is refused,
// the tap left, till it serves every file github-release uploads. The file
// is the template of the release's commit filled, or, for a schema 1 tag,
// the tap's own file patched. A tap whose file holds a newer version is left: a
// later release superseded this one. A dry run shows the diff it would
// push, and pushes nothing. A failure says the release is uploaded, and how
// to finish it.
func Tap(ctx context.Context, j *job.Job) error {
	out := j.Project.Outputs.Tap()
	if out == nil {
		return failure.Fail(j.Project.Name+" ships no formula or cask, so press has nothing to push to the tap", "")
	}
	if version.Prerelease(j.Version) {
		j.Log.Sayf("%s is a pre-release, so the tap isn't told: it stays on the latest release.", j.Version)
		return nil
	}
	r, err := toTell(ctx, j)
	if err != nil {
		return err
	}
	if j.DryRun {
		r.Sum = orMissing(r.Sum)
		return tellOnce(ctx, j, *out, r)
	}
	if err := tellOnce(ctx, j, *out, r); err != nil {
		return untold(j, err)
	}
	return nil
}

// toTell is the release the tap is told of: the one github-release handed
// on, else the one the tag's GitHub release serves, read as github-release
// reads it, so the tap names only what GitHub serves, by its sums. A dry
// run of a release not yet tagged or released takes what github-release
// would upload.
func toTell(ctx context.Context, j *job.Job) (job.Published, error) {
	if j.Published != nil {
		return *j.Published, nil
	}
	u, err := newUploader(ctx, j)
	if err != nil {
		return job.Published{}, err
	}
	u.then = publishing(j)
	s, err := u.standing(ctx)
	switch {
	case err != nil:
		return job.Published{}, err
	case s == standingReleased:
		return u.served(ctx)
	case j.DryRun:
		return u.toUpload(ctx, s)
	case s == standingUntagged:
		return job.Published{}, failure.Fail("no tag "+j.Tag+": the tap is told of a tagged release", "fetch the tags (git fetch --tags), or name a version that's tagged")
	}
	return job.Published{}, u.ensureReleased(s)
}

// toUpload is, for a dry run of a release whose tag isn't made, as s says,
// or has no GitHub release, what the tap would be told once github-release
// uploads it: the release kept, where it's whole; once the tag is made,
// where it fits the tag, else the build publishing makes again, its sums
// unknown till it's made.
func (u uploader) toUpload(ctx context.Context, s standing) (job.Published, error) {
	j := u.j
	u.sayNotYet(s, "push")
	if s == standingUntagged {
		return u.keptWhole()
	}
	why, err := Fits(ctx, j)
	switch {
	case err != nil:
		return job.Published{}, err
	case why == "":
		return Kept(u.kept)
	}
	if err := ensureRebuildable(j, why); err != nil {
		return job.Published{}, err
	}
	j.Log.Sayf("Nothing kept fits %s, as %s: publishing builds it again, and the tap would be told that build's sums.", j.Tag, why)
	commit, err := u.tagCommit(ctx)
	if err != nil {
		return job.Published{}, err
	}
	return toBuild(commit), nil
}

// keptWhole is the release kept, refused where it isn't whole.
func (u uploader) keptWhole() (job.Published, error) {
	_, why, err := keptWhole(u.j)
	if err != nil {
		return job.Published{}, err
	}
	if why != "" {
		return job.Published{}, failure.Fail("nothing kept to tell the tap of, as "+why, u.j.Builds(u.j.Version)+" builds and keeps it")
	}
	return Kept(u.kept)
}

// publishing is the fix that puts j's release on GitHub and tells the tap
// of it: the workflow that runs github-release, run; else github-release,
// then tap, alone.
func publishing(j *job.Job) string {
	w, ok := j.Process.Holding(config.BlockGitHubRelease)
	switch {
	case !ok:
		return "press github-release " + j.Version + " uploads the release, then press tap " + j.Version + " tells the tap"
	case !slices.Contains(w.Blocks, config.BlockTap):
		return "press run " + w.Name + " " + j.Version + " uploads the release, then press tap " + j.Version + " tells the tap"
	}
	return "press run " + w.Name + " " + j.Version + " uploads the release and tells the tap"
}

// tellOnce tells the tap of r, or shows what it would push, holding the
// clone throughout.
func tellOnce(ctx context.Context, j *job.Job, out config.TapOutput, r job.Published) error {
	t, err := newTeller(ctx, j, out, r)
	if err != nil {
		return err
	}
	release, err := t.clone.Hold(j.Holds, j.PID, j.Alive, j.Log.Say)
	if err != nil {
		return err
	}
	defer release()
	if j.DryRun {
		return t.show(ctx)
	}
	return t.push(ctx)
}

// untold is err, met once the release is uploaded and before the tap took
// it: it says so first, so what git said ends it, and that press tap
// finishes the release, but where err's fix says how. An interrupt stays
// one.
func untold(j *job.Job, err error) error {
	kind, what, fix := failure.KindFailed, err.Error(), uploadAgain(j)
	if e, ok := errors.AsType[*failure.Error](err); ok {
		kind = e.Kind
		switch {
		case errors.Is(err, errFinishedByHand):
			fix = e.Fix
		case e.Fix != "":
			fix = e.Fix + "; then " + fix
		}
	}
	if isInterrupt(err) && kind != failure.KindInterrupted {
		kind, what = failure.KindInterrupted, "press was interrupted"
	}
	return &failure.Error{Kind: kind, What: "the release is uploaded, but the tap isn't told: " + what, Fix: fix, Err: err}
}

// errFinishedByHand marks a failure that press tap, run again as things
// are, meets again: its fix says how to finish the release.
var errFinishedByHand = errors.New("the release is finished by hand")

// uploadAgain is the fix that finishes the release of j: the tap, holding
// the file already, is left as it is.
func uploadAgain(j *job.Job) string { return "run press tap " + j.Version }

// teller tells the tap of one release.
type teller struct {
	j     *job.Job
	out   config.TapOutput
	tap   config.Tap
	clone taprepo.Clone
	// path is the file's path in the tap; rendered the file the template
	// fills, "" where the tap's own file is patched.
	path, rendered string
	values         tap.Values
}

// newTeller readies the telling of r: the account's tap and its clone, the
// values the file is filled with, and the file the template fills, which
// doesn't change as the tap does. A token the tap takes no file for is
// refused before anything is read.
func newTeller(ctx context.Context, j *job.Job, out config.TapOutput, r job.Published) (*teller, error) {
	to, err := accountTap(j, out)
	if err != nil {
		return nil, err
	}
	if err := tap.CheckToken(out); err != nil {
		return nil, err
	}
	values, err := valuesOf(j.Project, j.Version, r.Sum)
	if err != nil {
		return nil, err
	}
	t := &teller{
		j:      j,
		out:    out,
		tap:    to,
		clone:  taprepo.New(j.Machine.Cache, to, j.Runner, j.Log.Say),
		path:   to.File(out.Kind, out.Token),
		values: values,
	}
	if out.Template != "" {
		if t.rendered, err = (tapFile{out: out, path: t.path, commit: r.Commit}).render(ctx, j, values); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// change is the release's file, written whole into the tap and committed.
func (t *teller) change() taprepo.Change {
	return taprepo.Change{
		Path:    t.path,
		Message: fmt.Sprintf("Update %s %s to %s", t.out.Token, t.out.Kind, t.j.Version),
		Make:    t.make,
	}
}

// make is the file the tap is to hold, made from the tap as a try finds
// it: none where the tap holds a newer version, said; refused where the
// tap holds the token as the other kind of file.
func (t *teller) make(tree taprepo.Tree) (taprepo.File, error) {
	if err := t.ensureNotTheOtherKind(tree); err != nil {
		return taprepo.File{}, err
	}
	current, found, err := tree.Read(t.path)
	if err != nil {
		return taprepo.File{}, err
	}
	if held, ok := tap.VersionOf(current); ok && version.Newer(held, t.j.Version) {
		t.j.Log.Sayf("The tap's %s holds %s, newer than %s: a later release superseded this one, so the tap stays on %s.", t.path, held, t.j.Version, held)
		return taprepo.File{Leave: true}, nil
	}
	switch {
	case t.rendered != "":
		return taprepo.File{Text: t.rendered}, nil
	case !found:
		return taprepo.File{}, t.nothingToPatch()
	}
	patched, err := t.patch(current)
	return taprepo.File{Text: patched}, err
}

// ensureNotTheOtherKind refuses a tap holding the token as the other kind
// of file: a cask where a formula is pushed, or the other way round.
func (t *teller) ensureNotTheOtherKind(tree taprepo.Tree) error {
	other := config.TapKindCask
	if t.out.Kind == config.TapKindCask {
		other = config.TapKindFormula
	}
	path := t.tap.File(other, t.out.Token)
	_, found, err := tree.Read(path)
	if err != nil || !found {
		return err
	}
	return failure.Fail(
		fmt.Sprintf("the tap's %s is in the way: the tap holds %s as a %s, so it can't take it as a %s too", path, t.out.Token, other, t.out.Kind),
		fmt.Sprintf("remove %s from the tap, if %s is no longer a %s", path, t.out.Token, other),
	)
}

// nothingToPatch is the tap holding no file for a schema 1 tag to patch.
func (t *teller) nothingToPatch() error {
	return t.byHand(fmt.Sprintf("the tap, %s, has no %s for press to patch", t.tap.Shown(), t.path), "add "+t.path+" to the tap", nil)
}

// patch is current, the tap's schema 1 file, patched.
func (t *teller) patch(current string) (string, error) {
	patched, err := tap.Patch(t.out, current, t.values)
	if err != nil {
		return "", t.byHand("the tap's "+t.path+" doesn't patch: "+err.Error(), "put "+t.path+" right in the tap", err)
	}
	return patched, nil
}

// byHand is what, a schema 1 tag's file in the tap that press can't patch,
// as err says: press tap, run again, reads the tag's schema 1 config, so it
// fails again till what does says is done by hand; else the next version
// ships on schema 2.
func (t *teller) byHand(what, does string, err error) error {
	fix := fmt.Sprintf("%s by hand, then run press tap %s, which patches it; "+
		"or ship the next version on schema 2, with a template (docs/phase-2-plan.md §2.4, §2.6)", does, t.j.Version)
	return &failure.Error{Kind: failure.KindFailed, What: what, Fix: fix, Err: errors.Join(errFinishedByHand, err)}
}

// push pushes the file to the tap, saying how it went.
func (t *teller) push(ctx context.Context) error {
	outcome, err := t.clone.Push(ctx, t.change())
	if err != nil {
		return err
	}
	switch outcome {
	case taprepo.OutcomePushed:
		t.j.Log.Sayf("Pushed %s at %s to the tap, %s.", t.path, t.j.Version, t.tap.Shown())
	case taprepo.OutcomeHeld:
		t.j.Log.Sayf("The tap, %s, holds %s at %s already.", t.tap.Shown(), t.path, t.j.Version)
	case taprepo.OutcomeLeft, taprepo.OutcomeShown:
	}
	return nil
}

// show says what pushing the file would change in the tap, pushing nothing.
func (t *teller) show(ctx context.Context) error {
	diff, outcome, err := t.clone.Diff(ctx, t.change())
	if err != nil {
		return err
	}
	switch outcome {
	case taprepo.OutcomeShown:
		t.j.Log.Sayf("Would push %s at %s to the tap, %s, changing:", t.path, t.j.Version, t.tap.Shown())
		for line := range strings.Lines(diff) {
			t.j.Log.Say("    " + strings.TrimRight(line, "\n"))
		}
	case taprepo.OutcomeHeld:
		t.j.Log.Sayf("The tap, %s, holds %s at %s already, so there's nothing to push.", t.tap.Shown(), t.path, t.j.Version)
	case taprepo.OutcomeLeft, taprepo.OutcomePushed:
	}
	return nil
}

// isInterrupt reports whether err is the run's context ending.
func isInterrupt(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
