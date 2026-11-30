//go:build smoke

package smoke_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/smoke"
	"github.com/leeovery/press/internal/work"
)

// version is the release the smoke test prepares: no pre-release, so its
// formula renders.
const version = "0.0.1"

// What the fixture's release ships at version, written out rather than
// taken from press's config code, which the smoke test judges.
const (
	armArchive   = "smoke_0.0.1_darwin_arm64.tar.gz"
	intelArchive = "smoke_0.0.1_darwin_amd64.tar.gz"
	sumsFile     = "smoke_0.0.1_checksums.txt"
	releaseLog   = "smoke-0.0.1.log"
	binaryName   = "smoke"
	appName      = "Smoke.app"
	notifyName   = "SmokeNotify.app"
	formulaFile  = "Formula/smoke.rb"
)

// native is the archive for this Mac's own chip.
var native = map[string]string{"arm64": armArchive, "amd64": intelArchive}[runtime.GOARCH]

// offline is a sandbox that lets a program reach no other machine.
const offline = "(version 1)(allow default)(deny network-outbound (remote ip))"

// process is what TestMain reads of the real process the smoke test runs
// in, as main reads press's: its environment, home and temporary folder.
type process struct {
	environ    []string
	getenv     func(string) string
	home, temp string
}

// The smoke test runs on the real Mac, its tests one at a time, never in
// parallel: they share the signing keychain, the fixture's work folder and
// its lock, and the release prepared once, as notarising takes minutes.
var setup struct {
	process process
	once    sync.Once
	mac     *mac
	err     error
}

// TestMain reads the real process. Where it made the smoke test's folder,
// it removes it once every test has passed, or keeps it, saying where, for
// a look at what failed; scripts/smoke gives it a folder of its own, and
// clears it.
func TestMain(m *testing.M) {
	setup.process = process{environ: os.Environ(), getenv: os.Getenv, home: os.Getenv("HOME"), temp: os.TempDir()}
	code := m.Run()
	if setup.mac == nil || !setup.mac.ownRoot {
		return
	}
	if code != 0 {
		fmt.Fprintf(os.Stderr, "the smoke test's folder is kept for a look: %s\n", setup.mac.root)
		return
	}
	_ = os.RemoveAll(setup.mac.root)
}

// mac is the real Mac the smoke test runs press on: the checkout's press,
// built, config folders of the smoke test's own, and the fixture's
// repository.
type mac struct {
	process
	root string
	// ownRoot is a root the harness made, and removes.
	ownRoot bool
	// module is the checkout's; record where the smoke test records each
	// repository it runs press in, beside root.
	module, record string
	press          string
	config         string
	logs           string
	// envConfig is a config folder naming no password file.
	envConfig string
	fixture   string
	cache     string
	// tap is the smoke test's own tap, a bare repository the config names
	// in place of the account's, which press clones and diffs against.
	tap string
	// env is the environment press runs in; tools the one the harness's
	// own commands run in, without the signing keychain's password.
	env, tools []string
	// machine is the real machine.toml, naming the keychain and its password.
	machine config.Machine
	account config.Account
	project config.Project

	prepareOnce sync.Once
	prepared    runner.Result
	unpacked    map[string]string
}

// realMac is the Mac, made the first time a test asks for it.
func realMac(t *testing.T) *mac {
	t.Helper()
	setup.once.Do(func() { setup.mac, setup.err = newMac(context.WithoutCancel(t.Context()), setup.process) })
	if setup.err != nil {
		t.Fatalf("set up the smoke test: %v", setup.err)
	}
	return setup.mac
}

