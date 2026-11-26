package devid_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/runner"
)

// signedBuild is j's build laid out and signed, as notarising finds it,
// the run's lines said so far forgotten.
func signedBuild(t *testing.T, j *job.Job, said *bytes.Buffer) {
	t.Helper()
	layBuilt(t, j)
	if err := devid.Sign(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	said.Reset()
}

// keyArgs are notarytool's arguments signing in with j's App Store Connect
// key.
func keyArgs(j *job.Job) []string {
	return []string{"--key", j.Account.ASC.Path, "--key-id", fakemac.KeyID, "--issuer", fakemac.Issuer}
}

// waitAgain is the fix that says how to wait on the submission id again,
// and that press run again sends a new submission.
func waitAgain(j *job.Job, id string) string {
	return "xcrun notarytool wait " + id + " " + strings.Join(keyArgs(j), " ") + " says when Apple has answered; running press again sends a new submission"
}

// submissionID is the ID of the one submission Apple was sent.
func submissionID(t *testing.T, m *fakemac.Mac) string {
	t.Helper()
	if len(m.Notary.Submissions) != 1 {
		t.Fatalf("Apple was sent %d submissions, want 1", len(m.Notary.Submissions))
	}
	return m.Notary.Submissions[0].ID
}

func TestNotarise_OneSubmissionSentThenWaitedOn(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)

	err := devid.Notarise(t.Context(), j)

	id := submissionID(t, m)
	if err != nil || mustState(t, j).Notarised != id {
		t.Errorf("Notarise() = %v, recording %q, want %s recorded", err, mustState(t, j).Notarised, id)
	}
	if got := len(argvsOf(m, "xcrun", "notarytool", "submit")) + len(argvsOf(m, "xcrun", "notarytool", "wait")); got != 2 {
		t.Errorf("Notarise() ran %d submits and waits, want one of each", got)
	}
	want := []string{"Sending it to Apple's notary service…", "Submission " + id + ": waiting on Apple's answer…", "Submission " + id + ": Accepted"}
	if got := saidLines(said); !slices.Equal(got, want) {
		t.Errorf("Notarise() said %q, want %q", got, want)
	}
}

func TestNotarise_SignsInWithTheAppStoreConnectKey(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)
	j.Keychain = keychain.New(m, j.Getenv, j.Machine, "")
	from := len(m.Commands())

	if err := devid.Notarise(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	id, zip := submissionID(t, m), filepath.Join(j.Work.Root, "notarise.zip")
	want := [][]string{
		slices.Concat([]string{"xcrun", "notarytool", "submit", zip}, keyArgs(j), []string{"--no-wait", "--output-format", "json"}),
		slices.Concat([]string{"xcrun", "notarytool", "wait", id}, keyArgs(j), []string{"--timeout", "900", "--output-format", "json"}),
	}
	if got := argvsOf(m, "xcrun", "notarytool"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Notarise() ran\n%q\nwant\n%q", got, want)
	}
	for _, c := range m.Commands()[from:] {
		if c.Name == "security" {
			t.Errorf("Notarise() ran %s: nothing unlocks the keychain to notarise", c)
		}
	}
}

func TestNotarise_WaitsInRoundsOf15MinutesFourAtMost(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		m.Notary.Takes = 2 * time.Hour
		j, said := newSigningJob(t, m, kitProject)
		j.Now = time.Now
		signedBuild(t, j, said)
		started := time.Now()

		err := devid.Notarise(t.Context(), j)

		waited, id := time.Since(started), submissionID(t, m)
		e, ok := errors.AsType[*failure.Error](err)
		if !ok || failure.ExitCode(err) != 4 || e.What != "Apple hasn't answered submission "+id+" in about an hour" || e.Fix != waitAgain(j, id) {
			t.Errorf("Notarise() with Apple taking 2 hours = %#v, exiting %d, want it waiting, exit 4, saying how to wait again", err, failure.ExitCode(err))
		}
		if got := len(argvsOf(m, "xcrun", "notarytool", "wait")); got != 4 || waited != time.Hour {
			t.Errorf("Notarise() waited %d times over %v, want 4 waits of 15 minutes", got, waited)
		}
		if mustState(t, j).Notarised != "" {
			t.Errorf("Notarise() still waiting recorded %q, want nothing", mustState(t, j).Notarised)
		}
	})
}

func TestNotarise_AWaitThatRunsItsTimeWaitsAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		m.Notary.Takes = 20 * time.Minute
		j, said := newSigningJob(t, m, kitProject)
		j.Now = time.Now
		signedBuild(t, j, said)

		err := devid.Notarise(t.Context(), j)

		id := submissionID(t, m)
		waiting := "Submission " + id + ": waiting on Apple's answer…"
		want := []string{"Sending it to Apple's notary service…", waiting, waiting, "Submission " + id + ": Accepted"}
		if got := saidLines(said); err != nil || !slices.Equal(got, want) || mustState(t, j).Notarised != id {
			t.Errorf("Notarise() with Apple taking 20 minutes = %v, saying %q, want %q and %s recorded", err, got, want, id)
		}
	})
}

func TestNotarise_AWaitFailingEarlyStops(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)
	m.On(fakemac.Argv("xcrun", "notarytool", "wait"), fakemac.Gives(runner.Result{Code: 1, Stderr: "Error: no network"}))

	err := devid.Notarise(t.Context(), j)

	id := submissionID(t, m)
	e, ok := errors.AsType[*failure.Error](err)
	if !ok || failure.ExitCode(err) != 1 || e.What != "notarytool's wait on submission "+id+" failed after 0 seconds: Error: no network" || e.Fix != waitAgain(j, id) {
		t.Errorf("Notarise() with a wait failing at once = %#v", err)
	}
	if got := len(argvsOf(m, "xcrun", "notarytool", "wait")); got != 1 {
		t.Errorf("Notarise() waited %d times, want 1", got)
	}
}

