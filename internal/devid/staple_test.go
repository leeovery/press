package devid_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
)

func TestStaple_OnlyAppsThatShip(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)
	if err := devid.Notarise(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	said.Reset()

	err := devid.Staple(t.Context(), j)

	app := filepath.Join(j.Work.Apps, "kit.app")
	want := [][]string{{"xcrun", "stapler", "staple", app}}
	if got := argvsOf(m, "xcrun", "stapler"); err != nil || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Staple() = %v, running %q, want %q", err, got, want)
	}
	if res := m.Run(t.Context(), runCommand("xcrun", "stapler", "validate", app)); !res.OK() {
		t.Errorf("stapler validate of what Staple() stapled = %+v", res)
	}
	if got := saidLines(said); !slices.Equal(got, []string{"Stapled kit.app"}) {
		t.Errorf("Staple() said %q", got)
	}
}

func TestStaple_AnAppAppleHasntNotarisedFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	signedBuild(t, j, said)

	err := devid.Staple(t.Context(), j)

	app := filepath.Join(j.Work.Apps, "kit.app")
	e, ok := errors.AsType[*failure.Error](err)
	want := "stapler couldn't staple Apple's ticket to " + app + ": Processing: " + app + "\nCloudKit query for kit.app failed due to \"Record not found\".\nThe staple and validate action failed! Error 65."
	if !ok || e.What != want {
		t.Errorf("Staple() of an app Apple hasn't notarised = %v, want %q", err, want)
	}
}
