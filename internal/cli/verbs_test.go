package cli_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/cli"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

func TestRun_CheckRunsTheChecksOnTheMac(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	m := fakemac.New(t, home)
	m.On(fakemac.Argv("codesign", "--force", "--timestamp=none"), fakemac.Gives(runner.Result{}))
	config := filepath.Join(home, ".config", "press")
	writeFile(t, filepath.Join(config, "account.toml"), "schema = 2\n[apple]\nteam = \"ABCDE12345\"\n[app_store_connect]\nkey_id = \"KEY1234567\"\nissuer = \"00000000-0000-0000-0000-000000000000\"\n")
	writeFile(t, filepath.Join(config, "machine.toml"), "schema = 2\n[folders]\ncache = \"~/cache\"\nlogs = \"~/logs\"\n")
	env := map[string]string{"APPLE_SIGNING_PASSWORD": fakemac.Password, "PATH": "/usr/bin"}
	trial := filepath.Join(t.TempDir(), "true")
	writeFile(t, trial, "a small binary\n")
	writeFile(t, filepath.Join(home, ".appstoreconnect", "private_keys", "AuthKey_KEY1234567.p8"), "a made-up key\n")
	var out, errOut bytes.Buffer

	code := cli.Run(t.Context(), cli.Process{
		Args:         []string{"check"},
		Getenv:       func(name string) string { return env[name] },
		Home:         home,
		Temp:         t.TempDir(),
		Dir:          t.TempDir(),
		Stdout:       &out,
		Stderr:       &errOut,
		Zone:         time.UTC,
		Runner:       m,
		Finder:       m,
		Alive:        func(int) bool { return false },
		TrialProgram: trial,
	})

	want := []string{
		"the Mac",
		"  signing keychain  opens, first on the search list",
		"  Developer ID      Example Ltd (ABCDE12345)",
		"  codesign          signs with it, asking nothing",
		"  notarytool        signs in with App Store Connect key KEY1234567",
	}
	if got := strings.Split(strings.TrimRight(errOut.String(), "\n"), "\n"); code != 0 || !slices.Equal(got, want) {
		t.Errorf("press check = %d, saying\n%s\nwant 0, saying\n%s", code, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	logs, err := filepath.Glob(filepath.Join(home, "logs", "press-check-*.log"))
	if err != nil || len(logs) != 1 {
		t.Errorf("press check logged to %q, want one press-check log in the machine's logs folder", logs)
	}
	if got := m.Withheld(); !slices.Equal(got, []string{"APPLE_SIGNING_PASSWORD"}) {
		t.Errorf("press check withheld %q from its commands, want the signing keychain's password variable", got)
	}
}

// plainRunner is a runner that can't withhold a variable from what it runs.
type plainRunner struct{ ran *[]runner.Command }

func (r plainRunner) Run(_ context.Context, c runner.Command) runner.Result {
	*r.ran = append(*r.ran, c)
	return runner.Result{}
}

func TestRun_ARunnerThatCantWithholdThePasswordRunsNothing(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	config := filepath.Join(home, ".config", "press")
	writeFile(t, filepath.Join(config, "account.toml"), "schema = 2\n[apple]\nteam = \"ABCDE12345\"\n[app_store_connect]\nkey_id = \"KEY1234567\"\nissuer = \"00000000-0000-0000-0000-000000000000\"\n")
	writeFile(t, filepath.Join(config, "machine.toml"), "schema = 2\n[folders]\ncache = \"~/cache\"\nlogs = \"~/logs\"\n")
	var ran []runner.Command
	var out, errOut bytes.Buffer

	code := cli.Run(t.Context(), cli.Process{
		Args:   []string{"check"},
		Getenv: func(string) string { return "" },
		Home:   home,
		Temp:   t.TempDir(),
		Dir:    t.TempDir(),
		Stdout: &out,
		Stderr: &errOut,
		Zone:   time.UTC,
		Runner: plainRunner{ran: &ran},
		Alive:  func(int) bool { return false },
	})

	want := "press: press's runner, cli_test.plainRunner, can't withhold APPLE_SIGNING_PASSWORD from the commands it runs\n" +
		"fix: run press as built from cmd/press, whose runner withholds it\n"
	if code != 1 || errOut.String() != want || len(ran) != 0 {
		t.Errorf("press check with a runner that can't withhold = %d, saying %q, having run %q, want 1, saying %q, having run nothing", code, errOut.String(), ran, want)
	}
}

func TestWithheld_RefusesARunnerThatCantWithhold(t *testing.T) {
	t.Parallel()
	var ran []runner.Command

	got, err := cli.Withheld(plainRunner{ran: &ran}, "APPLE_SIGNING_PASSWORD")

	e, isFailure := errors.AsType[*failure.Error](err)
	if got != nil || !errors.Is(err, cli.ErrCantWithhold) || !isFailure || e.Fix != "run press as built from cmd/press, whose runner withholds it" {
		t.Errorf("Withheld(a runner without Withhold) = %v, %v, want a refusal saying how to put it right", got, err)
	}
}

func TestWithheld_TheRealRunnersCommandsDontInheritThePassword(t *testing.T) {
	t.Parallel()
	exec := runner.Exec{Env: []string{"PATH=/usr/bin", "APPLE_SIGNING_PASSWORD=pw", "HOME=/Users/someone"}}

	withheld, err := cli.Withheld(exec, "APPLE_SIGNING_PASSWORD")

	got, ok := withheld.(runner.Exec)
	if err != nil || !ok || !slices.Equal(got.Env, []string{"PATH=/usr/bin", "HOME=/Users/someone"}) {
		t.Errorf("Withheld(Exec, APPLE_SIGNING_PASSWORD) = %#v, %v, want an Exec without the password", withheld, err)
	}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
