package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/format"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/shell"
	"github.com/leeovery/press/internal/tap"
	"github.com/leeovery/press/internal/version"
)

// How long press waits on GitHub while telling the tap, and how often it
// asks.
const (
	// latestAsks and latestPause are how often press asks GitHub for the
	// latest release under mint, which has only just made it.
	latestAsks  = 5
	latestPause = 3 * time.Second
	// findWait and findPause are how long press looks for the run its
	// dispatch started, and how often.
	findWait  = time.Minute
	findPause = 2 * time.Second
	// tapWait is how long press watches the run, from the dispatch, every
	// watchPause; unreadWait how long gh may fail to read it.
	tapWait    = 15 * time.Minute
	watchPause = 10 * time.Second
	unreadWait = time.Minute
	// logAsks and logPause are how often press asks for a failed run's
	// log, which GitHub may not have ready as the run ends.
	logAsks  = 3
	logPause = 3 * time.Second
)

// Told is a release as the tap is told of it: the commit its tap file is
// made from, the sum of each of its archives, by name, and the folder that
// keeps the dispatch's body, beside the release.
type Told struct {
	Commit string
	Sum    func(archive string) (string, error)
	Dir    string
}

// Kept is the release kept in kept as the tap is told of it: the commit it
// was built from, and its archives' own sums.
func Kept(kept string) (Told, error) {
	commit, err := keptCommit(kept)
	return Told{Commit: commit, Sum: keptSum(kept), Dir: kept}, err
}

// Tell tells the tap of the release r, where the project ships a formula or
// cask and the version isn't a pre-release. It makes the file the tap is to
// hold, from r's commit, writes the dispatch's body in r's folder as
// tap.json, and, where the tag is the latest release, sends it and watches
// the run it starts. A dry run says what it would send, and writes and
// sends nothing.
func Tell(ctx context.Context, j *job.Job, r Told) error {
	out := j.Project.Outputs.Tap()
	if out == nil {
		return nil
	}
	if version.Prerelease(j.Version) {
		j.Log.Sayf("%s is a pre-release, so the tap isn't told: it stays on the latest release.", j.Version)
		return nil
	}
	if j.DryRun {
		r.Sum = orMissing(r.Sum)
		t, err := newTeller(ctx, j, *out, r)
		if err != nil {
			return err
		}
		t.sayWhatItWouldSend()
		return nil
	}
	t, err := newTeller(ctx, j, *out, r)
	if err != nil {
		return uploadedUntold(j, err)
	}
	return t.tell(ctx)
}

// uploadedUntold is err, met once the release is uploaded and before
// anything is sent the tap: it says so, and that press upload, run again,
// finishes the release. An interrupt stays one.
func uploadedUntold(j *job.Job, err error) error {
	if isInterrupt(err) {
		return interruptedUntold(j, err)
	}
	again := uploadAgain(j)
	kind, fix := failure.KindFailed, again
	if e, ok := errors.AsType[*failure.Error](err); ok {
		kind = e.Kind
		if e.Fix != "" {
			fix = e.Fix + "; then " + again
		}
	}
	return &failure.Error{Kind: kind, What: err.Error() + "; the release is uploaded", Fix: fix, Err: err}
}

// interruptedUntold is err, an interrupt once the release is uploaded and
// before the dispatch went: it stays one, saying the tap wasn't told.
func interruptedUntold(j *job.Job, err error) error {
	if e, ok := errors.AsType[*failure.Error](err); ok && e.Kind == failure.KindInterrupted {
		return err
	}
	return &failure.Error{
		Kind: failure.KindInterrupted,
		What: "interrupted before the tap was told; the release is uploaded",
		Fix:  uploadAgain(j),
		Err:  err,
	}
}

// untoldIfInterrupted is err, said as interruptedUntold says it where it's
// an interrupt.
func untoldIfInterrupted(j *job.Job, err error) error {
	if isInterrupt(err) {
		return interruptedUntold(j, err)
	}
	return err
}

// uploadAgain is the fix that finishes the release of j.
func uploadAgain(j *job.Job) string { return "run press upload " + j.Version + " again" }

// teller tells the tap of one release.
type teller struct {
	j       *job.Job
	gh      github.Client
	to      config.Tap
	file    string
	payload tap.Payload
	// body is the dispatch's body, kept beside the release.
	body string
}

