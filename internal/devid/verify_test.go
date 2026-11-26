package devid_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
)

// shippable is j's build laid out, signed, notarised and stapled, as verify
// finds it, the run's lines said so far forgotten.
func shippable(t *testing.T, j *job.Job, said *bytes.Buffer) {
	t.Helper()
	signedBuild(t, j, said)
	for _, step := range []job.StepFunc{devid.Notarise, devid.Staple} {
		if err := step(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
	said.Reset()
}

func TestVerify_ChecksWhatsBuiltAsItShips(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	shippable(t, j, said)
	checks := &binaryChecks{}

	err := devid.Verify(t.Context(), j, checks.check)

	targets := j.Project.Binary.Targets
	wantAsked := []string{j.Work.Binary(targets[0], "kit") + " darwin/arm64", j.Work.Binary(targets[1], "kit") + " darwin/amd64"}
	if err != nil || !slices.Equal(checks.asked, wantAsked) {
		t.Errorf("Verify() = %v, checking the versions of %q, want %q", err, checks.asked, wantAsked)
	}
	if got := len(m.Argvs("spctl")); got != 1 {
		t.Errorf("Verify() asked Gatekeeper %d times, want once, of the app", got)
	}
	if got, want := saidLines(said), []string{"Verified kit.app", "Verified kit for darwin/arm64", "Verified kit for darwin/amd64"}; !slices.Equal(got, want) {
		t.Errorf("Verify() said %q, want %q", got, want)
	}
}

func TestVerify_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// make makes j's build as verify finds it, on m.
		make func(t *testing.T, m *fakemac.Mac, j *job.Job, said *bytes.Buffer)
		want func(j *job.Job) string
	}{
		{
			name: "an app with no ticket stapled",
			make: func(t *testing.T, _ *fakemac.Mac, j *job.Job, said *bytes.Buffer) {
				signedBuild(t, j, said)
				if err := devid.Notarise(t.Context(), j); err != nil {
					t.Fatal(err)
				}
			},
			want: func(j *job.Job) string {
				app := filepath.Join(j.Work.Apps, "kit.app")
				return app + " has no valid ticket stapled: Processing: " + app + "\n" + app + " does not have a ticket stapled to it."
			},
		},
		{
			name: "an app of another version",
			make: func(t *testing.T, _ *fakemac.Mac, j *job.Job, said *bytes.Buffer) {
				shippable(t, j, said)
				j.Version = "1.2.4"
			},
			want: func(j *job.Job) string {
				return filepath.Join(j.Work.Apps, "kit.app") + "'s CFBundleShortVersionString is 1.2.3, not 1.2.4: an app carries its version without a pre-release suffix"
			},
		},
		{
			name: "a binary signed for --dev",
			make: func(t *testing.T, m *fakemac.Mac, j *job.Job, said *bytes.Buffer) {
				shippable(t, j, said)
				bin := j.Work.Binary(j.Project.Binary.Targets[0], "kit")
				if res := m.Run(t.Context(), runCommand("codesign", "--force", "--options", "runtime", "--timestamp=none", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, "--identifier", "com.example.kit.cli", bin)); !res.OK() {
					t.Fatal(res)
				}
			},
			want: func(j *job.Job) string {
				return j.Work.Binary(j.Project.Binary.Targets[0], "kit") + " isn't signed as .press.toml says: no secure timestamp"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, said := newSigningJob(t, m, kitProject)
			tt.make(t, m, j, said)

			err := devid.Verify(t.Context(), j, (&binaryChecks{}).check)

			e, ok := errors.AsType[*failure.Error](err)
			if want := tt.want(j); !ok || e.What != want {
				t.Errorf("Verify() of %s = %v, want %q", tt.name, err, want)
			}
		})
	}
}

func TestVerify_ABinarysFailingVersionCheckFailsIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	shippable(t, j, said)
	wrong := failure.Fail("kit reports kit version 1.2.2, not kit version 1.2.3", "")

	err := devid.Verify(t.Context(), j, func(context.Context, *job.Job, string, config.Target) error { return wrong })

	if !errors.Is(err, wrong) {
		t.Errorf("Verify() with a version check failing = %v, want %v", err, wrong)
	}
}

