package appstore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/leeovery/press/internal/asc"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/format"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/xcode"
)

// How long press waits on Apple's processing of a build, and between each
// asking of how it stands.
const (
	processWait  = 30 * time.Minute
	processPause = 30 * time.Second
)

// Upload is the testflight block: it uploads the kept build of j's release
// to App Store Connect, for TestFlight, then waits on Apple's processing of
// it. Where what's kept
// doesn't fit a schema 2 release's tag, rebuild builds the tag again in a
// worktree first; a schema 1 release's is refused, as it's archived from a
// checkout of its tag. A build Apple has already is waited on, never sent
// again. Upload holds no work folder: rebuild takes it.
func Upload(ctx context.Context, j *job.Job, rebuild job.StepFunc) error {
	why, err := Fits(ctx, j)
	if err != nil {
		return err
	}
	if why != "" {
		built, err := buildAgain(ctx, j, why, rebuild)
		if err != nil {
			return err
		}
		if !built {
			sayUnbuilt(j)
			return nil
		}
	}
	u, err := newUpload(ctx, j)
	if err != nil {
		return err
	}
	if err := u.sendOnce(ctx); err != nil {
		return err
	}
	if j.DryRun {
		sayWouldWait(j)
		return nil
	}
	return u.wait(ctx)
}

// buildAgain builds j's release again with rebuild where what's kept
// doesn't fit it, as why says, and reports whether it built it: a dry run
// says it would, and builds nothing. Only a schema 2 release whose tag is
// made, and whose process has a build workflow, can be built again here.
func buildAgain(ctx context.Context, j *job.Job, why string, rebuild job.StepFunc) (bool, error) {
	if err := ensureRebuildable(ctx, j, why); err != nil {
		return false, err
	}
	if j.DryRun {
		j.Log.Sayf("Nothing kept fits %s, as %s: press would build %s again in a worktree, then upload it.", j.Tag, why, j.Tag)
		return false, nil
	}
	j.Log.Sayf("Nothing kept fits %s, as %s: building %s again in a worktree.", j.Tag, why, j.Tag)
	if err := rebuild(ctx, j); err != nil {
		return false, err
	}
	again, err := Fits(ctx, j)
	if err != nil {
		return false, err
	}
	if again != "" {
		return false, failure.Fail(fmt.Sprintf("what press built again of %s doesn't fit it either, as %s", j.Tag, again), j.TagMoved())
	}
	return true, nil
}

// ensureRebuildable refuses building j's release again, as why says what's
// kept doesn't fit it, where it can't be: its tag isn't made, it's a schema
// 1 App Store project's, archived from the checkout, or its process has no
// build workflow.
func ensureRebuildable(ctx context.Context, j *job.Job, why string) error {
	tagged, err := j.Tagged(ctx)
	switch {
	case err != nil:
		return err
	case !tagged:
		return failure.Fail("nothing kept to upload, as "+why, j.Builds(j.Version)+" builds it")
	case j.Project.BuildInCheckout:
		return failure.Fail(
			fmt.Sprintf("nothing kept fits %s, as %s: a schema 1 App Store project is archived from the checkout", j.Tag, why),
			fmt.Sprintf("check out %s, then %s builds it and %s uploads it", j.Tag, j.Builds(j.Version), j.Said(j.Version)),
		)
	}
	_, err = j.BuildWorkflow()
	return err
}

// sayUnbuilt says, for a dry run, what testflight would send once it's
// built the release again, and that it would wait on it.
func sayUnbuilt(j *job.Job) {
	archive := archivePath(j.Work.Kept(j.Version), j.Project)
	j.Log.Sayf("Would upload %s %s once it's built, from %s, to App Store Connect, with xcodebuild -exportArchive and these ExportOptions: %s", j.Project.Name, j.Version, archive, uploadOptions(j))
	sayWouldWait(j)
}

