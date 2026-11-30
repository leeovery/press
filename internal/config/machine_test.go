package config_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
)

const machine = `# press's machine config.
schema = 2

[signing]
keychain = "~/Library/Keychains/signing.keychain-db"
password_variable = "APPLE_SIGNING_PASSWORD"
password_file = "~/.secrets.zsh"

[folders]
cache = "/Volumes/Work/press-cache"
logs = "~/Library/Logs/press"

[fixes]
signing = "kit status apple-signing says what's wrong, and kit apply puts it right."
app_store_connect = "kit secret sync writes it from 1Password."
`

func TestLoadMachine_ReadsEveryKey(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "machine.toml"), machine)

	got, err := config.LoadMachine(dir, home)

	if err != nil {
		t.Fatalf("LoadMachine() error = %v", err)
	}
	want := config.Machine{
		Path:             filepath.Join(dir, "machine.toml"),
		Keychain:         filepath.Join(home, "Library/Keychains/signing.keychain-db"),
		PasswordVariable: "APPLE_SIGNING_PASSWORD",
		PasswordFile:     filepath.Join(home, ".secrets.zsh"),
		Cache:            "/Volumes/Work/press-cache",
		Logs:             filepath.Join(home, "Library/Logs/press"),
		Fixes: config.Fixes{
			Signing:         "kit status apple-signing says what's wrong, and kit apply puts it right",
			AppStoreConnect: "kit secret sync writes it from 1Password",
		},
	}
	if got != want {
		t.Errorf("LoadMachine() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadMachine_DefaultsWithoutAFile(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()

	got, err := config.LoadMachine(dir, home)

	if err != nil {
		t.Fatalf("LoadMachine() error = %v", err)
	}
	want := config.Machine{
		Path:             filepath.Join(dir, "machine.toml"),
		Keychain:         filepath.Join(home, "Library/Keychains/signing.keychain-db"),
		PasswordVariable: "APPLE_SIGNING_PASSWORD",
		Cache:            filepath.Join(home, "Library/Caches/press"),
		Logs:             filepath.Join(home, "Library/Logs/press"),
	}
	if got != want {
		t.Errorf("LoadMachine() with no file =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadMachine_DefaultsEachKeyLeftOut(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "machine.toml"), "schema = 2\n[signing]\npassword_variable = \"P12_PASSWORD\"\n")

	got, err := config.LoadMachine(dir, home)

	if err != nil {
		t.Fatalf("LoadMachine() error = %v", err)
	}
	if got.PasswordVariable != "P12_PASSWORD" || got.Keychain != filepath.Join(home, "Library/Keychains/signing.keychain-db") || got.Cache != filepath.Join(home, "Library/Caches/press") {
		t.Errorf("LoadMachine() = %+v, want P12_PASSWORD and every other key's default", got)
	}
}

func TestLoadMachine_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		text     string
		wantWhat string
		wantFix  string
	}{
		{name: "unknown key", text: machine + "\n[extra]\nx = 1\n", wantWhat: "unknown key extra"},
		{name: "unknown key in a table", text: strings.Replace(machine, "[folders]", "[folders]\ntemp = \"/tmp\"", 1), wantWhat: "unknown key folders.temp"},
		{name: "phase 1's notary profile", text: strings.Replace(machine, "[signing]", "[signing]\nnotary_profile = \"press\"", 1), wantWhat: "unknown key signing.notary_profile"},
		{name: "password variable", text: strings.Replace(machine, `"APPLE_SIGNING_PASSWORD"`, `"APPLE-PASSWORD; rm"`, 1), wantWhat: "signing.password_variable must be an environment variable's name, as APPLE_SIGNING_PASSWORD"},
		{name: "relative keychain", text: strings.Replace(machine, `"~/Library/Keychains/signing.keychain-db"`, `"signing.keychain-db"`, 1), wantWhat: "signing.keychain must be an absolute path, or one from ~/"},
		{name: "relative password file", text: strings.Replace(machine, `"~/.secrets.zsh"`, `".secrets.zsh"`, 1), wantWhat: "signing.password_file must be an absolute path, or one from ~/"},
		{name: "relative cache", text: strings.Replace(machine, `"/Volumes/Work/press-cache"`, `"cache"`, 1), wantWhat: "folders.cache must be an absolute path, or one from ~/"},
		{name: "another user's logs", text: strings.Replace(machine, `"~/Library/Logs/press"`, `"~logs"`, 1), wantWhat: "folders.logs must be an absolute path, or one from ~/"},
		{name: "an empty fix", text: strings.Replace(machine, `app_store_connect = "kit secret sync writes it from 1Password."`, `app_store_connect = ""`, 1), wantWhat: "fixes.app_store_connect must be a string, not empty"},
		{name: "no schema", text: strings.Replace(machine, "schema = 2\n", "", 1), wantWhat: "schema is required", wantFix: "add schema = 2 at the top of machine.toml"},
		{name: "not TOML", text: "[signing\n", wantWhat: "isn't TOML: line 2: expected '.' or ']' to end table name, but got '\\n' instead"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write(t, filepath.Join(dir, "machine.toml"), tt.text)

			_, err := config.LoadMachine(dir, t.TempDir())

			configRefusal(t, err, filepath.Join(dir, "machine.toml")+": "+tt.wantWhat, tt.wantFix)
		})
	}
}
