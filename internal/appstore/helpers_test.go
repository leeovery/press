package appstore_test

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/press/internal/asc/asctest"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

const (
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
	// ferryV1 is Ferry's schema 1 file, archived in the checkout.
	ferryV1 = `name = "Ferry"

[appstore]
project = "Ferry.xcodeproj"
scheme = "Ferry"
internal_only = true
`
	// appID is Ferry's app in App Store Connect.
	appID = "1234567890"
	// number is the build number of a build at now.
	number = "2611260930"
	// signingFix and keyFix are how the test's Mac puts the keychain and
	// the key right.
	signingFix = "kit status apple-signing says what's wrong, and kit apply puts it right."
	keyFix     = "kit secret sync writes it from 1Password."
	// noAppFix is how press says to have Xcode archive the app, where an
	// archive holds none.
	noAppFix = "Xcode archives the app only where the app target's SKIP_INSTALL is NO and each framework target's is YES: set them so in their Release build settings"
)

// now is when every test's run is, but those that wait.
var now = time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)

// said is what a run said, safe to read while it's said.
type said struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *said) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *said) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Split(strings.TrimRight(s.b.String(), "\n"), "\n")
}

func (s *said) has(line string) bool { return slices.Contains(s.lines(), line) }

// newMac is a fake Mac whose repository holds project, committed at HEAD
// with Ferry's Xcode project, its team in its gitignored
// Config/Local.xcconfig; and an App Store Connect holding Ferry's app.
func newMac(t *testing.T, project string) (*fakemac.Mac, *asctest.Server) {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	m.Repo.Track(".press.toml", project)
	m.Repo.Track("Ferry.xcodeproj/project.pbxproj", "// made up\n")
	m.Repo.Write("Config/Local.xcconfig", "DEVELOPMENT_TEAM = ABCDE12345\n")
	m.Repo.Ignore("Config/Local.xcconfig")
	// The trial signing is slice B's to simulate.
	m.On(fakemac.Argv("codesign", "--force", "--timestamp=none"), fakemac.Gives(runner.Result{}))
	s := asctest.New(t)
	s.AddApp("com.example.ferry", appID)
	return m, s
}

// newJob is a run on m, in its repository, asking s, with env added to its
// environment, which has Homebrew's folder on its PATH after Apple's.
func newJob(t *testing.T, m *fakemac.Mac, s *asctest.Server, env map[string]string) (*job.Job, *said) {
	t.Helper()
	machine := config.Machine{
		Path:             filepath.Join(m.Home, ".config", "press", "machine.toml"),
		Keychain:         m.Keychain.Path,
		PasswordVariable: "APPLE_SIGNING_PASSWORD",
		Cache:            filepath.Join(m.Home, "cache"),
		Logs:             filepath.Join(m.Home, "logs"),
		Fixes:            config.Fixes{Signing: signingFix, AppStoreConnect: keyFix},
	}
	vars := map[string]string{"APPLE_SIGNING_PASSWORD": fakemac.Password, "PATH": "/opt/homebrew/bin:/usr/bin:/bin"}
	maps.Copy(vars, env)
	getenv := func(name string) string { return vars[name] }
	trial := filepath.Join(t.TempDir(), "true")
	if err := os.WriteFile(trial, []byte("a small binary\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := &said{}
	ps := config.Processes{
		Path: filepath.Join(m.Home, ".config", "press", "processes.toml"), Found: true,
		Named: []config.Process{{Name: "ios-app", Workflows: []config.Workflow{
			{Name: "prepare", Blocks: []config.Block{config.BlockArchive, config.BlockKeep}},
			{Name: "publish", Blocks: []config.Block{config.BlockTestFlight}},
		}}},
	}
	j := &job.Job{
		Account: config.Account{
			Path: filepath.Join(m.Home, ".config", "press", "account.toml"), Team: fakemac.Team,
			DeveloperID: "Developer ID Application", Development: "Apple Development",
			ASC: s.Key,
		},
		Machine:   machine,
		Processes: ps,
		Repo:      gitrepo.New(m, m.Repo.Root),
		Runner:    m,
		Finder:    m,
		Log:       logs.New(out, time.UTC),
		Keychain:  keychain.New(m, getenv, machine, trial),
		HTTP:      s.HTTP,
		ASCBase:   s.Base,
		Getenv:    getenv,
		Args:      []string{"run", "publish", "1.2.3"},
		Command:   "run publish",
		Zone:      time.UTC,
		Now:       func() time.Time { return now },
		Home:      m.Home,
		Temp:      t.TempDir(),
		Dir:       m.Repo.Root,
		PID:       4242,
		Alive:     func(int) bool { return false },
		Holds:     &work.Holds{},
		Memo:      &job.Memo{},
	}
	s.Clock = func() time.Time { return j.Now() }
	t.Cleanup(func() { _ = j.Log.Close() })
	return j, out
}

// running has j's clock run from now with the clock of the bubble the test
// runs in, so a wait passes in it as it does in a run.
func running(j *job.Job) {
	start := time.Now()
	j.Now = func() time.Time { return now.Add(time.Since(start)) }
}

// use has j work on the project text, as the pipeline readies it: with its
// process, or, with none, as the testflight block alone.
func use(t *testing.T, j *job.Job, text string) {
	t.Helper()
	p, err := config.LoadProject(filepath.Join(j.Repo.Root, ".press.toml"), []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	proc, err := process.Resolve(p, j.Processes)
	if err != nil {
		t.Fatal(err)
	}
	j.Project, j.Work, j.Process = p, work.New(j.Machine.Cache, p.Name), proc
	if proc.IsZero() {
		j.Command = "testflight"
	}
}

// ferryArchive is Ferry 1.2.3, build number, as Xcode archives it, signed
// with the signing keychain's Apple Development identity.
func ferryArchive() fakemac.Archive {
	return fakemac.Archive{
		Name: "Ferry", BundleID: "com.example.ferry", Version: "1.2.3", Build: number, Team: fakemac.Team,
		Signer: fakemac.Identity{SHA1: fakemac.DevelopmentSHA1, Name: fakemac.DevelopmentName, Team: fakemac.Team},
	}
}

// keep keeps a as j's release, built from commit, and is where.
func keep(t *testing.T, j *job.Job, a fakemac.Archive, commit string) string {
	t.Helper()
	kept := j.Work.Kept(j.Version)
	if err := fakemac.WriteArchive(filepath.Join(kept, a.Name+".xcarchive"), a); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(kept, "commit"), commit+"\n")
	return kept
}

// argvsOf are the argv of each command run whose argv begins with prefix.
func argvsOf(m *fakemac.Mac, prefix ...string) [][]string {
	var found [][]string
	for _, argv := range m.Argvs(prefix[0]) {
		if len(argv) >= len(prefix) && slices.Equal(argv[:len(prefix)], prefix) {
			found = append(found, argv)
		}
	}
	return found
}

// commandsOf are the commands run whose argv begins with prefix.
func commandsOf(m *fakemac.Mac, prefix ...string) []runner.Command {
	match := fakemac.Argv(prefix...)
	var found []runner.Command
	for _, c := range m.Commands() {
		if match(c) {
			found = append(found, c)
		}
	}
	return found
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

func refusedWith(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}