// sayWouldWait says, for a dry run, that testflight would wait on Apple's
// processing.
func sayWouldWait(j *job.Job) {
	j.Log.Sayf("Would wait up to %s on Apple's processing of it.", format.Minutes(processWait))
}

// uploadOptions are the ExportOptions that upload j's release.
func uploadOptions(j *job.Job) xcode.Options {
	return xcode.Options{Team: j.Account.Team, InternalOnly: internalOnly(j.Project), Destination: xcode.DestinationUpload}
}

// upload is an upload of a kept archive: the job, the archive and what it
// says it holds, and the build it is in App Store Connect.
type upload struct {
	j       *job.Job
	c       *asc.Client
	archive string
	info    xcode.Info
	build   asc.Build
	// what is the build, as press says it; renumber how to archive the
	// release again, under a new build number, for Apple to take.
	what, renumber string
	// follow names the uploads App Store Connect lists that the wait
	// follows, as the decision to send the build or not names them.
	follow follow
}

// newUpload is the upload of the archive j's release keeps: its app found
// in App Store Connect by its bundle ID, on the platform of the SDK it's
// built with.
func newUpload(ctx context.Context, j *job.Job) (*upload, error) {
	archive := archivePath(j.Work.Kept(j.Version), j.Project)
	info, err := xcode.ReadInfo(ctx, j.Runner, archive)
	if err != nil {
		return nil, err
	}
	platform, err := platformOf(ctx, j, archive, info.App)
	if err != nil {
		return nil, err
	}
	app, err := appID(ctx, j, info.App.BundleID)
	if err != nil {
		return nil, err
	}
	renumber, err := renumbering(ctx, j)
	if err != nil {
		return nil, err
	}
	return &upload{
		j: j, c: client(j), archive: archive, info: info,
		build:    asc.Build{App: app, Short: info.App.Version, Number: info.App.Build, Platform: platform},
		what:     fmt.Sprintf("%s %s, build %s", j.Project.Name, info.App.Version, info.App.Build),
		renumber: renumber,
	}, nil
}

// platformOf is the platform App Store Connect files the archived app
// under, by the SDK Xcode built it with; refused for one it files none
// under.
func platformOf(ctx context.Context, j *job.Job, archive string, app xcode.App) (asc.Platform, error) {
	path, err := appIn(archive, app)
	if err != nil {
		return "", err
	}
	sdk, err := xcode.Platform(ctx, j.Runner, path)
	if err != nil {
		return "", err
	}
	platform, found := asc.PlatformOf(sdk)
	if !found {
		return "", failure.Fail(
			fmt.Sprintf("%s's app is built with the SDK %s, which App Store Connect files no builds under", filepath.Base(archive), cmp.Or(sdk, "none")),
			"press uploads apps built with iphoneos, macosx, appletvos or xros",
		)
	}
	return platform, nil
}

// renumbering is how to archive j's release again under a new build number,
// as each build is numbered by when it began, then upload it: a release
// tagged built again from its tag, a schema 1 one from a checkout of it.
func renumbering(ctx context.Context, j *job.Job) (string, error) {
	tagged, err := j.Tagged(ctx)
	switch {
	case err != nil:
		return "", err
	case !tagged:
		return j.Builds(j.Version) + " archives it again under a new build number, then " + j.Said(j.Version) + " sends it", nil
	case j.Project.BuildInCheckout:
		return fmt.Sprintf("check out %s, then %s archives it again under a new build number and %s sends it", j.Tag, j.Builds(j.Version), j.Said(j.Version)), nil
	}
	return fmt.Sprintf("%s archives it again under a new build number, then %s sends it", j.Builds(j.Version, j.Tag), j.Said(j.Version)), nil
}

