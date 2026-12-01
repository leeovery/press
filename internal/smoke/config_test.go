//go:build !smoke

package smoke_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/smoke"
)

const account = `schema = 2

[apple]
team = "ABCDE12345"

[app_store_connect]
key_id = "KEY1234567"
issuer = "00000000-0000-0000-0000-000000000000"

[tap]
url = "git@github.com:example/homebrew-tap.git"
formula = "Formula/tools/{token}.rb"
`

const machine = `schema = 2

[signing]
keychain = "~/Library/Keychains/signing.keychain-db"
password_variable = "EXAMPLE_PASSWORD"
password_file = "~/.secrets.zsh"

[folders]
cache = "~/Library/Caches/press"
logs = "~/Library/Logs/press"

[fixes]
signing = "kit status apple-signing says what's wrong, and kit apply puts it right."
app_store_connect = "kit secret sync writes it from 1Password."
`

// realConfig is a config folder holding the files given, by name.
func realConfig(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestWriteConfig_CopiesTheAccountWhole(t *testing.T) {
	t.Parallel()
	home, dir := "/Users/someone", filepath.Join(t.TempDir(), "config")
	real := realConfig(t, map[string]string{"account.toml": account, "machine.toml": machine})

	if err := smoke.WriteConfig(real, dir, home, smoke.Config{Folders: smoke.Folders{Cache: "/tmp/smoke/cache", Logs: "/tmp/smoke/logs"}}); err != nil {
		t.Fatalf("WriteConfig() error = %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "account.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != account {
		t.Errorf("WriteConfig() wrote account.toml\n%s\nwant\n%s", got, account)
	}
}

func TestWriteConfig_PutsTheTapGivenInTheAccountsPlace(t *testing.T) {
	t.Parallel()
	const bare = "/Users/someone/smoke/tap/smoke-tap.git"
	tests := []struct {
		name    string
		account string
	}{
		{name: "the account's tap, its formulas in a folder of their own", account: account},
		{name: "an account with no tap", account: strings.Split(account, "[tap]")[0]},
	}
	tap := config.Tap{URL: bare, Formula: "Formula/{token}.rb", Cask: "Casks/{token}.rb"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home, dir := "/Users/someone", filepath.Join(t.TempDir(), "config")
			real := realConfig(t, map[string]string{"account.toml": tt.account})
			c := smoke.Config{Folders: smoke.Folders{Cache: "/tmp/smoke/cache", Logs: "/tmp/smoke/logs"}, TapURL: bare}

			if err := smoke.WriteConfig(real, dir, home, c); err != nil {
				t.Fatalf("WriteConfig(%s) error = %v", tt.name, err)
			}

			got, err := config.LoadAccount(dir, home)
			if err != nil {
				t.Fatalf("LoadAccount() of what WriteConfig(%s) wrote: error = %v", tt.name, err)
			}
			want, err := config.LoadAccount(real, home)
			if err != nil {
				t.Fatal(err)
			}
			want.Path, want.Tap = got.Path, &tap
			if !reflect.DeepEqual(got, want) {
				t.Errorf("WriteConfig(%s) wrote an account.toml read as %+v, tap %+v; want %+v, tap %+v", tt.name, got, got.Tap, want, tap)
			}
		})
	}
}

func TestWriteConfig_KeepsTheMachinesSigningAndFixesInFoldersOfItsOwn(t *testing.T) {
	t.Parallel()
	home, dir := "/Users/someone", filepath.Join(t.TempDir(), "config")
	real := realConfig(t, map[string]string{"account.toml": account, "machine.toml": machine})
	folders := smoke.Folders{Cache: "/tmp/smoke/cache", Logs: "/tmp/smoke/logs"}

	if err := smoke.WriteConfig(real, dir, home, smoke.Config{Folders: folders}); err != nil {
		t.Fatalf("WriteConfig() error = %v", err)
	}

	got, err := config.LoadMachine(dir, home)
	if err != nil {
		t.Fatalf("LoadMachine() of what WriteConfig wrote: error = %v", err)
	}
	want := config.Machine{
		Path:             filepath.Join(dir, "machine.toml"),
		Keychain:         "/Users/someone/Library/Keychains/signing.keychain-db",
		PasswordVariable: "EXAMPLE_PASSWORD",
		PasswordFile:     "/Users/someone/.secrets.zsh",
		Cache:            folders.Cache,
		Logs:             folders.Logs,
		Fixes: config.Fixes{
			Signing:         "kit status apple-signing says what's wrong, and kit apply puts it right",
			AppStoreConnect: "kit secret sync writes it from 1Password",
		},
	}
	if got != want {
		t.Errorf("WriteConfig() wrote a machine.toml read as %+v, want %+v", got, want)
	}
}

func TestWriteConfig_WithoutAMachineFileTakesItsDefaults(t *testing.T) {
	t.Parallel()
	home, dir := "/Users/someone", filepath.Join(t.TempDir(), "config")
	real := realConfig(t, map[string]string{"account.toml": account})
	folders := smoke.Folders{Cache: "/tmp/smoke/cache", Logs: "/tmp/smoke/logs"}

	if err := smoke.WriteConfig(real, dir, home, smoke.Config{Folders: folders}); err != nil {
		t.Fatalf("WriteConfig() error = %v", err)
	}

	got, err := config.LoadMachine(dir, home)
	if err != nil {
		t.Fatalf("LoadMachine() of what WriteConfig wrote: error = %v", err)
	}
	want := config.Machine{
		Path:             filepath.Join(dir, "machine.toml"),
		Keychain:         "/Users/someone/Library/Keychains/signing.keychain-db",
		PasswordVariable: "APPLE_SIGNING_PASSWORD",
		Cache:            folders.Cache,
		Logs:             folders.Logs,
	}
	if got != want {
		t.Errorf("WriteConfig() wrote a machine.toml read as %+v, want %+v", got, want)
	}
}

func TestWriteConfig_CanLeaveThePasswordFileOut(t *testing.T) {
	t.Parallel()
	home, dir := "/Users/someone", filepath.Join(t.TempDir(), "config")
	real := realConfig(t, map[string]string{"account.toml": account, "machine.toml": machine})
	c := smoke.Config{Folders: smoke.Folders{Cache: "/tmp/smoke/cache", Logs: "/tmp/smoke/logs"}, NoPasswordFile: true}

	if err := smoke.WriteConfig(real, dir, home, c); err != nil {
		t.Fatalf("WriteConfig() error = %v", err)
	}

	got, err := config.LoadMachine(dir, home)
	if err != nil {
		t.Fatalf("LoadMachine() of what WriteConfig wrote: error = %v", err)
	}
	if got.PasswordFile != "" || got.PasswordVariable != "EXAMPLE_PASSWORD" {
		t.Errorf("WriteConfig(NoPasswordFile) wrote password variable %q and file %q, want EXAMPLE_PASSWORD and none", got.PasswordVariable, got.PasswordFile)
	}
}

func TestWriteConfig_NoAccountIsPresssOwnRefusal(t *testing.T) {
	t.Parallel()
	real := realConfig(t, nil)

	err := smoke.WriteConfig(real, filepath.Join(t.TempDir(), "config"), "/Users/someone", smoke.Config{Folders: smoke.Folders{Cache: "/c", Logs: "/l"}})

	fe, ok := errors.AsType[*failure.Error](err)
	if !ok || fe.Kind != failure.KindConfig {
		t.Fatalf("WriteConfig() with no account.toml: error = %v, want press's config refusal", err)
	}
	if want := "press has no account config at " + filepath.Join(real, "account.toml"); fe.What != want {
		t.Errorf("WriteConfig() with no account.toml says %q, want %q", fe.What, want)
	}
}

func TestEnv_LeavesOutWhatWouldLeadPressElsewhere(t *testing.T) {
	t.Parallel()
	environ := []string{
		"HOME=/Users/someone",
		"PATH=/usr/bin:/bin",
		"PRESS_CONFIG_DIR=/Users/someone/.config/press",
		"MINT_NEW_VERSION=1.2.3",
		"MINT_VERSION_TAG=v1.2.3",
		"GIT_DIR=/Users/someone/Code/press/.git",
		"EXAMPLE_PASSWORD=secret",
		"GH_TOKEN=token",
		"GH_REPO=example/other",
		"GH_HOST=github.example.com",
	}

	got := smoke.Env(environ, "/tmp/smoke/config")

	want := []string{
		"HOME=/Users/someone",
		"PATH=/usr/bin:/bin",
		"EXAMPLE_PASSWORD=secret",
		"GH_TOKEN=token",
		"PRESS_CONFIG_DIR=/tmp/smoke/config",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Env() = %q, want %q", got, want)
	}
}

func TestEnv_LeavesOutTheVariablesWithheld(t *testing.T) {
	t.Parallel()
	environ := []string{"HOME=/Users/someone", "EXAMPLE_PASSWORD=secret"}

	got := smoke.Env(environ, "/tmp/smoke/config", "EXAMPLE_PASSWORD")

	want := []string{"HOME=/Users/someone", "PRESS_CONFIG_DIR=/tmp/smoke/config"}
	if !slices.Equal(got, want) {
		t.Errorf("Env(…, EXAMPLE_PASSWORD) = %q, want %q", got, want)
	}
}

func TestBeforeSchema2_IsAFileThisPressRefusesForItsSchema(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, text string
		want       bool
	}{
		{name: "no schema", text: "name = \"kit\"\n", want: true},
		{name: "schema 1", text: "schema = 1\nname = \"kit\"\n", want: true},
		{name: "schema 2", text: "schema = 2\nname = \"kit\"\n"},
		{name: "not TOML", text: "[binary\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := smoke.BeforeSchema2(tt.text); got != tt.want {
				t.Errorf("BeforeSchema2(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}