// newTeller makes the file the tap is to hold for out, from the release r,
// and the payload that carries it.
func newTeller(ctx context.Context, j *job.Job, out config.TapOutput, r Told) (*teller, error) {
	to, err := j.Account.TapFor(out)
	if err != nil {
		return nil, err
	}
	values, err := valuesOf(j.Project, j.Version, r.Sum)
	if err != nil {
		return nil, err
	}
	f := tapFile{out: out, repo: to.Repo, commit: r.Commit}
	content, err := f.make(ctx, j, values)
	if err != nil {
		return nil, err
	}
	return &teller{
		j:    j,
		gh:   githubOf(j),
		to:   to,
		file: f.path(),
		payload: tap.Payload{
			Tool: out.Token, Kind: out.Kind, Version: j.Version, Content: content, Dispatch: tap.NewDispatch(),
		},
		body: filepath.Join(r.Dir, "tap.json"),
	}, nil
}

// keptCommit is the commit the release kept in kept was built from.
func keptCommit(kept string) (string, error) {
	data, err := os.ReadFile(filepath.Join(kept, "commit"))
	if err != nil {
		return "", fmt.Errorf("read the commit kept with the release: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

func (t *teller) sayWhatItWouldSend() {
	t.j.Log.Sayf("Would send %s %s for %s, if %s is the latest release, reading:", t.to.Repo, t.file, t.j.Version, t.j.Tag)
	for line := range strings.Lines(t.payload.Content) {
		t.j.Log.Say("    " + strings.TrimRight(line, "\n"))
	}
}

// tell writes the dispatch's body, then, where the tag is the latest
// release, sends it and watches its run to its end.
func (t *teller) tell(ctx context.Context) error {
	sent, before, err := t.send(ctx)
	if err != nil || !sent {
		return err
	}
	if err := t.follow(ctx, before, t.j.Now()); err != nil {
		return t.interruptedAfterSending(err)
	}
	return nil
}

// send writes the dispatch's body and, where the tag is the latest release,
// sends it, giving the newest run before it. An interrupt says the tap
// wasn't told, or that the dispatch may have gone.
func (t *teller) send(ctx context.Context) (sent bool, before int64, err error) {
	if err := t.writeBody(); err != nil {
		return false, 0, uploadedUntold(t.j, err)
	}
	latest, err := t.isLatest(ctx)
	if err != nil || !latest {
		return false, 0, untoldIfInterrupted(t.j, err)
	}
	runs, err := t.gh.Runs(ctx, t.to.Repo, t.to.Workflow)
	if err != nil {
		return false, 0, untoldIfInterrupted(t.j, t.failed(err))
	}
	if err := t.gh.Dispatch(ctx, t.to.Repo, t.body); err != nil {
		return false, 0, t.dispatchFailed(err)
	}
	return true, newest(runs), nil
}

// follow finds the run the dispatch sent at sent started, newer than
// before, and watches it to its end.
func (t *teller) follow(ctx context.Context, before int64, sent time.Time) error {
	id, err := t.find(ctx, before, sent)
	if err != nil {
		return err
	}
	t.j.Log.Sayf("Sent %s %s for %s; its run is %s", t.to.Repo, t.file, t.j.Version, t.url(id))
	return t.watch(ctx, id, sent)
}

// writeBody writes the dispatch's body beside the release, whole or not at
// all, so it can be sent again by hand: in a folder of its own where
// nothing of the release is kept on this Mac.
func (t *teller) writeBody() error {
	data, err := t.payload.JSON(t.to.Event)
	if err != nil {
		return fmt.Errorf("make the tap's dispatch: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(t.body), 0o700); err != nil {
		return fmt.Errorf("write the tap's dispatch: %w", err)
	}
	partial := t.body + ".partial"
	if err := os.WriteFile(partial, data, 0o644); err != nil {
		return fmt.Errorf("write the tap's dispatch: %w", err)
	}
	if err := os.Rename(partial, t.body); err != nil {
		return fmt.Errorf("write the tap's dispatch: %w", err)
	}
	return nil
}

// isLatest reports whether the tag is the latest release, which alone moves
// the tap. Under mint it's the release just made, so an older one named is
// asked again, then fails; a newer one, or by hand any other, is said, and
// the tap left.
func (t *teller) isLatest(ctx context.Context) (bool, error) {
	asks := 1
	if t.j.UnderMint {
		asks = latestAsks
	}
	var latest string
	var err error
	for ask := range asks {
		if ask > 0 {
			if err := t.pause(ctx, latestPause, "the latest release"); err != nil {
				return false, err
			}
		}
		latest, err = t.gh.Latest(ctx)
		if ctx.Err() != nil {
			return false, interrupted(ctx, "the latest release")
		}
		if latest == t.j.Tag || t.newer(latest) {
			break
		}
	}
	switch {
	case latest == t.j.Tag:
		return true, nil
	case err != nil:
		return false, failure.Fail(err.Error()+", so the tap wasn't told; the release is uploaded", t.sendFix("send it"))
	case latest == "":
		return false, failure.Fail("GitHub names no latest release, so the tap wasn't told; the release is uploaded", t.sendFix("send it"))
	case t.newer(latest):
		t.j.Log.Sayf("%s isn't the latest release: %s, newer, is, so the tap isn't told, and stays on it.", t.j.Tag, latest)
		return false, nil
	case t.j.UnderMint:
		return false, failure.Fail(
			fmt.Sprintf("GitHub names %s the latest release, not %s, just made, so the tap wasn't told; the release is uploaded", latest, t.j.Tag),
			t.sendFix("once GitHub names "+t.j.Tag+" the latest, send it"),
		)
	}
	t.j.Log.Sayf("%s isn't the latest release, %s is, so the tap isn't told.", t.j.Tag, latest)
	return false, nil
}

// newer reports whether tag, tagged as the release is, is of a later
// version than the release's.
func (t *teller) newer(tag string) bool {
	prefix := strings.TrimSuffix(t.j.Tag, t.j.Version)
	v, tagged := strings.CutPrefix(tag, prefix)
	return tagged && version.Newer(v, t.j.Version)
}

// find finds the run the dispatch started, newer than before and titled as
// the payload's, within findWait of sent.
func (t *teller) find(ctx context.Context, before int64, sent time.Time) (int64, error) {
	title := t.payload.RunTitle()
	for {
		runs, err := t.gh.Runs(ctx, t.to.Repo, t.to.Workflow)
		if ctx.Err() != nil {
			return 0, interrupted(ctx, "its run")
		}
		if id, found := oldestTitled(runs, title, before); found {
			return id, nil
		}
		if t.since(sent) >= findWait && err != nil {
			return 0, t.failed(err)
		}
		if t.since(sent) >= findWait {
			return 0, t.failed(fmt.Errorf("%s started no %s run titled %q within %s of being sent %s", t.to.Repo, t.to.Workflow, title, format.Seconds(findWait), t.j.Version))
		}
		if err := t.pause(ctx, findPause, "its run"); err != nil {
			return 0, err
		}
	}
}

// newest is the newest run's ID among runs, 0 for none.
func newest(runs []github.Run) int64 {
	var id int64
	for _, r := range runs {
		id = max(id, r.ID)
	}
	return id
}

// oldestTitled is the oldest run newer than before titled title.
func oldestTitled(runs []github.Run, title string, before int64) (int64, bool) {
	var id int64
	for _, r := range runs {
		if r.ID > before && r.Title == title && (id == 0 || r.ID < id) {
			id = r.ID
		}
	}
	return id, id != 0
}

// watch watches run id until it ends, or until tapWait from sent has gone.
// A run gh can't read for unreadWait fails.
func (t *teller) watch(ctx context.Context, id int64, sent time.Time) error {
	var unreadSince time.Time
	for {
		state, err := t.gh.RunState(ctx, t.to.Repo, id)
		switch {
		case ctx.Err() != nil:
			return interrupted(ctx, "its run")
		case err == nil && state.Completed():
			return t.ended(ctx, id, state)
		case err == nil:
			unreadSince = time.Time{}
		case unreadSince.IsZero():
			unreadSince = t.j.Now()
		case t.since(unreadSince) >= unreadWait:
			return t.failed(fmt.Errorf("%w, at %s", err, t.url(id)))
		}
		if t.since(sent) >= tapWait && !unreadSince.IsZero() {
			return t.failed(fmt.Errorf("gh can't read %s's run, at %s, which may still end and move the tap", t.to.Repo, t.url(id)))
		}
		if t.since(sent) >= tapWait {
			return t.stillGoing(id)
		}
		if err := t.pause(ctx, watchPause, "its run"); err != nil {
			return err
		}
	}
}

// stillGoing is the run id not ended within tapWait: a wait run out, which
// exits 4.
func (t *teller) stillGoing(id int64) error {
	return failure.Waitingf(
		fmt.Sprintf("gh run watch %d -R %s follows it; should it fail, send it again: %s", id, t.to.Repo, t.resend()),
		"%s's run is still going after %s, at %s; the release is uploaded, and the tap moves once the run ends", t.to.Repo, format.Minutes(tapWait), t.url(id),
	)
}

// ended says how run id ended: the tap on the version, or a later release
// having moved it on already; any other end fails.
func (t *teller) ended(ctx context.Context, id int64, state github.RunState) error {
	if state.Succeeded() {
		t.j.Log.Sayf("The tap is on %s: %s", t.j.Version, t.url(id))
		return nil
	}
	log, err := t.failedLog(ctx, id)
	if err != nil {
		return err
	}
	if newer, found := supersededBy(log, t.file, t.j.Version); found {
		t.j.Log.Sayf("The tap's %s holds %s, newer than %s: a later release superseded this one, so the tap stays on %s: %s", t.file, newer, t.j.Version, newer, t.url(id))
		return nil
	}
	return t.failed(fmt.Errorf("%s's run failed (%s), at %s", t.to.Repo, state.Conclusion, t.url(id)))
}

// failedLog is what run id's failed steps said, asked up to logAsks times,
// logPause apart, while gh fails or GitHub hasn't the log yet: "" where it
// never has.
func (t *teller) failedLog(ctx context.Context, id int64) (string, error) {
	for ask := range logAsks {
		if ask > 0 {
			if err := t.pause(ctx, logPause, "its run's log"); err != nil {
				return "", err
			}
		}
		log, err := t.gh.FailedLog(ctx, t.to.Repo, id)
		if ctx.Err() != nil {
			return "", interrupted(ctx, "its run's log")
		}
		if err == nil && strings.TrimSpace(log) != "" {
			return log, nil
		}
	}
	return "", nil
}

// refusedAsOlder is scripts/write-formula's refusal of a version older than
// the one the tap's file holds.
var refusedAsOlder = regexp.MustCompile(`(\S+) holds (\S+), newer than (\S+): the tap never goes back a version`)

// supersededBy is the version file holds where the run's log refuses
// version as older than it.
func supersededBy(log, file, version string) (string, bool) {
	for _, m := range refusedAsOlder.FindAllStringSubmatch(log, -1) {
		if m[1] == file && m[3] == version {
			return m[2], true
		}
	}
	return "", false
}

// failed is err, a failure to tell the tap once the release is uploaded,
// saying so, and how to send the dispatch again. An interrupt stays one.
func (t *teller) failed(err error) error {
	if isInterrupt(err) {
		return err
	}
	return &failure.Error{Kind: failure.KindFailed, What: err.Error() + "; the release is uploaded", Fix: t.sendFix("send it again"), Err: err}
}

// dispatchFailed is err, sending the dispatch. Interrupted, it may have
// gone or not, so it stays an interrupt that says to look before sending
// it again.
func (t *teller) dispatchFailed(err error) error {
	if !isInterrupt(err) {
		return t.failed(err)
	}
	return &failure.Error{
		Kind: failure.KindInterrupted,
		What: fmt.Sprintf("interrupted sending %s the dispatch, which may or may not have gone; the release is uploaded", t.to.Repo),
		Fix:  t.lookFix(),
		Err:  err,
	}
}

// interruptedAfterSending is err, met once the dispatch went: an interrupt
// stays one, saying the run may yet move the tap.
func (t *teller) interruptedAfterSending(err error) error {
	if !isInterrupt(err) {
		return err
	}
	return &failure.Error{
		Kind: failure.KindInterrupted,
		What: fmt.Sprintf("interrupted once %s was sent the dispatch, whose run may yet move the tap; the release is uploaded", t.to.Repo),
		Fix:  t.lookFix(),
		Err:  err,
	}
}

// lookFix is the fix for a dispatch that may have gone: look for its run,
// and send it where there's none.
func (t *teller) lookFix() string {
	return fmt.Sprintf("look for a run titled %q in %s's runs (gh run list -R %s --workflow %s), and if there's none, send it: %s",
		t.payload.RunTitle(), t.to.Repo, t.to.Repo, t.to.Workflow, t.resend())
}

// isInterrupt reports whether err is the run's context ending.
func isInterrupt(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// sendFix is a fix that sends the dispatch by hand, said as how.
func (t *teller) sendFix(how string) string { return how + ": " + t.resend() }

// resend is the command that sends the dispatch kept beside the release.
func (t *teller) resend() string {
	return shell.Join([]string{"gh", "api", "repos/" + t.to.Repo + "/dispatches", "--method", "POST", "--input", t.body})
}

// since is how long it's been since then, by the job's clock.
func (t *teller) since(then time.Time) time.Duration { return t.j.Now().Sub(then) }

// url is run id's page.
func (t *teller) url(id int64) string {
	return fmt.Sprintf("https://github.com/%s/actions/runs/%d", t.to.Repo, id)
}

// pause waits d, or until ctx ends, waiting on what.
func (t *teller) pause(ctx context.Context, d time.Duration, what string) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return interrupted(ctx, what)
	case <-timer.C:
		return nil
	}
}

// interrupted is ctx's end, met waiting on what.
func interrupted(ctx context.Context, what string) error {
	return fmt.Errorf("wait on %s: %w", what, ctx.Err())
}