// sendOnce sends the archive unless Apple has its build, deciding by the
// uploads App Store Connect lists of it first. Where App Store Connect
// doesn't answer, nothing is sent.
func (u *upload) sendOnce(ctx context.Context) error {
	uploads, err := u.c.Uploads(ctx, u.build)
	if errors.Is(err, asc.ErrUnanswered) {
		return &failure.Error{
			What: fmt.Sprintf("press can't tell whether App Store Connect has %s already, so it sends nothing: %v", u.what, err),
			Fix:  "run " + u.j.Said(u.j.Version) + " again; it asks App Store Connect before sending",
			Err:  err,
		}
	}
	if err != nil {
		return err
	}
	send, err := u.decide(uploads)
	if err != nil || !send {
		return err
	}
	return u.send(ctx)
}

// decide reports, by uploads, those App Store Connect lists of the build,
// whether press sends it, and names the one set of uploads the wait follows
// on each path. It's exact on the four states Apple documents an upload in,
// and fails safe on any other:
//
//   - any COMPLETE or PROCESSING: Apple has the binary, so press sends
//     nothing, and the wait follows that upload alone, the one Leading
//     picks;
//   - else any in a state Apple doesn't document: press refuses, sending
//     nothing, as it can't tell whether Apple has it;
//   - else only FAILED: Apple refused the build number, so press refuses,
//     with Apple's errors;
//   - else none, or AWAITING_UPLOAD, with or without FAILED: Apple doesn't
//     have the binary, so press sends it, unless Xcode recorded sending it
//     in the archive. Either way the wait follows the uploads listed since,
//     and those listed now whose state has changed since.
func (u *upload) decide(uploads []asc.Upload) (bool, error) {
	if lead, _ := asc.Leading(uploads); lead.State.Received() {
		u.j.Log.Sayf("App Store Connect has %s already (%s), so press waits on Apple's processing of it, and doesn't upload it again.", u.what, lead.State)
		u.follow = only(lead)
		return false, nil
	}
	if i := slices.IndexFunc(uploads, func(up asc.Upload) bool { return !up.State.Documented() }); i >= 0 {
		return false, u.unknown(uploads[i].State)
	}
	lead, listed := asc.Leading(uploads)
	if listed && lead.State == asc.UploadStateFailed {
		return false, u.refused(lead, progress{upload: lead.State})
	}
	if at, recorded := u.info.UploadedAt(u.build.Number); recorded {
		u.j.Log.Sayf("%s went up to App Store Connect at %s, so press waits on Apple's processing of it, and doesn't upload it again.", u.what, at)
		u.follow = follow{
			follows: changedSince(uploads),
			missing: "Apple lists no upload of the send Xcode recorded yet",
			unfound: fmt.Sprintf("if App Store Connect still lists no upload of build %s, %s", u.build.Number, u.renumber),
		}
		return false, nil
	}
	if listed {
		u.j.Log.Sayf("An upload of %s was started and never finished, so Apple doesn't have it: press sends it again.", u.what)
	}
	u.follow = follow{follows: changedSince(uploads), missing: "Apple lists no upload of this send yet"}
	return true, nil
}

// follow names the uploads of a build the wait follows, and how it says it
// found none of them.
type follow struct {
	// follows reports whether the wait follows an upload App Store Connect
	// lists.
	follows func(asc.Upload) bool
	// missing is what the wait says where it finds none of them; unfound,
	// where it's set, how to put right an upload it never found.
	missing, unfound string
}

// only follows up alone, by its ID.
func only(up asc.Upload) follow {
	return follow{
		follows: func(listed asc.Upload) bool { return listed.ID == up.ID },
		missing: "Apple no longer lists the upload it had",
	}
}

// changedSince reports whether an upload App Store Connect lists has
// changed since it listed before: it isn't among them, or is in another
// state, as Apple's record of a send moves on.
func changedSince(before []asc.Upload) func(asc.Upload) bool {
	states := make(map[string]asc.UploadState, len(before))
	for _, up := range before {
		states[up.ID] = up.State
	}
	return func(up asc.Upload) bool {
		state, listed := states[up.ID]
		return !listed || state != up.State
	}
}

