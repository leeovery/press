package devid_test

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
)

func TestCheckNotary_HistorySignsIn(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, kitProject)

	found, err := devid.CheckNotary(t.Context(), j)

	if want := []job.Finding{{Label: "notarytool", Text: "signs in with App Store Connect key KEY1234567"}}; err != nil || !slices.Equal(found, want) {
		t.Errorf("CheckNotary() = %v, %v, want %v", found, err, want)
	}
	want := [][]string{slices.Concat([]string{"xcrun", "notarytool", "history"}, keyArgs(j))}
	if got := m.Argvs(""); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("CheckNotary() ran %q, want %q alone: no keychain is unlocked to notarise", got, want)
	}
}

func TestCheckNotary_AnUnreadableKeySaysHowToFixIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, kitProject)
	if err := os.Remove(j.Account.ASC.Path); err != nil {
		t.Fatal(err)
	}

	_, err := devid.CheckNotary(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || !errors.Is(err, fs.ErrNotExist) || e.What != "there's no App Store Connect key to read at "+j.Account.ASC.Path || e.Fix != ascFix {
		t.Errorf("CheckNotary() with no key = %#v", err)
	}
	if got := m.Argvs(""); len(got) != 0 {
		t.Errorf("CheckNotary() with no key ran %q", got)
	}
}

func TestCheckNotary_AKeyAppleRefusesSaysNoNetworkFailsTheSame(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, kitProject)
	m.Notary.KeyID = "OTHER12345"

	_, err := devid.CheckNotary(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	want := "notarytool can't sign in with the App Store Connect key KEY1234567 (no network fails the same way): Error: HTTP status code: 401. Unable to authenticate. Invalid issuer, key id, or private key."
	if !ok || e.What != want || e.Fix != ascFix {
		t.Errorf("CheckNotary() with a key Apple refuses = %#v, want %q", err, want)
	}
}
