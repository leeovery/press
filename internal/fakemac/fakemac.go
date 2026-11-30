// Package fakemac is a simulated Mac for press's pipeline tests: a runner and
// a finder that answer each program press runs as the real one would, from
// state a test sets and the files the run writes, in the spirit of the
// Python press's Fake. Tests alone import it.
//
// What it simulates:
//   - a git repository, its commits, tags and worktrees (Repo);
//   - the Homebrew tap's repository, which git clones, fetches from and
//     pushes to, and press's clones of it (Tap);
//   - the signing keychain, its passwords, search list and identities
//     (Keychain);
//   - a built binary, a JSON file of what its build was (Built), and a
//     signature, kept in the binary or in a bundle's own
//     _CodeSignature/fake.json, so a copy carries it, as seal.go models it;
//   - property lists, XML or JSON, read by its plutil, and a bundle's
//     Info.plist by its codesign;
//   - archives, which ditto and tar pack into a side store and unpack from.
//
// Each program's simulation is a method in a file of its own, owned by one
// slice of the build. A command it doesn't simulate fails the test.
package fakemac

import (
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// Made-up values, as every team, identity and commit here is.
const (
	// Team is the account's team.
	Team = "ABCDE12345"
	// Commit is the commit HEAD names in a new Mac's repository.
	Commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	// DeveloperIDName and DeveloperIDSHA1 are the signing keychain's
	// Developer ID identity. Its SHA-1 is its certificate's, which
	// codesign_certs.go holds, as a part's signer is checked by the
	// certificate its signature carries.
	DeveloperIDName = "Developer ID Application: Example Ltd (ABCDE12345)"
	DeveloperIDSHA1 = "592CE2BFDEEA7CA335E428B61C3519DACD8B4712"
	// DevelopmentName and DevelopmentSHA1 are its Apple Development identity,
	// named for the person, its team in its certificate. Its SHA-1 is its
	// certificate's, which codesign_certs.go holds, as an archive's signer
	// is checked by the certificate it carries.
	DevelopmentName = "Apple Development: Someone (FGHIJ67890)"
	DevelopmentSHA1 = "C61BEA21A6AA61DF37D0D02B15F677FD6D3DB5C3"
	// Password opens a new Mac's signing keychain.
	Password = "signing-pw"
)

// Mac is a simulated Mac: a runner.Withholder and a runner.Finder.
type Mac struct {
	t testing.TB
	// Home is the Mac's home folder, where its repository, keychain and
	// archive store are.
	Home string
	// Repo is the git repository at Home/repo.
	Repo *Repo
	// Keychain is the signing keychain.
	Keychain *Keychain
	// Builds, Notary, Releases, Tap and Xcode are the state of the programs
	// the slices simulate, each declared in that slice's own file.
	Builds   *Builds
	Notary   *Notary
	Releases *Releases
	Tap      *Tap
	Xcode    *Xcode
	// Missing are programs the Mac doesn't have; Found where it has others,
	// by name, each else in /usr/bin. Find finds one where a PATH holds its
	// folder.
	Missing []string
	Found   map[string]string
	// Env is the environment each command inherits, but what it
	// withholds: as a git hook's GIT_DIR, which leads git to the hook's
	// repository, whatever folder it runs in.
	Env map[string]string

	mu        sync.Mutex // guards calls, overrides, packed and withheld
	calls     []runner.Command
	overrides []override
	packed    int
	withheld  []string
}

// override answers the commands match takes.
type override struct {
	match  func(runner.Command) bool
	answer func(runner.Command) runner.Result
}

var (
	_ runner.Runner = (*Mac)(nil)
	_ runner.Finder = (*Mac)(nil)
)

// New is a Mac whose home is home, for tb: a repository at home/repo with
// HEAD at Commit and nothing committed, and a signing keychain at
// ~/Library/Keychains/signing.keychain-db that Password opens, first on the
// search list, holding the Developer ID and Apple Development identities of
// Team.
func New(tb testing.TB, home string) *Mac {
	tb.Helper()
	return &Mac{
		t:        tb,
		Home:     home,
		Repo:     newRepo(tb, filepath.Join(home, "repo")),
		Keychain: newKeychain(tb, filepath.Join(home, "Library", "Keychains", "signing.keychain-db")),
		Builds:   newBuilds(),
		Notary:   newNotary(),
		Releases: newReleases(),
		Tap:      newTap(),
		Xcode:    newXcode(),
		Found:    map[string]string{},
	}
}

// Run answers c as the Mac would: by the last override added whose match
// takes it, else by the program's simulation. Run once ctx has ended, it's
// noted and runs nothing, coming to what a real run killed at once does: -1,
// saying ctx's error.
func (m *Mac) Run(ctx context.Context, c runner.Command) runner.Result {
	m.mu.Lock()
	m.calls = append(m.calls, c)
	overrides := slices.Clone(m.overrides)
	m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return runner.Result{Code: -1, Stderr: err.Error()}
	}
	for _, o := range slices.Backward(overrides) {
		if o.match(c) {
			return o.answer(c)
		}
	}
	return m.Simulate(c)
}

