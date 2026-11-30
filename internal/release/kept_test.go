package release_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/work"
)

// releaseKit is kit, a binary for each Mac chip in an archive a target,
// summed into one file, and a formula; its changelog is written between the
// build and the tag.
const releaseKit = `schema = 2
name = "kit"
bookkeeping = ["CHANGELOG.md"]

[binary]
kind = "go"
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -o {out} ./cmd/kit"
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"

[output.formula]
`

// tagCommit is the commit v1.2.3 names: the commit built, HEAD, and the
// release's bookkeeping on it.
var tagCommit = strings.Repeat("b", 40)

// uploadJob is an upload of 1.2.3 of project on the fake Mac m, as
// pipeline readies one: v1.2.3, made on HEAD, holding project, whose config
// and commit the job has. What it says is said.
func uploadJob(t *testing.T, m *fakemac.Mac, project string) (*job.Job, *bytes.Buffer) {
	t.Helper()
	m.Repo.Track(".press.toml", project)
	m.Repo.Tags["v1.2.3"] = m.Repo.Child(fakemac.Commit, tagCommit, map[string]string{".press.toml": project, "CHANGELOG.md": "## 1.2.3\n"})
	p, err := config.LoadProject("v1.2.3:.press.toml", []byte(project))
	if err != nil {
		t.Fatalf("LoadProject() error = %v", err)
	}
	said := &bytes.Buffer{}
	j := &job.Job{
		Project: p,
		Account: config.Account{
			Path: "/Users/someone/.config/press/account.toml", Team: fakemac.Team,
			Tap: accountTap(m),
		},
		Machine: config.Machine{Cache: filepath.Join(m.Home, "cache")},
		Work:    work.New(filepath.Join(m.Home, "cache"), p.Name),
		Repo:    gitrepo.New(m, m.Repo.Root),
		Runner:  m,
		Log:     logs.New(said, time.UTC),
		Now:     func() time.Time { return time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC) },
		PID:     4242,
		Alive:   func(int) bool { return false },
		Holds:   &work.Holds{},
		Version: "1.2.3",
		Tag:     "v1.2.3",
		Commit:  tagCommit,
		Temp:    t.TempDir(),
		Command: "run publish",
		Process: goTool(),
	}
	t.Cleanup(func() { _ = j.Log.Close() })
	return j, said
}

// goTool is the process the projects here take: built and kept by
// prepare, then published by publish.
func goTool() process.Process {
	return process.Process{Name: "go-tool", Workflows: []process.Workflow{
		{Name: "prepare", Blocks: []config.Block{config.BlockBuild, config.BlockSign, config.BlockNotarise, config.BlockStaple, config.BlockVerify, config.BlockPackage, config.BlockSum, config.BlockKeep}},
		{Name: "publish", Blocks: []config.Block{config.BlockGitHubRelease, config.BlockTap}},
	}}
}

// accountTap is the account's tap: the fake Mac m's, its files' paths the
// defaults.
func accountTap(m *fakemac.Mac) *config.Tap {
	return &config.Tap{URL: m.Tap.URL, Formula: "Formula/{token}.rb", Cask: "Casks/{token}.rb"}
}

// keepRelease keeps j's release as press keep would have, built from commit:
// each archive saying what built it, its sums, in its checksums file or a
// .sha256 each, the commit and the submission Apple accepted.
func keepRelease(t *testing.T, j *job.Job, commit, builtBy string) {
	t.Helper()
	kept := j.Work.Kept(j.Version)
	var names []string
	for _, a := range j.Project.Archives(j.Version) {
		writeFile(t, filepath.Join(kept, a.Name), builtBy+" "+a.Name+"\n")
		names = append(names, a.Name)
	}
	if checksums := j.Project.ChecksumsName(j.Version); checksums != "" {
		writeSums(t, kept, checksums, names)
	} else {
		for _, name := range names {
			writeSums(t, kept, name+".sha256", []string{name})
		}
	}
	writeFile(t, filepath.Join(kept, "commit"), commit+"\n")
	writeFile(t, filepath.Join(kept, "notarised"), "sub-1\n")
}

// writeSums writes the sums of names in kept into its file name.
func writeSums(t *testing.T, kept, name string, names []string) {
	t.Helper()
	text, err := archive.SumsText(kept, names)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(kept, name), text)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func size(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// lines are what a run said, a line each.
func lines(said *bytes.Buffer) []string {
	return strings.Split(strings.TrimRight(said.String(), "\n"), "\n")
}