func TestNotarise_ARefusalShowsApplesLog(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	j.Dev = true
	signedBuild(t, j, said)
	j.Dev = false

	err := devid.Notarise(t.Context(), j)

	id := submissionID(t, m)
	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "Apple's notary service refused submission "+id+" (Invalid), as its log above says" {
		t.Errorf("Notarise() of what --dev signed = %v", err)
	}
	if want := slices.Concat([]string{"xcrun", "notarytool", "log", id}, keyArgs(j)); !slices.EqualFunc(argvsOf(m, "xcrun", "notarytool", "log"), [][]string{want}, slices.Equal) {
		t.Errorf("Notarise() asked for Apple's log as %q, want %q", argvsOf(m, "xcrun", "notarytool", "log"), want)
	}
	if !strings.Contains(said.String(), `"message": "The signature does not include a secure timestamp."`) {
		t.Errorf("Notarise() said\n%s\nwant Apple's log", said)
	}
	if mustState(t, j).Notarised != "" {
		t.Errorf("Notarise() refused recorded %q, want nothing", mustState(t, j).Notarised)
	}
}

func TestNotarise_NoSubmissionID(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)
	m.On(fakemac.Argv("xcrun", "notarytool", "submit"), fakemac.Gives(runner.Result{Code: 1, Stderr: "Error: HTTP status code: 500."}))

	err := devid.Notarise(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "notarytool gave no submission id: Error: HTTP status code: 500." ||
		e.Fix != "xcrun notarytool history "+strings.Join(keyArgs(j), " ")+" shows what Apple has" {
		t.Errorf("Notarise() given no submission id = %#v", err)
	}
	if got := argvsOf(m, "xcrun", "notarytool", "wait"); len(got) != 0 {
		t.Errorf("Notarise() with no submission waited on %q", got)
	}
}

func TestNotarise_SigningAgainForgetsTheNotarisation(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)
	if err := devid.Notarise(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	err := devid.Sign(t.Context(), j)

	if got := mustState(t, j).Notarised; err != nil || got != "" {
		t.Errorf("Sign() after notarising = %v, leaving %q notarised, want it forgotten", err, got)
	}
}

func TestNotarise_AnEmbeddedAppIsNotarisedUnstapled(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, switchboardProject)
	layBuilt(t, j)
	app := j.Project.Embedded()[0]
	built := filepath.Join(j.Work.Embedded, app.Path)
	if err := devid.Embed(t.Context(), j, app, built); err != nil {
		t.Fatal(err)
	}
	if err := devid.Sign(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	notarised := devid.Notarise(t.Context(), j)
	stapled := devid.Staple(t.Context(), j)

	copied := []string{"ditto", built, filepath.Join(j.Work.Submit, "Switchboard.app")}
	if notarised != nil || !slices.ContainsFunc(m.Argvs("ditto"), func(argv []string) bool { return slices.Equal(argv, copied) }) {
		t.Errorf("Notarise() = %v, copying %q, want the embedded app sent as it was zipped in", notarised, m.Argvs("ditto"))
	}
	if got := argvsOf(m, "xcrun", "stapler"); stapled != nil || len(got) != 0 {
		t.Errorf("Staple() = %v, running %q, want nothing stapled", stapled, got)
	}
}

func TestNotarise_LinuxBinariesAreNeverSignedOrSent(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, mintProject)
	signedBuild(t, j, said)

	err := devid.Notarise(t.Context(), j)

	var signed []string
	for _, argv := range signArgvs(m, 0) {
		signed = append(signed, filepath.Base(filepath.Dir(argv[len(argv)-1])))
	}
	entries, readErr := os.ReadDir(j.Work.Submit)
	var sent []string
	for _, e := range entries {
		sent = append(sent, e.Name())
	}
	slices.Sort(signed)
	want := []string{"darwin_amd64", "darwin_arm64"}
	if err != nil || readErr != nil || !slices.Equal(signed, want) || !slices.Equal(sent, want) {
		t.Errorf("Sign() then Notarise() = %v, signing %q and sending %q, want %q alone", err, signed, sent, want)
	}
}

func TestNotarise_AnUnreadableKeySaysHowToFixIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)
	if err := os.Remove(j.Account.ASC.Path); err != nil {
		t.Fatal(err)
	}
	from := len(m.Commands())

	err := devid.Notarise(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || !errors.Is(err, fs.ErrNotExist) || e.What != "there's no App Store Connect key to read at "+j.Account.ASC.Path || e.Fix != ascFix {
		t.Errorf("Notarise() with no key = %#v", err)
	}
	if ran := m.Commands()[from:]; len(ran) != 0 {
		t.Errorf("Notarise() with no key ran %v, want nothing", ran)
	}
}

func TestNotarise_NothingForAMacSaysSo(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, `schema = 2
name = "tool"

[binary]
kind = "other"
identifier = "com.example.tool"
targets = ["linux/amd64"]
build = "make {out}"
version = "tool {version}"

[package]
name = "tool_{version}_{os}_{arch}.tar.gz"
`)

	err := devid.Notarise(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "nothing to notarise: .press.toml ships no Mac app or binary" || len(m.Commands()) != 0 {
		t.Errorf("Notarise() of a project with nothing for a Mac = %v", err)
	}
}