func newMac(ctx context.Context, real process) (*mac, error) {
	root, ownRoot, err := rootOf(real)
	if err != nil {
		return nil, err
	}
	module, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return nil, err
	}
	m := &mac{
		process:   real,
		root:      root,
		ownRoot:   ownRoot,
		module:    module,
		press:     filepath.Join(root, "bin", "press"),
		config:    filepath.Join(root, "config"),
		logs:      filepath.Join(root, "logs"),
		envConfig: filepath.Join(root, "config-env"),
		fixture:   filepath.Join(root, "fixture"),
		cache:     filepath.Join(root, "cache"),
		tap:       filepath.Join(root, "tap", tapName),
		unpacked:  make(map[string]string),
	}
	for _, step := range []func(context.Context) error{m.writeConfig, m.findRecord, m.buildPress, m.makeFixture, m.makeTap} {
		if err := step(ctx); err != nil {
			return m, err
		}
	}
	return m, nil
}

// rootOf is the smoke test's folder, its links resolved as git writes a
// worktree's path: SMOKE_ROOT's, which scripts/smoke makes and clears, else
// one the harness makes, and says it did.
func rootOf(real process) (string, bool, error) {
	root, own := real.getenv("SMOKE_ROOT"), false
	if root == "" {
		made, err := os.MkdirTemp(real.temp, "press-smoke-")
		if err != nil {
			return "", false, err
		}
		root, own = made, true
	}
	resolved, err := filepath.EvalSymlinks(root)
	return resolved, own, err
}

// writeConfig writes the config folders from the real one.
func (m *mac) writeConfig(context.Context) error {
	real := config.Dir(m.getenv, m.home)
	machine, err := config.LoadMachine(real, m.home)
	if err != nil {
		return err
	}
	m.machine = machine
	m.env = smoke.Env(m.environ, m.config)
	m.tools = smoke.Env(m.environ, m.config, machine.PasswordVariable)
	folders := smoke.Folders{Cache: m.cache, Logs: m.logs}
	if err := smoke.WriteConfig(real, m.config, m.home, smoke.Config{Folders: folders, TapURL: m.tap}); err != nil {
		return err
	}
	if err := smoke.WriteConfig(real, m.envConfig, m.home, smoke.Config{Folders: folders, NoPasswordFile: true, TapURL: m.tap}); err != nil {
		return err
	}
	m.account, err = config.LoadAccount(m.config, m.home)
	return err
}

// findRecord finds where the smoke test records each repository it runs
// press in: SMOKE_RECORD, which scripts/smoke gives, else where
// scripts/smoke looks, press/smoke-worktrees in the checkout's git folder.
func (m *mac) findRecord(ctx context.Context) error {
	if m.record = m.getenv("SMOKE_RECORD"); m.record != "" {
		return nil
	}
	c := runner.Command{Name: "git", Args: []string{"-C", m.module, "rev-parse", "--path-format=absolute", "--git-common-dir"}}
	res, err := m.must(ctx, c, "find the checkout's git folder")
	m.record = filepath.Join(strings.TrimSpace(res.Stdout), "press", "smoke-worktrees")
	return err
}

// buildPress builds the checkout's press in the smoke folder, where
// scripts/smoke finds its runs by their program's path, to stop them.
func (m *mac) buildPress(ctx context.Context) error {
	_, err := m.must(ctx, runner.Command{Name: "go", Args: []string{"build", "-o", m.press, "./cmd/press"}, Dir: m.module}, "build the checkout's press")
	return err
}

// makeFixture makes the fixture's repository: its files, committed, and
// origin a GitHub repository that github-release names, which a dry run of
// an untagged release never asks.
func (m *mac) makeFixture(ctx context.Context) error {
	if err := smoke.CopyFixture("testdata/fixture", m.fixture); err != nil {
		return err
	}
	text, err := os.ReadFile(filepath.Join(m.fixture, ".press.toml"))
	if err != nil {
		return err
	}
	if m.project, err = config.LoadProject(".press.toml", text); err != nil {
		return err
	}
	if err := m.commitAll(ctx, m.fixture, "The smoke test's fixture", "make the fixture's repository"); err != nil {
		return err
	}
	_, err = m.must(ctx, runner.Command{Name: "git", Args: []string{"remote", "add", "origin", "https://github.com/example/smoke.git"}, Dir: m.fixture}, "name the fixture's origin")
	return err
}

