package devid_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// switchboard builds a notifications app, zipped into the tree before its
// binary builds.
const switchboard = `schema = 2
name = "switchboard"

[[app]]
path = "Switchboard.app"
identifier = "com.example.switchboard.notify"
build = ["scripts/notify-app {dir} {version}"]
embed = "internal/notify/app/Switchboard.app.zip"

[binary]
kind = "go"
identifier = "com.example.switchboard"
targets = ["darwin/arm64"]
build = 'go build -ldflags "-X main.version={version}" -o {out} ./cmd/switchboard'
version = "{version}"

[package]
name = "switchboard_{version}_{os}_{arch}.tar.gz"
`

// switchboardMac is a Mac whose scripts/notify-app lays out
// Switchboard.app.
func switchboardMac(t *testing.T) *fakemac.Mac {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Register("scripts/notify-app", func(_ runner.Command, words []string) error {
		return fakemac.WriteApp(filepath.Join(words[1], "Switchboard.app"), fakemac.App{Identifier: "com.example.switchboard.notify", Version: "1.2.3"})
	})
	return m
}

// zipping is an embed that zips the app into the tree where .press.toml
// says, as Embed does, its signing aside.
func zipping(_ context.Context, j *job.Job, app config.App, built string) error {
	into := filepath.Join(j.Work.Tree, app.Embed)
	if err := os.MkdirAll(filepath.Dir(into), 0o755); err != nil {
		return err
	}
	return os.WriteFile(into, []byte("a zip of "+built), 0o644)
}

// exampleApp is Example.app as .press.toml names it, at 1.2.3.
var exampleApp = fakemac.App{Identifier: "com.example.app", Version: "1.2.3"}

func TestBuild_RunsEachAppsCommandsInTheWorktreeWithItsTemplatesQuoted(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bundling(m, exampleApp)
	m.Builds.Register("app/finish", func(_ runner.Command, words []string) error {
		return os.WriteFile(filepath.Join(words[2], "scratch"), nil, 0o644)
	})
	text := strings.Replace(example, `build = ["app/bundle {dir} {version}"]`, `build = ["app/bundle {dir} {version}", "app/finish {out} {temp} {team}"]`, 1)
	j, said := buildable(t, m, text)
	j.Version = "1.2.3-check"

	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	out := filepath.Join(j.Work.Apps, "Example.app")
	want := []string{
		"app/bundle " + shell.Quote(j.Work.Apps) + " 1.2.3-check",
		"app/finish " + shell.Quote(out) + " " + shell.Quote(j.Work.Temp) + " ABCDE12345",
	}
	if got := scripts(m); !slices.Equal(got, want) {
		t.Errorf("Build ran %q, want %q", got, want)
	}
	for _, c := range commands(m, "sh") {
		if c.Dir != j.Work.Tree || !slices.Equal(c.Env, []string{"GOFLAGS=", "GOWORK=off"}) || !c.Stream {
			t.Errorf("%s ran in %s with %q, streamed %v, want the worktree %s, Go's settings cleared, streamed", c, c.Dir, c.Env, c.Stream, j.Work.Tree)
		}
	}
	entries, err := os.ReadDir(j.Work.Temp)
	var leftInTemp []string
	for _, e := range entries {
		leftInTemp = append(leftInTemp, e.Name())
	}
	if err != nil || len(leftInTemp) != 0 {
		t.Errorf("{temp} holds %q after the build, want it emptied", leftInTemp)
	}
	if got, want := said.String(), "Building example 1.2.3-check from "+fakemac.Commit+"\nBuilt Example.app\n"; got != want {
		t.Errorf("Build said %q, want %q", got, want)
	}
}

func TestBuild_AnAppsVersionHasNoPrereleaseSuffix(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bundling(m, fakemac.App{Identifier: "com.example.app", Version: "1.2.3-check"})
	j, _ := buildable(t, m, example)
	j.Version = "1.2.3-check"

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, filepath.Join(j.Work.Apps, "Example.app")+"'s CFBundleShortVersionString is 1.2.3-check, not 1.2.3: an app carries its version without a pre-release suffix", "")
}

func TestBuild_ABundlesIdentifierMustBeTheConfigs(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bundling(m, fakemac.App{Identifier: "com.example.other", Version: "1.2.3"})
	j, _ := buildable(t, m, example)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, filepath.Join(j.Work.Apps, "Example.app")+"'s Info.plist names it com.example.other, not com.example.app, as .press.toml says", "")
}

