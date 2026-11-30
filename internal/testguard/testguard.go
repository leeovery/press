// Package testguard keeps tests off the real Mac: the network beyond it, the
// environment and home folder they start with, the programs they must never
// run, and press's real config, App Store Connect keys and signing keychain.
// Every package with tests runs them through it:
//
//	func TestMain(m *testing.M) { testguard.Main(m) }
//
// It imports nothing of press's, so any package's tests can use it, and it's
// the one place allowed to change the process's environment.
package testguard

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Main runs m's tests in isolation. When it returns, the test binary exits
// as its tests did; it exits 1 itself only to fail a run whose tests passed.
//
// Before the tests, it points HOME and XDG's base folders into a throwaway
// root; clears the variables of press, mint, Apple's signing, GitHub, git,
// Homebrew, tmux and proxies; sets PATH to a folder of stubs alone; and lets
// http.DefaultTransport, and every transport cloned from it after, dial
// loopback, and unix sockets in the temporary folder, alone.
//
// After them, it fails the run, even when every test passed, if a stub ran, a
// dial was blocked, press's real account.toml, machine.toml or processes.toml
// changed, in ~/.config/press or wherever PRESS_CONFIG_DIR put them as the
// tests began, anything in ~/.appstoreconnect/private_keys changed, or the
// real signing keychain's size or modification time did, saying which on
// stderr. Then it removes the root.
func Main(m *testing.M) {
	g, err := install()
	if err != nil {
		fmt.Fprintf(os.Stderr, "testguard: %v\n", err)
		os.Exit(1)
	}
	passed := m.Run() == 0
	if escaped := g.finish(); escaped && passed {
		os.Exit(1)
	}
}

// guard is the isolation Main installs, and what it checks once the tests
// have run.
type guard struct {
	// root is the throwaway folder the home and the stubs are in.
	root  string
	stubs stubs
	dials *dialGuard
	// real is what the real Mac held of press's as the tests began.
	real watchers
}

// install isolates the process as Main says, having first noted what the real
// Mac holds of press's.
func install() (*guard, error) {
	home, _ := os.UserHomeDir()
	root, err := os.MkdirTemp("", "testguard-")
	if err != nil {
		return nil, fmt.Errorf("create a throwaway root: %w", err)
	}
	g := &guard{
		root:  root,
		dials: newDialGuard(os.TempDir()),
		real:  watchReal(home, os.Getenv),
	}
	if err := g.isolate(); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	return g, nil
}

func (g *guard) isolate() error {
	stubs, err := writeStubs(filepath.Join(g.root, "bin"), filepath.Join(g.root, "stub-runs"))
	if err != nil {
		return err
	}
	g.stubs = stubs
	home := filepath.Join(g.root, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		return fmt.Errorf("create the throwaway home: %w", err)
	}
	if err := isolateEnv(home, stubs.dir); err != nil {
		return err
	}
	return g.dials.install(http.DefaultTransport)
}

// finish removes the root, and reports whether the tests reached past their
// isolation, saying how where they did.
func (g *guard) finish() (escaped bool) {
	escapes := slices.Concat(g.stubs.runs(), g.dials.escapes(), g.real.changes())
	if err := os.RemoveAll(g.root); err != nil {
		fmt.Fprintf(os.Stderr, "testguard: %v\n", err)
	}
	if len(escapes) == 0 {
		return false
	}
	fmt.Fprint(os.Stderr, report(escapes))
	return true
}

// report says how the tests reached past their isolation, a line each.
func report(escapes []string) string {
	var b strings.Builder
	b.WriteString("testguard: the tests reached past their isolation, so the run fails even if every test passed:\n")
	for _, escape := range escapes {
		b.WriteString("  " + escape + "\n")
	}
	b.WriteString("Inject what a test needs instead: see Test isolation in CLAUDE.md.\n")
	return b.String()
}
