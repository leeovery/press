package devid

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/format"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/notary"
	"github.com/leeovery/press/internal/runner"
)

// notaryRounds is how many waits on Apple press makes before it leaves Apple
// to answer: about an hour of them.
const notaryRounds = 4

// Notarise sends what ships to Apple's notary service in one submission,
// signed in with the App Store Connect key and never the keychain, then
// waits on Apple's answer in rounds, and records the submission Apple
// accepted. Still in progress after the rounds, it's waiting, exit 4; a
// refusal says Apple's log.
func Notarise(ctx context.Context, j *job.Job) error {
	if !j.Project.NeedsNotarising() {
		return failure.Fail("nothing to notarise: .press.toml ships no Mac app or binary", "")
	}
	tool := notaryTool(j)
	if err := tool.Readable(); err != nil {
		return err
	}
	zip, err := submission(ctx, j)
	if err != nil {
		return err
	}
	j.Log.Say("Sending it to Apple's notary service…")
	id, err := tool.Submit(ctx, zip)
	if err != nil {
		return err
	}
	status, err := awaitApple(ctx, j, tool, id)
	if err != nil {
		return err
	}
	if status != notary.StatusAccepted {
		return refused(ctx, j, tool, id, status)
	}
	state, err := j.Work.Load()
	if err != nil {
		return err
	}
	state.Notarised = id
	return j.Work.Save(state)
}

// notaryTool is notarytool signed in with the account's App Store Connect
// key, its failures saying how this Mac puts the key right.
func notaryTool(j *job.Job) notary.Tool {
	return notary.Tool{R: j.Runner, Key: j.Account.ASC, Fix: j.Machine.Fixes.AppStoreConnect, Now: j.Now}
}

// submitted is a copy of what's built that Apple notarises: from, copied to
// to, and what press calls it.
type submitted struct {
	from, to, what string
}

// submission copies what Apple notarises into the work folder's submit
// folder, and zips it, giving the zip: each shipped app; each embedded app,
// as it was zipped into the tree, as its copy inside the binaries is never
// stapled; and each Mac binary, in a folder named for its target.
func submission(ctx context.Context, j *job.Job) (string, error) {
	w, p := j.Work, j.Project
	var copies []submitted
	for _, app := range p.Shipped() {
		copies = append(copies, submitted{filepath.Join(w.Apps, app.Path), filepath.Join(w.Submit, app.Path), app.Path})
	}
	for _, app := range p.Embedded() {
		copies = append(copies, submitted{filepath.Join(w.Embedded, app.Path), filepath.Join(w.Submit, app.Path), app.Path})
	}
	for _, t := range p.DarwinTargets() {
		copies = append(copies, submitted{w.Binary(t, p.Name), filepath.Join(w.Submit, t.Dir(), p.Name), p.Name + " for " + t.String()})
	}
	zip := filepath.Join(w.Root, "notarise.zip")
	if err := fresh(w.Submit, zip); err != nil {
		return "", fmt.Errorf("make the submission: %w", err)
	}
	for _, c := range copies {
		if _, err := runner.Must(ctx, j.Runner, runner.Command{Name: "ditto", Args: []string{c.from, c.to}}, "ditto couldn't copy "+c.what); err != nil {
			return "", err
		}
	}
	return zip, zipWithParent(ctx, j, w.Submit, zip, "ditto couldn't zip the submission")
}

// fresh empties the folder at folder, and removes the file at file, of an
// earlier submission.
func fresh(folder, file string) error {
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// awaitApple waits on Apple's answer to the submission id, in rounds of
// notary.WaitLimit, and is its status once answered. A wait with no answer
// well before its limit failed, as with no network; one still in progress
// after the rounds leaves Apple to answer, saying how to wait again. Run
// again, press sends a new submission.
func awaitApple(ctx context.Context, j *job.Job, tool notary.Tool, id string) (notary.Status, error) {
	again := tool.WaitCommand(id) + " says when Apple has answered; running press again sends a new submission"
	for range notaryRounds {
		j.Log.Sayf("Submission %s: waiting on Apple's answer…", id)
		a, err := tool.Wait(ctx, id)
		if err != nil {
			return "", err
		}
		if a.Status == "" && a.Elapsed < notary.WaitLimit-time.Minute {
			return "", failure.Fail(fmt.Sprintf("notarytool's wait on submission %s failed after %s: %s", id, format.Seconds(a.Elapsed), a.Said), again)
		}
		if status := cmp.Or(a.Status, notary.StatusInProgress); status != notary.StatusInProgress {
			j.Log.Sayf("Submission %s: %s", id, status)
			return status, nil
		}
	}
	j.Log.Sayf("Submission %s: %s", id, notary.StatusInProgress)
	return "", &failure.Error{Kind: failure.KindWaiting, What: "Apple hasn't answered submission " + id + " in about an hour", Fix: again}
}

// refused says Apple's log of the submission id, which Apple refused with
// status, and fails saying so.
func refused(ctx context.Context, j *job.Job, tool notary.Tool, id string, status notary.Status) error {
	log, err := tool.Log(ctx, id)
	if err != nil {
		return err
	}
	j.Log.Say(log)
	return failure.Failf("Apple's notary service refused submission %s (%s), as its log above says", id, status)
}
