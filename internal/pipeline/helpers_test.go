package pipeline_test

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

const (
	kit = `schema = 2
name = "kit"
process = "go-tool"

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
	ferry = `schema = 2
name = "Ferry"
process = "ios-app"
worktree_include = ["Config/Local.xcconfig"]

[xcode]
project = "Ferry.xcodeproj"
scheme = "Ferry"

[output.testflight]
internal_only = true
`
	// processes is the processes.toml of every test's Mac.
	processes = `schema = 2

[go-tool]
prepare = ["build", "sign", "notarise", "staple", "verify", "package", "sum", "keep"]
publish = ["github-release", "tap"]

[ios-app]
prepare = ["archive", "keep"]
publish = ["testflight"]
`
)

// processless is a schema 2 project's config, text, naming no process.
func processless(text string) string {
	return strings.Replace(text, "\nprocess = \"go-tool\"\n", "\n", 1)
}

// withWorkflows is a schema 2 project's config, text, with workflows of its
// own in place of a process.
func withWorkflows(text, workflows string) string {
	return processless(text) + "\n[workflows]\n" + workflows
}

// withTag is a schema 2 project's config, text, with its tag pattern.
func withTag(text, pattern string) string {
	return strings.Replace(text, "\n", "\ntag = \""+pattern+"\"\n", 1)
}

// now is when every test's run is.
var now = time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)

// stderr is what a run said, safe to read while it's said.
type stderr struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *stderr) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *stderr) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Split(strings.TrimRight(s.b.String(), "\n"), "\n")
}

// newJob is a run on the fake Mac m, in its repository, project's config
// committed at HEAD where there's one, env added to its environment.
func newJob(t *testing.T, m *fakemac.Mac, project string, env map[string]string) (*job.Job, *stderr) {
	t.Helper()
	if project != "" {
		m.Repo.Track(".press.toml", project)
	}
	machine := config.Machine{
		Path:             filepath.Join(m.Home, ".config", "press", "machine.toml"),
		Keychain:         m.Keychain.Path,
		PasswordVariable: "APPLE_SIGNING_PASSWORD",
		Cache:            filepath.Join(m.Home, "cache"),
		Logs:             filepath.Join(m.Home, "logs"),
	}
	folder := filepath.Join(m.Home, ".config", "press")
	write(t, filepath.Join(folder, "processes.toml"), processes)
	ps, err := config.LoadProcesses(folder)
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"APPLE_SIGNING_PASSWORD": fakemac.Password, "PATH": "/usr/bin:/bin"}
	maps.Copy(vars, env)
	getenv := func(name string) string { return vars[name] }
	said := &stderr{}
	trial := filepath.Join(t.TempDir(), "true")
	if err := os.WriteFile(trial, []byte("a small binary\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	j := &job.Job{
		Account: config.Account{
			Path: filepath.Join(m.Home, ".config", "press", "account.toml"), Team: fakemac.Team,
			DeveloperID: "Developer ID Application", Development: "Apple Development",
		},
		Machine:   machine,
		Processes: ps,
		Repo:      gitrepo.New(m, m.Repo.Root),
		Runner:    m,
		Finder:    m,
		Log:       logs.New(said, time.UTC),
		Keychain:  keychain.New(m, getenv, machine, trial),
		Getenv:    getenv,
		Args:      []string{"run", "prepare"},
		Zone:      time.UTC,
		Now:       func() time.Time { return now },
		Home:      m.Home,
		Temp:      t.TempDir(),
		Dir:       m.Repo.Root,
		PID:       4242,
		Alive:     func(int) bool { return false },
		Holds:     &work.Holds{},
	}
	t.Cleanup(func() { _ = j.Log.Close() })
	return j, said
}

// signsATrialCopy has codesign sign the check's trial copy, which slice B's
// simulation will.
func signsATrialCopy(m *fakemac.Mac) {
	m.On(fakemac.Argv("codesign", "--force", "--timestamp=none"), fakemac.Gives(runner.Result{}))
}

// replacing is Checks with each item named in fakes run by its fake: the
// items of slices not built yet.
func replacing(fakes map[string]func() ([]job.Finding, error)) func(pipeline.Scope) []pipeline.CheckItem {
	return func(s pipeline.Scope) []pipeline.CheckItem {
		items := pipeline.Checks(s)
		for i, item := range items {
			if fake, found := fakes[item.Name]; found {
				items[i].Run = func(context.Context, *job.Job) ([]job.Finding, error) { return fake() }
			}
		}
		return items
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
