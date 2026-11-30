package devid_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/process"
)

func TestSign_EachAppInsideOutThenEachMacBinary(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, kitProject)
	layBuilt(t, j)

	err := devid.Sign(t.Context(), j)

	app, arm, intel := filepath.Join(j.Work.Apps, "kit.app"), j.Work.Binary(j.Project.Binary.Targets[0], "kit"), j.Work.Binary(j.Project.Binary.Targets[1], "kit")
	flags := []string{"codesign", "--force", "--options", "runtime", "--timestamp", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1}
	want := [][]string{
		append(slices.Clone(flags), app),
		append(slices.Clone(flags), "--identifier", "com.example.kit.cli", arm),
		append(slices.Clone(flags), "--identifier", "com.example.kit.cli", intel),
	}
	if got := signArgvs(m, 0); err != nil || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Sign() = %v, signing\n%q\nwant\n%q", err, got, want)
	}
	if got, want := saidLines(said), []string{"Signed kit.app", "Signed kit for darwin/arm64", "Signed kit for darwin/amd64"}; !slices.Equal(got, want) {
		t.Errorf("Sign() said %q, want %q", got, want)
	}
}

func TestSign_SkipsPartsSignedAsTheConfigSays(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, sitrepProject)
	layBuilt(t, j)
	if err := devid.Sign(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	from := len(m.Commands())
	said.Reset()

	err := devid.Sign(t.Context(), j)

	if got := signArgvs(m, from); err != nil || len(got) != 0 {
		t.Errorf("Sign() again = %v, signing %q, want nothing signed", err, got)
	}
	if got := saidLines(said); !slices.Equal(got, []string{"Already signed SitRep.app"}) {
		t.Errorf("Sign() again said %q", got)
	}
}

func TestSign_KeepsTheNotarisationOnlyWhereNothingIsToBeSigned(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// set changes what's built once signed and notarised, if at all.
		set          func(t *testing.T, j *job.Job)
		wantNotarise string
	}{
		{name: "nothing changed", set: func(*testing.T, *job.Job) {}, wantNotarise: "11111111-2222-3333-4444-000000000001"},
		{name: "a helper app's signature gone", set: func(t *testing.T, j *job.Job) {
			seal := filepath.Join(j.Work.Apps, "SitRep.app", "Contents", "Helpers", "SitRepNotices.app", "Contents", "_CodeSignature")
			if err := os.RemoveAll(seal); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newSigningJob(t, m, sitrepProject)
			layBuilt(t, j)
			if err := devid.Sign(t.Context(), j); err != nil {
				t.Fatal(err)
			}
			state := mustState(t, j)
			state.Notarised = "11111111-2222-3333-4444-000000000001"
			if err := j.Work.Save(state); err != nil {
				t.Fatal(err)
			}
			tt.set(t, j)

			if err := devid.Sign(t.Context(), j); err != nil {
				t.Fatalf("Sign() again error = %v", err)
			}

			if got := mustState(t, j).Notarised; got != tt.wantNotarise {
				t.Errorf("Sign() again, %s, left notarised %q, want %q", tt.name, got, tt.wantNotarise)
			}
		})
	}
}

