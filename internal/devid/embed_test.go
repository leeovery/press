package devid_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
)

func TestEmbed_ASignedAppIsZippedIntoTheTree(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := newSigningJob(t, m, switchboardProject)
	app := j.Project.Embedded()[0]
	built := filepath.Join(j.Work.Embedded, app.Path)
	layApp(t, built, app, j.Version)
	if err := os.MkdirAll(j.Work.Tree, 0o755); err != nil {
		t.Fatal(err)
	}
	zip := filepath.Join(j.Work.Tree, "internal", "notify", "app", "Switchboard.app.zip")

	err := devid.Embed(t.Context(), j, app, built)

	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}
	signs := signArgvs(m, 0)
	wantSign := []string{"codesign", "--force", "--options", "runtime", "--timestamp", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, built}
	wantZip := []string{"ditto", "-c", "-k", "--norsrc", "--noextattr", "--noqtn", "--noacl", "--keepParent", built, zip}
	commands := m.Argvs("")
	signedAt := slices.IndexFunc(commands, func(argv []string) bool { return slices.Equal(argv, wantSign) })
	zippedAt := slices.IndexFunc(commands, func(argv []string) bool { return slices.Equal(argv, wantZip) })
	if len(signs) != 1 || signedAt < 0 || zippedAt < signedAt {
		t.Errorf("Embed() ran\n%q\nwant it signed for a release, %q, then zipped, %q", commands, wantSign, wantZip)
	}
	unzipped := filepath.Join(t.TempDir(), "unzipped")
	if res := m.Run(t.Context(), runCommand("ditto", "-x", "-k", zip, unzipped)); !res.OK() {
		t.Fatalf("ditto -x of the zip = %+v", res)
	}
	if res := m.Run(t.Context(), runCommand("codesign", "--verify", "--strict", "--deep", filepath.Join(unzipped, "Switchboard.app"))); !res.OK() {
		t.Errorf("the app the zip holds doesn't verify: %+v", res)
	}
	if said.Len() != 0 {
		t.Errorf("Embed() said %q, want nothing: the build says what it built", said)
	}
}

func TestEmbed_RefusesAZipThatWouldBeWrittenThroughALink(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, switchboardProject)
	app := j.Project.Embedded()[0]
	app.Embed = "internal/notify/app/Switchboard.app.zip"
	built := filepath.Join(j.Work.Embedded, app.Path)
	layApp(t, built, app, j.Version)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(j.Work.Tree, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(j.Work.Tree, "internal/notify")); err != nil {
		t.Fatal(err)
	}

	err := devid.Embed(t.Context(), j, app, built)

	const (
		wantWhat = "the worktree holds internal/notify as a link, which zipping into internal/notify/app/Switchboard.app.zip would write through"
		wantFix  = "make internal/notify a folder in the repository, not a link"
	)
	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != wantWhat || e.Fix != wantFix {
		t.Errorf("Embed() = %v, want %q, fix %q", err, wantWhat, wantFix)
	}
	if len(signArgvs(m, 0)) == 0 || len(m.Argvs("ditto")) != 0 {
		t.Errorf("Embed() refused, having signed %q and zipped %q, want the app signed and nothing zipped", signArgvs(m, 0), m.Argvs("ditto"))
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("Embed() wrote %v out of the tree, %v", entries, err)
	}
}
