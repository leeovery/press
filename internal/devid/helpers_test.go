package devid_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

const (
	// kit builds a go binary for both Macs and a linux, its version
	// stamped.
	kit = `schema = 2
name = "kit"

[binary]
kind = "go"
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64", "linux/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X main.version={version}" -o {out} ./cmd/kit'
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
`
	// example builds an app, laid out by app/bundle.
	example = `schema = 2
name = "example"

[[app]]
path = "Example.app"
identifier = "com.example.app"
build = ["app/bundle {dir} {version}"]

[package]
name = "Example-{version}.zip"
`
)

// buildable is a job on m to build version 1.2.3 of the project text,
// committed at HEAD, from HEAD.
func buildable(t *testing.T, m *fakemac.Mac, text string) (*job.Job, *bytes.Buffer) {
	t.Helper()
	m.Repo.Track(".press.toml", text)
	m.Repo.Track("cmd/kit/main.go", "package main\n")
	return buildableAt(t, m, text, fakemac.Commit)
}

// buildableAt is a job on m to build version 1.2.3 of the project text
// from commit, its worktree made as press makes it before a build, in a
// cache folder whose path has a space, so a template unquoted would split.
func buildableAt(t *testing.T, m *fakemac.Mac, text, commit string) (*job.Job, *bytes.Buffer) {
	t.Helper()
	p, err := config.LoadProject(".press.toml", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	said := &bytes.Buffer{}
	j := &job.Job{
		Project: p,
		Account: config.Account{Team: fakemac.Team, DeveloperID: "Developer ID Application"},
		Repo:    gitrepo.New(m, m.Repo.Root),
		Work:    work.New(filepath.Join(m.Home, "the cache"), p.Name),
		Runner:  m,
		Finder:  m,
		Log:     logs.New(said, time.UTC),
		Getenv:  func(string) string { return "" },
		Zone:    time.UTC,
		Home:    m.Home,
		Temp:    t.TempDir(),
		Version: "1.2.3",
		Tag:     "v1.2.3",
		Commit:  commit,
	}
	for _, dir := range []string{j.Work.Out, j.Work.Dist, j.Work.Temp, j.Work.Embedded} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Repo.WorktreeAdd(t.Context(), j.Work.Tree, j.Commit); err != nil {
		t.Fatal(err)
	}
	return j, said
}

// bundling has the Mac's app/bundle {dir} lay Example.app out in dir as a.
func bundling(m *fakemac.Mac, a fakemac.App) {
	m.Builds.Register("app/bundle", func(_ runner.Command, words []string) error {
		return fakemac.WriteApp(filepath.Join(words[1], "Example.app"), a)
	})
}

// noEmbed is the embed of a build that embeds nothing.
func noEmbed(t *testing.T) devid.EmbedFunc {
	t.Helper()
	return func(_ context.Context, _ *job.Job, app config.App, _ string) error {
		t.Errorf("embed(%s), want nothing embedded", app.Path)
		return nil
	}
}

// refused checks err is press's refusal, saying what and fix.
func refused(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, isFailure := errors.AsType[*failure.Error](err)
	if !isFailure {
		t.Fatalf("error = %v, want press's refusal %q", err, what)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refusal = %q, fix %q\nwant %q, fix %q", e.What, e.Fix, what, fix)
	}
}

// scripts are the build commands run, each sh -c's script.
func scripts(m *fakemac.Mac) []string {
	var out []string
	for _, argv := range m.Argvs("sh") {
		out = append(out, strings.Join(argv[2:], " "))
	}
	return out
}

// commands are the commands of the program name run.
func commands(m *fakemac.Mac, name string) []runner.Command {
	var out []runner.Command
	for _, c := range m.Commands() {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}
