package cli_test

import (
	"bytes"
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/asc/asctest"
	"github.com/leeovery/press/internal/cli"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/shell"
)

// ferryApp is Ferry's app in App Store Connect.
const ferryApp = "1234567890"

// bench is a Mac press releases on, through cli.Run as main runs it: a
// fake Mac whose repository is the project's, an App Store Connect holding
// Ferry's app, and account.toml, machine.toml and internal/config's example
// processes.toml in ~/.config/press.
type bench struct {
	m *fakemac.Mac
	s *asctest.Server
	// env is press's environment, beyond the signing keychain's password
	// and the PATH.
	env map[string]string
	// temp is the temporary folder press is given.
	temp string
	// trial is the small binary press signs a copy of to prove it signs.
	trial string
}

// newBench is a Mac for t, its account's tap the fake Mac's.
func newBench(t *testing.T) *bench {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	s := asctest.New(t)
	s.AddApp("com.example.ferry", ferryApp)
	config := filepath.Join(m.Home, ".config", "press")
	writeFile(t, filepath.Join(config, "account.toml"), "schema = 2\n\n[apple]\nteam = \""+fakemac.Team+"\"\n\n"+
		"[app_store_connect]\nkey_id = \""+s.Key.KeyID+"\"\nissuer = \""+s.Key.Issuer+"\"\n\n"+
		"[tap]\nurl = \""+m.Tap.URL+"\"\n")
	key, err := os.ReadFile(s.Key.Path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(m.Home, ".appstoreconnect", "private_keys", "AuthKey_"+s.Key.KeyID+".p8"), string(key))
	writeFile(t, filepath.Join(config, "machine.toml"), "schema = 2\n\n[folders]\ncache = \"~/cache\"\nlogs = \"~/logs\"\n")
	processes, err := os.ReadFile(filepath.Join("..", "config", "testdata", "processes.toml"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(config, "processes.toml"), string(processes))
	trial := filepath.Join(t.TempDir(), "true")
	if err := fakemac.WriteBuilt(trial, fakemac.Built{Archs: []string{"arm64", "x86_64"}}); err != nil {
		t.Fatal(err)
	}
	return &bench{m: m, s: s, env: map[string]string{}, temp: t.TempDir(), trial: trial}
}

// press runs press with args in the project's checkout, and is the code it
// exits with and what it wrote to stdout and stderr.
func (b *bench) press(ctx context.Context, args ...string) (code int, stdout, stderr string) {
	var errOut bytes.Buffer
	code, stdout = b.pressInto(ctx, &errOut, args...)
	return code, stdout, errOut.String()
}

// pressInto runs press as press does, saying what it says on stderr, and is
// the code it exits with and what it wrote to stdout.
func (b *bench) pressInto(ctx context.Context, stderr io.Writer, args ...string) (code int, stdout string) {
	vars := map[string]string{"APPLE_SIGNING_PASSWORD": fakemac.Password, "PATH": "/usr/bin:/bin"}
	maps.Copy(vars, b.env)
	var out bytes.Buffer
	code = cli.Run(ctx, cli.Process{
		Args:         args,
		Getenv:       func(name string) string { return vars[name] },
		Home:         b.m.Home,
		Temp:         b.temp,
		Dir:          b.m.Repo.Root,
		Stdout:       &out,
		Stderr:       stderr,
		Zone:         time.UTC,
		Runner:       b.m,
		Finder:       b.m,
		HTTP:         b.s.HTTP,
		ASCBase:      b.s.Base,
		TrialProgram: b.trial,
		Alive:        func(int) bool { return false },
		PID:          4242,
	})
	return code, out.String()
}

// cache is the machine's cache folder, where each project's work folder
// and kept releases are.
func (b *bench) cache() string { return filepath.Join(b.m.Home, "cache") }

// kept are the names of what's kept of name's version v, sorted.
func (b *bench) kept(t *testing.T, name, v string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(b.cache(), name, v))
	if err != nil {
		t.Fatalf("nothing kept of %s %s: %v", name, v, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// scratch is a folder os.MkdirTemp names, its random part.
var scratch = regexp.MustCompile(`(certificates|press-check|press-trial|press-gatekeeper|press-ditto|press-served|press-upload)-[0-9]+`)

// argvs are each command press ran, a line each as a shell reads it, the
// Mac's home said as ~, press's temporary folder as $TMPDIR, and the random
// part of a scratch folder's name as *.
func (b *bench) argvs() []string {
	var lines []string
	for _, argv := range b.m.Argvs("") {
		lines = append(lines, b.line(argv))
	}
	return lines
}

// line is argv as argvs says it.
func (b *bench) line(argv []string) string {
	line := shell.Join(argv)
	line = strings.ReplaceAll(line, b.temp, "$TMPDIR")
	line = strings.ReplaceAll(line, b.m.Home, "~")
	return scratch.ReplaceAllString(line, "$1-*")
}