func TestSign_ADevSignatureIsSignedAgainForARelease(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	layBuilt(t, j)
	j.Dev = true
	if err := devid.Sign(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	from := len(m.Commands())
	j.Dev = false

	err := devid.Sign(t.Context(), j)

	var stamps []string
	for _, argv := range signArgvs(m, from) {
		stamps = append(stamps, argv[4])
	}
	if want := []string{"--timestamp", "--timestamp", "--timestamp"}; err != nil || !slices.Equal(stamps, want) {
		t.Errorf("Sign() for a release after --dev = %v, signing with %q, want each part signed again with %q", err, stamps, want)
	}
}

func TestSign_AnInsidePartSignedAgainSignsItsAppAgain(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	layBuilt(t, j)
	if err := devid.Sign(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(j.Work.Apps, "SitRep.app")
	notices := filepath.Join(app, "Contents", "Helpers", "SitRepNotices.app")
	if err := os.RemoveAll(filepath.Join(notices, "Contents", "_CodeSignature")); err != nil {
		t.Fatal(err)
	}
	from := len(m.Commands())

	err := devid.Sign(t.Context(), j)

	var signed []string
	for _, argv := range signArgvs(m, from) {
		signed = append(signed, argv[len(argv)-1])
	}
	if want := []string{notices, app}; err != nil || !slices.Equal(signed, want) {
		t.Errorf("Sign() with its helper app unsigned = %v, signing %q, want %q", err, signed, want)
	}
}

func TestSign_ABundlesIdentifierMustBeTheConfigs(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	layBuilt(t, j)
	app := filepath.Join(j.Work.Apps, "SitRep.app")
	if err := fakemac.WritePlist(filepath.Join(app, "Contents", "Info.plist"), map[string]any{"CFBundleIdentifier": "com.example.other"}); err != nil {
		t.Fatal(err)
	}

	err := devid.Sign(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	if want := app + "'s Info.plist names it com.example.other, not com.example.sitrep, as .press.toml says"; !ok || e.What != want {
		t.Errorf("Sign() of an app named otherwise = %v, want %q", err, want)
	}
}

func TestSign_AnInsidePartThatIsntThereSaysSo(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	layBuilt(t, j)
	app := filepath.Join(j.Work.Apps, "SitRep.app")
	if err := os.RemoveAll(filepath.Join(app, "Contents", "Resources")); err != nil {
		t.Fatal(err)
	}

	err := devid.Sign(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	if want := app + " holds no Contents/Resources/Plugin/bin/sitrep, which .press.toml signs inside it"; !ok || e.What != want {
		t.Errorf("Sign() of an app missing a part = %v, want %q", err, want)
	}
}

// replaced removes what's at path, then lays out what lay lays there
// instead.
func replaced(t *testing.T, path string, lay func(path string) error) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := lay(path); err != nil {
		t.Fatal(err)
	}
}

func TestSign_WhatWasntBuiltSaysTheProcessBuildsIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, kitProject)
	layBuilt(t, j)
	j.Process = process.Process{Workflows: []process.Workflow{{Name: "prepare", Blocks: []config.Block{
		config.BlockBuild, config.BlockSign, config.BlockNotarise, config.BlockStaple, config.BlockVerify, config.BlockPackage, config.BlockSum, config.BlockKeep,
	}}}}
	app := filepath.Join(j.Work.Apps, "kit.app")
	replaced(t, app, func(string) error { return nil })

	err := devid.Sign(t.Context(), j)

	refused(t, err, app+" wasn't built", "press run prepare <version> builds it")
}

func TestSign_WhatWasntBuiltIsRefusedBeforeAnythingIsSigned(t *testing.T) {
	t.Parallel()
	app := func(j *job.Job) string { return filepath.Join(j.Work.Apps, "kit.app") }
	bin := func(j *job.Job) string { return j.Work.Binary(j.Project.Binary.Targets[1], "kit") }
	tests := []struct {
		name string
		// part is the part of j's build that wasn't built; lay lays out what's
		// at its path instead.
		part func(j *job.Job) string
		lay  func(path string) error
	}{
		{name: "an app that isn't there", part: app, lay: func(string) error { return nil }},
		{name: "an empty app folder", part: app, lay: func(path string) error { return os.Mkdir(path, 0o755) }},
		{name: "a Mac binary that isn't there", part: bin, lay: func(string) error { return nil }},
		{name: "a folder where a Mac binary goes", part: bin, lay: func(path string) error { return os.Mkdir(path, 0o755) }},
		{name: "a link to nothing where a Mac binary goes", part: bin, lay: func(path string) error { return os.Symlink(path+".gone", path) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newSigningJob(t, m, kitProject)
			layBuilt(t, j)
			part := tt.part(j)
			replaced(t, part, tt.lay)
			state := mustState(t, j)
			state.Notarised = "11111111-2222-3333-4444-000000000001"
			if err := j.Work.Save(state); err != nil {
				t.Fatal(err)
			}

			err := devid.Sign(t.Context(), j)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.What != part+" wasn't built" || e.Fix != "press build <version>, then each block on to press keep, builds it" {
				t.Errorf("Sign() with %s = %#v, want %q", tt.name, err, part+" wasn't built")
			}
			if got := signArgvs(m, 0); len(got) != 0 || mustState(t, j).Notarised == "" {
				t.Errorf("Sign() with %s signed %q, leaving %q notarised, want nothing signed or forgotten", tt.name, got, mustState(t, j).Notarised)
			}
		})
	}
}

func TestSign_NothingToSignSaysWhere(t *testing.T) {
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

	err := devid.Sign(t.Context(), j)

	e, ok := errors.AsType[*failure.Error](err)
	if want := "nothing .press.toml signs is in " + j.Work.Out; !ok || e.What != want || len(m.Commands()) != 0 {
		t.Errorf("Sign() of a project with nothing for a Mac = %v, running %d commands, want %q", err, len(m.Commands()), want)
	}
}
