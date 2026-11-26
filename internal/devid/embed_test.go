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

func TestEmbed_RefusesAZipThatWouldBeWrittenOutOfTheTree(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// embed is the app's embed path; link, where it isn't "", a folder
		// the tree holds as a link to a folder out of it.
		embed, link string
		wantWhat    string
		wantFix     string
		wantSigned  bool
	}{
		{
			name: "a path up out of the tree, as schema 1 reads it", embed: "../elsewhere/Switchboard.app.zip",
			wantWhat: ".press.toml embeds Switchboard.app at ../elsewhere/Switchboard.app.zip, which isn't a path in the repository",
			wantFix:  "embed it at a path in the repository, with no .. in it",
		},
		{
			name: "a folder the tree holds as a link", embed: "internal/notify/app/Switchboard.app.zip", link: "internal/notify",
			wantWhat:   "the worktree holds internal/notify as a link, which zipping into internal/notify/app/Switchboard.app.zip would write through",
			wantFix:    "make internal/notify a folder in the repository, not a link",
			wantSigned: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newSigningJob(t, m, switchboardProject)
			app := j.Project.Embedded()[0]
			app.Embed = tt.embed
			built := filepath.Join(j.Work.Embedded, app.Path)
			layApp(t, built, app, j.Version)
			outside := t.TempDir()
			if err := os.MkdirAll(filepath.Join(j.Work.Tree, filepath.Dir(tt.link)), 0o755); err != nil {
				t.Fatal(err)
			}
			if tt.link != "" {
				if err := os.Symlink(outside, filepath.Join(j.Work.Tree, tt.link)); err != nil {
					t.Fatal(err)
				}
			}

			err := devid.Embed(t.Context(), j, app, built)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.What != tt.wantWhat || e.Fix != tt.wantFix {
				t.Errorf("Embed() = %v, want %q, fix %q", err, tt.wantWhat, tt.wantFix)
			}
			if signed := len(signArgvs(m, 0)) > 0; signed != tt.wantSigned || len(m.Argvs("ditto")) != 0 {
				t.Errorf("Embed() refused, having signed %v and zipped %q, want signed %v and nothing zipped", signed, m.Argvs("ditto"), tt.wantSigned)
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Errorf("Embed() wrote %v out of the tree, %v", entries, err)
			}
		})
	}
}