// of are the uploads of uploads f follows.
func (f follow) of(uploads []asc.Upload) []asc.Upload {
	return slices.DeleteFunc(slices.Clone(uploads), func(up asc.Upload) bool { return !f.follows(up) })
}

// unknown refuses the build where App Store Connect lists an upload of it
// in state, which Apple doesn't document, so press can't tell whether Apple
// has it.
func (u *upload) unknown(state asc.UploadState) error {
	return failure.Fail(
		fmt.Sprintf("press doesn't know App Store Connect's state %s for %s, so it sends nothing", state, u.what),
		fmt.Sprintf("see build %s of %s in App Store Connect, under the app's TestFlight; where Apple doesn't have it, %s", u.build.Number, u.build.Short, u.renumber),
	)
}

// send uploads the archive, exporting it with destination upload; a dry run
// says it would.
func (u *upload) send(ctx context.Context) error {
	j := u.j
	if j.DryRun {
		j.Log.Sayf("Would upload %s, from %s, to App Store Connect's app %s, %s, with xcodebuild -exportArchive and these ExportOptions: %s", u.what, u.archive, u.build.App, u.info.App.BundleID, uploadOptions(j))
		return nil
	}
	folder, err := os.MkdirTemp(j.Temp, "press-upload-")
	if err != nil {
		return fmt.Errorf("make a folder for the upload: %w", err)
	}
	defer func() { _ = os.RemoveAll(folder) }()
	options := filepath.Join(folder, "ExportOptions-upload.plist")
	if err := os.WriteFile(options, uploadOptions(j).Plist(), 0o600); err != nil {
		return fmt.Errorf("write the ExportOptions: %w", err)
	}
	j.Log.Sayf("Uploading %s to App Store Connect…", u.what)
	err = xcodebuild(j, j.Repo.Root).Export(ctx, xcode.ExportArgs{
		Archive: u.archive, Options: options, Out: filepath.Join(folder, "out"), Key: j.Account.ASC,
		Why:    "uploading " + u.what + " failed",
		Fix:    j.Said(j.Version) + ", run again, finishes it",
		Reused: "Apple has build " + u.build.Number + " of " + u.build.Short + " already: " + u.renumber,
	})
	if err != nil {
		return err
	}
	j.Log.Sayf("Uploaded %s", u.what)
	return nil
}

// wait asks App Store Connect how Apple's processing of the build stands,
// every 30 seconds, until it's processed, refused, or 30 minutes have gone
// by the job's clock. A question App Store Connect doesn't answer is asked
// again: only the end of the wait gives up on it.
func (u *upload) wait(ctx context.Context) error {
	j := u.j
	j.Log.Sayf("Waiting on App Store Connect's processing of %s, up to %s…", u.what, format.Minutes(processWait))
	deadline := j.Now().Add(processWait)
	var w watch
	for {
		p, err := u.stands(ctx)
		switch {
		case errors.Is(err, asc.ErrUnanswered):
			w.unread = err
		case err != nil:
			return err
		default:
			if said := p.String(); said != "" && said != w.seen.String() {
				j.Log.Say("  " + said)
			}
			w.heard(p)
		}
		if w.seen.processed() {
			j.Log.Sayf("App Store Connect has processed %s: it's on TestFlight.", u.what)
			return nil
		}
		if !j.Now().Before(deadline) {
			return u.stillProcessing(w)
		}
		if err := pause(ctx, processPause); err != nil {
			return err
		}
	}
}

// watch is what the wait has read: the last answer's progress, whether any
// question was answered, and whether any answer listed an upload it
// follows; and its last question unread, where App Store Connect didn't
// answer it.
type watch struct {
	seen            progress
	answered, found bool
	unread          error
}

// heard notes p, an answer read.
func (w *watch) heard(p progress) {
	w.seen, w.unread, w.answered = p, nil, true
	w.found = w.found || p.upload != ""
}