// Simulate is what the program c runs answers, overrides aside: for an
// override that changes what the simulation does.
func (m *Mac) Simulate(c runner.Command) runner.Result {
	program, ok := programs()[c.Name]
	if !ok {
		return m.unexpected(c)
	}
	return program(m, c)
}

// programs are the programs the Mac simulates, by name.
func programs() map[string]func(*Mac, runner.Command) runner.Result {
	return map[string]func(*Mac, runner.Command) runner.Result{
		"arch":       (*Mac).arch,
		"codesign":   (*Mac).codesign,
		"ditto":      (*Mac).ditto,
		"gh":         (*Mac).gh,
		"git":        (*Mac).git,
		"go":         (*Mac).gotool,
		"lipo":       (*Mac).lipo,
		"plutil":     (*Mac).plutil,
		"security":   (*Mac).security,
		"sh":         (*Mac).shell,
		"spctl":      (*Mac).spctl,
		"sysctl":     (*Mac).sysctl,
		"tar":        (*Mac).tar,
		"xattr":      (*Mac).xattr,
		"xcodebuild": (*Mac).xcodebuild,
		"xcrun":      (*Mac).xcrun,
		"zsh":        (*Mac).zsh,
	}
}

// On has the Mac answer each command match takes with answer, ahead of the
// simulation and of overrides added before.
func (m *Mac) On(match func(runner.Command) bool, answer func(runner.Command) runner.Result) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.overrides = append(m.overrides, override{match: match, answer: answer})
}

// Argv matches a command whose argv, the program's name first, begins with
// prefix.
func Argv(prefix ...string) func(runner.Command) bool {
	return func(c runner.Command) bool {
		argv := append([]string{c.Name}, c.Args...)
		return len(argv) >= len(prefix) && slices.Equal(argv[:len(prefix)], prefix)
	}
}

// Gives answers every command with r.
func Gives(r runner.Result) func(runner.Command) runner.Result {
	return func(runner.Command) runner.Result { return r }
}

// Commands are the commands run, in order.
func (m *Mac) Commands() []runner.Command {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.calls)
}

// Argvs are the argv of each command of the program name run, in order, the
// program's name first; every command's where name is "".
func (m *Mac) Argvs(name string) [][]string {
	var argvs [][]string
	for _, c := range m.Commands() {
		if name == "" || c.Name == name {
			argvs = append(argvs, append([]string{c.Name}, c.Args...))
		}
	}
	return argvs
}

// State is what the Mac holds in memory, as JSON: its repository,
// keychain, builds, notary, releases, tap and Xcode, so a test can tell
// whether a run changed any of it.
func (m *Mac) State() string {
	m.t.Helper()
	data, err := json.Marshal(struct {
		Repo     *Repo
		Keychain *Keychain
		Builds   *Builds
		Notary   *Notary
		Releases *Releases
		Tap      *Tap
		Xcode    *Xcode
	}{m.Repo, m.Keychain, m.Builds, m.Notary, m.Releases, m.Tap, m.Xcode}, json.Deterministic(true))
	if err != nil {
		m.t.Fatalf("fakemac: the Mac's state: %v", err)
	}
	return string(data)
}

// Withhold has the Mac note the variables names that commands mustn't
// inherit, as the real runner leaves them out, and is the Mac.
func (m *Mac) Withhold(names ...string) runner.Runner {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.withheld = append(m.withheld, names...)
	return m
}

// Withheld are the variables the Mac was told commands mustn't inherit.
func (m *Mac) Withheld() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.withheld)
}

// Find finds name as path, a PATH's value, would: where the Mac has it, in
// Found or /usr/bin, if path holds that folder; never where it's Missing.
func (m *Mac) Find(name, path string) (string, bool) {
	if slices.Contains(m.Missing, name) {
		return "", false
	}
	at := "/usr/bin/" + name
	if p, found := m.Found[name]; found {
		at = p
	}
	if !slices.Contains(filepath.SplitList(path), filepath.Dir(at)) {
		return "", false
	}
	return at, true
}

// unexpected fails the test for a command the Mac doesn't simulate.
func (m *Mac) unexpected(c runner.Command) runner.Result {
	m.t.Errorf("fakemac: unexpected command %s", c)
	return runner.Result{Code: 1, Stderr: "fakemac: unexpected command"}
}

// ok is a run that exited 0, having printed stdout.
func ok(stdout string) runner.Result { return runner.Result{Stdout: stdout} }

// failed is a run that exited code, having said stderr.
func failed(code int, stderr string) runner.Result { return runner.Result{Code: code, Stderr: stderr} }

// flag is the value after flag in args, "" where it isn't there.
func flag(args []string, name string) string {
	i := slices.Index(args, name)
	if i < 0 || i+1 >= len(args) {
		return ""
	}
	return args[i+1]
}

// exists reports whether path is there.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// unquote is a word a shell quoted, as the shell reads it.
func unquote(word string) string {
	words, err := shell.Split(word)
	if err != nil || len(words) != 1 {
		return word
	}
	return strings.Join(words, "")
}