func TestBuild_AnAppsBuildThatLeavesNoAppFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Register("app/bundle", func(runner.Command, []string) error { return nil })
	j, _ := buildable(t, m, example)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, "Example.app's build left no app at "+filepath.Join(j.Work.Apps, "Example.app"), "the build writes the app at {out}, or as Example.app in {dir}")
}

func TestBuild_AFailedAppCommandSaysWhichAndWhatItSaid(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.On(fakemac.Argv("sh"), fakemac.Gives(runner.Result{Code: 1, Stderr: "app/bundle: no such file"}))
	j, _ := buildable(t, m, example)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, "Example.app's build failed, at `app/bundle {dir} {version}`: app/bundle: no such file", "")
}

func TestBuild_HandsAnEmbeddedAppToEmbed(t *testing.T) {
	t.Parallel()
	m := switchboardMac(t)
	j, said := buildable(t, m, switchboard)
	type handed struct {
		app, built string
		bundle     bool
		builds     int
	}
	var got []handed
	embed := func(_ context.Context, _ *job.Job, app config.App, built string) error {
		_, err := os.Stat(filepath.Join(built, "Contents", "Info.plist"))
		got = append(got, handed{app: app.Path, built: built, bundle: err == nil, builds: len(m.Argvs("sh"))})
		return nil
	}

	if err := devid.Build(t.Context(), j, embed); err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	want := []handed{{app: "Switchboard.app", built: filepath.Join(j.Work.Embedded, "Switchboard.app"), bundle: true, builds: 1}}
	if !slices.Equal(got, want) {
		t.Errorf("Build handed embed %+v, want the app built among the embedded apps, before the binary's build: %+v", got, want)
	}
	if !strings.Contains(said.String(), "Built Switchboard.app, signed, into internal/notify/app/Switchboard.app.zip\n") {
		t.Errorf("Build said %q, want it to say the app was built, signed, into the tree", said.String())
	}
}

func TestBuild_AFailedEmbeddingFailsTheBuild(t *testing.T) {
	t.Parallel()
	m := switchboardMac(t)
	j, _ := buildable(t, m, switchboard)
	unsigned := errors.New("codesign couldn't sign Switchboard.app")
	refusal := func(context.Context, *job.Job, config.App, string) error { return unsigned }

	if err := devid.Build(t.Context(), j, refusal); !errors.Is(err, unsigned) {
		t.Errorf("Build() error = %v, want embed's, %v", err, unsigned)
	}
	for _, argv := range m.Argvs("sh") {
		if strings.Contains(strings.Join(argv, " "), "go build") {
			t.Errorf("Build() ran %q after the embedding failed, want the binary never built", argv)
		}
	}
}

func TestBuild_AnEmbeddedAppZippedWhereGitIgnoresItLeavesTheBuildUnmodified(t *testing.T) {
	t.Parallel()
	m := switchboardMac(t)
	m.Repo.Ignore("internal/notify/app/Switchboard.app.zip")
	j, _ := buildable(t, m, switchboard)

	if err := devid.Build(t.Context(), j, zipping); err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	built, err := fakemac.ReadBuilt(j.Work.Binary(config.Target{OS: "darwin", Arch: "arm64"}, "switchboard"))
	if err != nil {
		t.Fatal(err)
	}
	if built.Go["vcs.modified"] != "false" {
		t.Errorf("switchboard was stamped vcs.modified=%s beside the zip git ignores, want false", built.Go["vcs.modified"])
	}
}

func TestBuild_AnEmbeddedAppZippedWhereGitDoesntIgnoreItIsAModifiedBuild(t *testing.T) {
	t.Parallel()
	m := switchboardMac(t)
	j, _ := buildable(t, m, switchboard)

	err := devid.Build(t.Context(), j, zipping)

	path := j.Work.Binary(config.Target{OS: "darwin", Arch: "arm64"}, "switchboard")
	refused(t, err,
		path+" was built with changes beside "+fakemac.Commit+": go stamped it vcs.modified=true",
		"the build writes nothing into the worktree that git doesn't ignore: write it to {temp} or {out}, or have git ignore it",
	)
}
