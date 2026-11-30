// Package notary is press's notarytool, signed in with the App Store
// Connect key: --key, --key-id and --issuer, never a keychain profile, so
// nothing unlocks a keychain to notarise. It checks the key signs in, sends
// a submission, waits on Apple's answer and reads Apple's log of it.
package notary

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// WaitLimit is how long one wait on Apple's answer runs, as notarytool's
// own --timeout.
const WaitLimit = 15 * time.Minute

// readLimit is how long a question that only reads, the history or a
// submission's log, may take: past it, there's no network to speak of.
const readLimit = 2 * time.Minute

// Status is where Apple's notary service has a submission. Apple owns the
// words, so one press doesn't name is read as it comes.
type Status string

// The statuses press acts on.
const (
	// StatusInProgress is a submission Apple hasn't answered yet.
	StatusInProgress Status = "In Progress"
	// StatusAccepted is one Apple notarised.
	StatusAccepted Status = "Accepted"
)

// Tool is notarytool, signed in with the App Store Connect key Key.
type Tool struct {
	R   runner.Runner
	Key config.ASCKey
	// Fix is what puts the key right on this Mac, said with a failure to read
	// it or sign in with it.
	Fix string
	// Now is the run's clock, which times a wait: the wall clock where it's
	// nil.
	Now func() time.Time
}

// Args are notarytool's arguments signing in with the key.
func (t Tool) Args() []string {
	return []string{"--key", t.Key.Path, "--key-id", t.Key.KeyID, "--issuer", t.Key.Issuer}
}

// Readable refuses a key press can't read, saying whether it isn't there.
func (t Tool) Readable() error {
	f, err := os.Open(t.Key.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &failure.Error{Kind: failure.KindFailed, What: "there's no App Store Connect key to read at " + t.Key.Path, Fix: t.keyFix(), Err: err}
	case err != nil:
		return &failure.Error{Kind: failure.KindFailed, What: "can't read the App Store Connect key: " + err.Error(), Fix: t.keyFix(), Err: err}
	}
	return f.Close()
}

// keyFix is what puts right a key press can't read: machine.toml's fix,
// else the page setting the key up.
func (t Tool) keyFix() string {
	return cmp.Or(t.Fix, "set the App Store Connect key up as "+failure.Doc("app-store-connect-key.md")+" says")
}

// History asks Apple for the key's submissions, refused where the key
// doesn't sign in.
func (t Tool) History(ctx context.Context) error {
	res, err := runner.Try(ctx, t.R, runner.Command{Name: "xcrun", Args: t.argv("history"), Timeout: readLimit}, "ask Apple's notary service for its history")
	if err != nil {
		return err
	}
	if !res.OK() {
		return failure.Fail(
			fmt.Sprintf("notarytool can't sign in with the App Store Connect key %s (no network fails the same way): %s", t.Key.KeyID, said(res)),
			t.Fix,
		)
	}
	return nil
}

// Submit sends the zip at zip to Apple's notary service without waiting,
// and is the submission's id.
func (t Tool) Submit(ctx context.Context, zip string) (string, error) {
	args := append(t.argv("submit", zip), "--no-wait", "--output-format", "json")
	res, err := runner.Try(ctx, t.R, runner.Command{Name: "xcrun", Args: args}, "send "+zip+" to Apple's notary service")
	if err != nil {
		return "", err
	}
	id := submissionID(res.Stdout)
	if id == "" {
		return "", failure.Fail("notarytool gave no submission id: "+said(res), t.HistoryCommand()+" shows what Apple has")
	}
	return id, nil
}

// submissionID is the id of the submission notarytool's JSON, out, names,
// "" for none.
func submissionID(out string) string {
	var sent struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(out), &sent) != nil {
		return ""
	}
	return sent.ID
}

// Answer is what one wait on Apple came to: Apple's status, "" where
// notarytool gave none; how long it waited; and what notarytool said.
type Answer struct {
	Status  Status
	Elapsed time.Duration
	Said    string
}

// Wait waits on Apple's answer to the submission id, for WaitLimit at most.
func (t Tool) Wait(ctx context.Context, id string) (Answer, error) {
	args := append(t.argv("wait", id), "--timeout", strconv.Itoa(int(WaitLimit.Seconds())), "--output-format", "json")
	started := t.now()
	res, err := runner.Try(ctx, t.R, runner.Command{Name: "xcrun", Args: args, Timeout: WaitLimit + time.Minute}, "wait on Apple's answer to submission "+id)
	if err != nil {
		return Answer{}, err
	}
	return Answer{Status: answeredStatus(res.Stdout), Elapsed: t.now().Sub(started), Said: said(res)}, nil
}

// now is the time by t's clock.
func (t Tool) now() time.Time {
	if t.Now == nil {
		return time.Now()
	}
	return t.Now()
}

// answeredStatus is Apple's status in notarytool's JSON, out, "" where it
// gives none, as a wait that ran out of time prints no JSON.
func answeredStatus(out string) Status {
	var answered struct {
		Status Status `json:"status"`
	}
	if json.Unmarshal([]byte(out), &answered) != nil {
		return ""
	}
	return answered.Status
}

// Log is Apple's log of the submission id, or what notarytool said where it
// couldn't give it.
func (t Tool) Log(ctx context.Context, id string) (string, error) {
	res, err := runner.Try(ctx, t.R, runner.Command{Name: "xcrun", Args: t.argv("log", id), Timeout: readLimit}, "read Apple's log of submission "+id)
	return res.Both(), err
}

// WaitCommand is the command line that waits on the submission id, for the
// person to run.
func (t Tool) WaitCommand(id string) string {
	return shell.Join(append([]string{"xcrun"}, t.argv("wait", id)...))
}

// HistoryCommand is the command line that lists the key's submissions, for
// the person to run.
func (t Tool) HistoryCommand() string {
	return shell.Join(append([]string{"xcrun"}, t.argv("history")...))
}

// argv is xcrun's arguments running notarytool's verb, on subject where
// there's one, signed in with the key.
func (t Tool) argv(verb string, subject ...string) []string {
	return append(append([]string{"notarytool", verb}, subject...), t.Args()...)
}

// said is what res printed, or its code where it printed nothing.
func said(res runner.Result) string {
	return cmp.Or(res.Both(), fmt.Sprintf("notarytool exited %d", res.Code))
}