// stillProcessing is the wait run out, where w left it.
func (u *upload) stillProcessing(w watch) error {
	fix := u.j.Said(u.j.Version) + " again reads what App Store Connect lists then"
	if !w.found && u.follow.unfound != "" {
		fix += "; " + u.follow.unfound
	}
	return failure.Waitingf(fix, "%s", u.unfinished(w))
}

// unfinished is how the wait stood as it ran out: App Store Connect
// answering none of it; else the last state read, where it's none of the
// uploads followed or one press doesn't know, and the last question unread,
// where App Store Connect didn't answer it.
func (u *upload) unfinished(w watch) string {
	if !w.answered {
		return fmt.Sprintf("App Store Connect didn't answer press's questions on its processing of %s in %s: %v", u.what, format.Minutes(processWait), w.unread)
	}
	what := fmt.Sprintf("App Store Connect hasn't finished processing %s after %s", u.what, format.Minutes(processWait))
	switch {
	case w.seen.upload == "":
		what += ": " + u.follow.missing
	case !w.seen.upload.Documented():
		what += fmt.Sprintf(": its upload's state is %s, which press doesn't know", w.seen.upload)
	}
	if w.unread != nil {
		what += ", and its last answer was none: " + w.unread.Error()
	}
	return what
}

// progress is how Apple's processing of a build stands: its upload's state,
// then, once that's complete, its build's; neither while App Store Connect
// lists no upload of it.
type progress struct {
	upload asc.UploadState
	build  asc.ProcessingState
}

// String is the state press says: the build's, once it's listed, else the
// upload's.
func (p progress) String() string {
	if p.build != "" {
		return string(p.build)
	}
	return string(p.upload)
}

// processed reports whether Apple has processed the build: it's on
// TestFlight.
func (p progress) processed() bool { return p.build == asc.ProcessingStateValid }

// stands is where Apple's processing of the build stands: the leading
// upload's state, of those the wait follows, until it's complete, then the
// build's, which ends VALID. A refusal fails, saying Apple's errors; a
// state press doesn't know is waited on.
func (u *upload) stands(ctx context.Context) (progress, error) {
	uploads, err := u.c.Uploads(ctx, u.build)
	if err != nil {
		return progress{}, err
	}
	up, listed := asc.Leading(u.follow.of(uploads))
	if !listed {
		return progress{}, nil
	}
	p := progress{upload: up.State}
	if up.State == asc.UploadStateFailed {
		return p, u.refused(up, p)
	}
	if up.State != asc.UploadStateComplete {
		return p, nil
	}
	if p.build, err = u.c.Processing(ctx, u.build); err != nil {
		return p, err
	}
	if p.build.Refused() {
		return p, u.refused(up, p)
	}
	return p, nil
}

// refused says each error and warning Apple's checks of the upload found,
// and is App Store Connect's verdict on it, where p stands: Apple has
// refused the build number, so the release is archived again under a new
// one.
func (u *upload) refused(up asc.Upload, p progress) error {
	for _, kind := range []struct {
		name   string
		issues []asc.Issue
	}{{"error", up.Errors}, {"warning", up.Warnings}} {
		for _, i := range kind.issues {
			u.j.Log.Sayf("  %s ITMS-%s: %s", kind.name, i.Code, i.Description)
		}
	}
	if len(up.Errors) == 0 {
		return failure.Fail(fmt.Sprintf("App Store Connect refused %s (%s) once it was uploaded, and its answer gives no reason", u.what, p), failure.JoinFixes("Apple's email to the team says why", u.renumber))
	}
	return failure.Fail(fmt.Sprintf("App Store Connect refused %s (%s) once it was uploaded, as Apple's errors above say", u.what, p), u.renumber)
}

// pause waits d, or until ctx ends.
func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("wait on App Store Connect's processing: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}
