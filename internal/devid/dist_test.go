package devid_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/work"
)

// The projects package, sum and keep are tested on: kit, a binary for each
// Mac chip with an app beside it in an archive a target, summed into one
// file; spaceman, an app alone in a zip, each archive summed apart.
const (
	distKit = `schema = 2
name = "kit"

[[app]]
path = "Kit.app"
identifier = "com.example.kit"
build = ["make app"]

[binary]
kind = "go"
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -o {out} ./cmd/kit"
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"
`
	distSpaceman = `schema = 2
name = "spaceman"

[[app]]
path = "Spaceman.app"
identifier = "com.example.spaceman"
build = ["app/build {out}"]

[package]
name = "Spaceman-{version}.zip"
`
)

// distNow is when every test's run is.
var distNow = time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)

// distJob is a run of version 1.2.3 of project on the fake Mac m, in its
// repository, and what it said.
func distJob(t *testing.T, m *fakemac.Mac, project string) (*job.Job, *bytes.Buffer) {
	t.Helper()
	p, err := config.LoadProject(".press.toml", []byte(project))
	if err != nil {
		t.Fatalf("LoadProject() error = %v", err)
	}
	said := &bytes.Buffer{}
	j := &job.Job{
		Project: p,
		Work:    work.New(filepath.Join(m.Home, "cache"), p.Name),
		Repo:    gitrepo.New(m, m.Repo.Root),
		Runner:  m,
		Log:     logs.New(said, time.UTC),
		Version: "1.2.3",
		Now:     func() time.Time { return distNow },
	}
	t.Cleanup(func() { _ = j.Log.Close() })
	return j, said
}

// built lays out what j's build would have: each binary, saying what it's
// for, and each shipped app, and an empty dist.
func built(t *testing.T, j *job.Job) {
	t.Helper()
	w, p := j.Work, j.Project
	if p.Binary != nil {
		for _, target := range p.Binary.Targets {
			writeFile(t, w.Binary(target, p.Name), p.Name+" for "+target.String()+"\n", 0o755)
		}
	}
	for _, app := range p.Shipped() {
		writeFile(t, filepath.Join(w.Apps, app.Path, "Contents", "Info.plist"), `{"CFBundleIdentifier": "`+app.Identifier+`"}`, 0o644)
	}
	if err := os.MkdirAll(w.Dist, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// lines are what a run said, a line each.
func lines(said *bytes.Buffer) []string {
	return strings.Split(strings.TrimRight(said.String(), "\n"), "\n")
}