// commitAll makes dir a repository, where it's none, and commits all it
// holds as someone, saying why where git fails.
func (m *mac) commitAll(ctx context.Context, dir, message, why string) error {
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch", "main"},
		{"add", "--all"},
		append(asSomeone(), "commit", "--quiet", "--no-verify", "--message", message),
	} {
		if _, err := m.must(ctx, runner.Command{Name: "git", Args: args, Dir: dir}, why); err != nil {
			return err
		}
	}
	return nil
}

// someone is the git config the smoke test's own commits are made with:
// the placeholder identity, unsigned, whatever the Mac's own config says.
var someone = [][2]string{{"user.name", "Someone"}, {"user.email", "someone@example.com"}, {"commit.gpgsign", "false"}}

// asSomeone are git's arguments that commit as someone.
func asSomeone() []string {
	var args []string
	for _, kv := range someone {
		args = append(args, "-c", kv[0]+"="+kv[1])
	}
	return args
}

// asSomeoneGlobally is git's global config, written in dir, that has every
// git given it as GIT_CONFIG_GLOBAL commit as someone: as press's own
// commits, which take no arguments of the smoke test's.
func asSomeoneGlobally(t *testing.T, dir string) string {
	t.Helper()
	var config strings.Builder
	for _, kv := range someone {
		section, key, _ := strings.Cut(kv[0], ".")
		fmt.Fprintf(&config, "[%s]\n\t%s = %s\n", section, key, kv[1])
	}
	path := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(path, []byte(config.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// tapName is the smoke test's own tap's repository, which names press's
// clone of it.
const tapName = "smoke-tap.git"

// makeTap makes the smoke test's own tap, m.tap.
func (m *mac) makeTap(ctx context.Context) error {
	_, err := m.newTap(ctx, filepath.Dir(m.tap))
	return err
}

// newTap makes a tap in dir, as the smoke test's own: seed, a repository
// holding a README alone, and a bare clone of it, the tap, tapName. It's
// the seed, from which another release pushes to the tap.
func (m *mac) newTap(ctx context.Context, dir string) (seed string, err error) {
	seed = filepath.Join(dir, "seed")
	if err := os.MkdirAll(seed, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("# The smoke test's tap\n"), 0o644); err != nil {
		return "", err
	}
	if err := m.commitAll(ctx, seed, "Start the tap", "make the smoke test's tap"); err != nil {
		return "", err
	}
	c := runner.Command{Name: "git", Args: []string{"clone", "--quiet", "--bare", seed, filepath.Join(dir, tapName)}}
	_, err = m.must(ctx, c, "make the smoke test's tap")
	return seed, err
}

// tapTip is the commit the tap at url's HEAD names, as git ls-remote reads
// it.
func (m *mac) tapTip(t *testing.T, url string) string {
	t.Helper()
	out := m.run(t, runner.Command{Name: "git", Args: []string{"ls-remote", url, "HEAD"}}).Stdout
	tip, _, _ := strings.Cut(out, "\t")
	return tip
}

// must runs c as the harness's own command, failing with why where it
// exits other than 0.
func (m *mac) must(ctx context.Context, c runner.Command, why string) (runner.Result, error) {
	return runner.Must(ctx, runner.Exec{Env: m.tools}, c, why)
}

// run runs c as the harness's own command, failing the test where it exits
// other than 0.
func (m *mac) run(t *testing.T, c runner.Command) runner.Result {
	t.Helper()
	res, err := m.must(t.Context(), c, c.String())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// pressIn runs the checkout's press in dir with args, in env, saying what
// it said in the test's log.
func (m *mac) pressIn(t *testing.T, dir string, env []string, args ...string) runner.Result {
	t.Helper()
	return m.runPress(t, env, runner.Command{Name: m.press, Args: args, Dir: dir}, args)
}

// pressOK runs the checkout's press in dir, failing the test unless it
// exits 0.
func (m *mac) pressOK(t *testing.T, dir string, args ...string) runner.Result {
	t.Helper()
	return passes(t, m.pressIn(t, dir, m.env, args...), args)
}

// pressOfflineOK runs the checkout's press in dir as pressOK does, in a
// sandbox that lets it, and all it runs, reach no other machine.
func (m *mac) pressOfflineOK(t *testing.T, dir string, args ...string) runner.Result {
	t.Helper()
	c := runner.Command{Name: "sandbox-exec", Args: append([]string{"-p", offline, m.press}, args...), Dir: dir}
	return passes(t, m.runPress(t, m.env, c, args), args)
}

// runPress runs c, a run of press with args, in env, saying what it said in
// the test's log.
func (m *mac) runPress(t *testing.T, env []string, c runner.Command, args []string) runner.Result {
	t.Helper()
	res := runner.Exec{Env: env}.Run(t.Context(), c)
	t.Logf("press %s (exit %d)\n%s", strings.Join(args, " "), res.Code, res.Both())
	return res
}

// passes fails the test unless res, of a run of press with args, exited 0.
func passes(t *testing.T, res runner.Result, args []string) runner.Result {
	t.Helper()
	if !res.OK() {
		t.Fatalf("press %s exited %d, want 0", strings.Join(args, " "), res.Code)
	}
	return res
}

// kept is the fixture's release, prepared by the checkout's press, its
// prepare workflow run the first time a test asks for it, and kept in the
// smoke test's cache.
func (m *mac) kept(t *testing.T) string {
	t.Helper()
	m.prepareOnce.Do(func() { m.prepared = m.pressIn(t, m.fixture, m.env, "run", "prepare", version) })
	if !m.prepared.OK() {
		t.Fatalf("press run prepare %s exited %d, so there's no release to check:\n%s", version, m.prepared.Code, m.prepared.Both())
	}
	return filepath.Join(m.cache, "smoke", version)
}

// unpack is the kept archive name, unpacked by the real tar the first time
// a test asks for it.
func (m *mac) unpack(t *testing.T, name string) string {
	t.Helper()
	if dir, ok := m.unpacked[name]; ok {
		return dir
	}
	dir := filepath.Join(m.root, "unpacked", strings.TrimSuffix(name, ".tar.gz"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m.run(t, runner.Command{Name: "tar", Args: []string{"-xzf", filepath.Join(m.kept(t), name), "-C", dir}})
	m.unpacked[name] = dir
	return dir
}

// scratch is a new folder for the test, named neutrally: unlike
// t.TempDir()'s, its path holds no word of the test's name for press to
// echo back.
func (m *mac) scratch(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(m.root, "scratch-") //nolint:usetesting // t.TempDir()'s path holds the test's name, which press echoes back.
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// optIn is the variable name's value, skipping the test where it's unset:
// the test reaches more of the world than a release needs.
func (m *mac) optIn(t *testing.T, name string) string {
	t.Helper()
	value := m.getenv(name)
	if value == "" {
		t.Skipf("set %s to run it", name)
	}
	return value
}

// expand is p read from ~/ as the home, where it says so.
func (m *mac) expand(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(m.home, rest)
	}
	return p
}

// clearsWork has the work folder of the project name, in the smoke test's
// cache, cleared as press clears it once the test ends, the worktree press
// adds to repo for it among it, so the repository keeps no trace of the
// smoke test. It records repo beside the smoke folder first, where
// scripts/smoke finds it to clear a run cut short, and says how to clear it
// by hand.
func (m *mac) clearsWork(t *testing.T, repo, name string) {
	t.Helper()
	folder := work.New(m.cache, name)
	if err := smoke.Record(m.record, repo, m.root); err != nil {
		t.Fatal(err)
	}
	t.Logf("should this run be cut short, git -C %s worktree remove --force %s clears what press adds there, as scripts/smoke --clean does", repo, folder.Tree)
	t.Cleanup(func() {
		// t.Context() has ended by the time a cleanup runs.
		ctx := context.WithoutCancel(t.Context())
		if err := folder.Clear(ctx, gitrepo.New(runner.Exec{Env: m.tools}, repo)); err != nil {
			t.Errorf("clear %s's work folder: %v", name, err)
		}
	})
}