func TestVerify_LinuxBinariesHaveTheirVersionCheckedAlone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, mintProject)
	signedBuild(t, j, said)
	checks := &binaryChecks{}
	from := len(m.Commands())

	err := devid.Verify(t.Context(), j, checks.check)

	var verified []string
	for _, c := range m.Commands()[from:] {
		if c.Name == "codesign" && c.Args[0] == "--verify" {
			verified = append(verified, filepath.Base(filepath.Dir(c.Args[len(c.Args)-1])))
		}
	}
	var asked []string
	for _, a := range checks.asked {
		asked = append(asked, a[strings.LastIndex(a, " ")+1:])
	}
	if err != nil || !slices.Equal(verified, []string{"darwin_arm64", "darwin_amd64"}) || !slices.Equal(asked, []string{"darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"}) {
		t.Errorf("Verify() = %v, verifying the signatures in %q and the versions of %q, want the Macs' signatures and every version", err, verified, asked)
	}
}

func TestVerify_WhatWasntBuiltIsRefused(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, mintProject)
	signedBuild(t, j, said)
	linux := j.Work.Binary(j.Project.Binary.Targets[3], "mint")
	if err := os.Remove(linux); err != nil {
		t.Fatal(err)
	}
	checks := &binaryChecks{}

	err := devid.Verify(t.Context(), j, checks.check)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != linux+" wasn't built" || len(checks.asked) != 0 {
		t.Errorf("Verify() with %s missing = %v, checking %q, want it refused before anything's checked", linux, err, checks.asked)
	}
}

func TestVerify_DevNeedsNoTimestampTicketOrGatekeeper(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	j.Dev = true
	signedBuild(t, j, said)

	err := devid.Verify(t.Context(), j, (&binaryChecks{}).check)

	if err != nil {
		t.Errorf("Verify() --dev of what --dev signed = %v", err)
	}
	for _, argv := range m.Argvs("") {
		if argv[0] == "spctl" || argv[0] == "xattr" || slices.Equal(argv[:2], []string{"xcrun", "stapler"}) {
			t.Errorf("Verify() --dev ran %q", argv)
		}
	}
}

func TestVerifyArchive_ChecksEachPartUnpacked(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	shippable(t, j, said)
	a := j.Project.Archives(j.Version)[0]
	unpacked := j.Work.Unpacked
	for from, to := range map[string]string{filepath.Join(j.Work.Apps, "kit.app"): "kit.app", j.Work.Binary(*a.Binary, "kit"): "kit"} {
		if res := m.Run(t.Context(), runCommand("ditto", from, filepath.Join(unpacked, to))); !res.OK() {
			t.Fatal(res)
		}
	}
	checks := &binaryChecks{}
	from := len(m.Commands())

	err := devid.VerifyArchive(t.Context(), j, unpacked, a, checks.check)

	if want := []string{filepath.Join(unpacked, "kit") + " darwin/arm64"}; err != nil || !slices.Equal(checks.asked, want) {
		t.Errorf("VerifyArchive() = %v, checking the versions of %q, want %q", err, checks.asked, want)
	}
	var judged []string
	for _, c := range m.Commands()[from:] {
		switch {
		case c.Name == "xcrun" && c.Args[0] == "stapler":
			judged = append(judged, strings.Join(c.Args, " "))
		case c.Name == "spctl":
			judged = append(judged, "spctl of a copy of "+filepath.Base(c.Args[len(c.Args)-1]))
		}
	}
	if want := []string{"stapler validate " + filepath.Join(unpacked, "kit.app"), "spctl of a copy of kit.app"}; !slices.Equal(judged, want) {
		t.Errorf("VerifyArchive() ran %q, want the unpacked app's ticket validated, then a copy judged", judged)
	}
	if said.Len() != 0 {
		t.Errorf("VerifyArchive() said %q, want nothing: the package step says what it packaged", said)
	}
}

func TestVerifyArchive_ChecksAsAReleaseWhateverDev(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, mintProject)
	j.Dev = true
	signedBuild(t, j, said)
	a := j.Project.Archives(j.Version)[0]
	unpacked := j.Work.Unpacked
	if res := m.Run(t.Context(), runCommand("ditto", j.Work.Binary(*a.Binary, "mint"), filepath.Join(unpacked, "mint"))); !res.OK() {
		t.Fatal(res)
	}

	err := devid.VerifyArchive(t.Context(), j, unpacked, a, (&binaryChecks{}).check)

	e, ok := errors.AsType[*failure.Error](err)
	if want := filepath.Join(unpacked, "mint") + " isn't signed as .press.toml says: no secure timestamp"; !ok || e.What != want {
		t.Errorf("VerifyArchive() of what --dev signed, under --dev = %v, want %q", err, want)
	}
}
