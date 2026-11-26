package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

const account = `# press's account config.
schema = 2

[apple]
team = "ABCDE12345"
developer_id = "Developer ID Application"
development = "Apple Development"

[app_store_connect]
key_id = "KEY1234567"
issuer = "00000000-0000-0000-0000-000000000000"
key = "~/keys/AuthKey_KEY1234567.p8"

[tap]
repo = "example/homebrew-tools"
workflow = "write-formula.yml"
event = "write-formula"
`

func TestLoadAccount_ReadsEveryKey(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "account.toml"), account)

	got, err := config.LoadAccount(dir, home)

	if err != nil {
		t.Fatalf("LoadAccount() error = %v", err)
	}
	want := config.Account{
		Path:        filepath.Join(dir, "account.toml"),
		Team:        "ABCDE12345",
		DeveloperID: "Developer ID Application",
		Development: "Apple Development",
		ASC:         config.ASCKey{KeyID: "KEY1234567", Issuer: "00000000-0000-0000-0000-000000000000", Path: filepath.Join(home, "keys/AuthKey_KEY1234567.p8")},
	}
	if got.Tap == nil || *got.Tap != (config.Tap{Repo: "example/homebrew-tools", Workflow: "write-formula.yml", Event: "write-formula"}) {
		t.Errorf("LoadAccount() tap = %+v, want example/homebrew-tools's write-formula.yml on write-formula", got.Tap)
	}
	got.Tap = nil
	if got != want {
		t.Errorf("LoadAccount() = %+v, want %+v", got, want)
	}
}

func TestLoadAccount_DefaultsWhatItCan(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "account.toml"), "schema = 2\n[apple]\nteam = \"ABCDE12345\"\n[app_store_connect]\nkey_id = \"KEY1234567\"\nissuer = \"00000000-0000-0000-0000-000000000000\"\n[tap]\nrepo = \"example/homebrew-tools\"\n")

	got, err := config.LoadAccount(dir, home)

	if err != nil {
		t.Fatalf("LoadAccount() error = %v", err)
	}
	if got.DeveloperID != "Developer ID Application" || got.Development != "Apple Development" {
		t.Errorf("LoadAccount() kinds = %q, %q, want Apple's", got.DeveloperID, got.Development)
	}
	if got.Tap == nil || got.Tap.Workflow != "write-formula.yml" || got.Tap.Event != "write-formula" {
		t.Errorf("LoadAccount() tap = %+v, want write-formula.yml on write-formula", got.Tap)
	}
}

func TestLoadAccount_TheKeyDefaultsToApplesPath(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "account.toml"), strings.Replace(account, "key = \"~/keys/AuthKey_KEY1234567.p8\"\n", "", 1))

	got, err := config.LoadAccount(dir, home)

	if err != nil {
		t.Fatalf("LoadAccount() error = %v", err)
	}
	if want := filepath.Join(home, ".appstoreconnect/private_keys/AuthKey_KEY1234567.p8"); got.ASC.Path != want {
		t.Errorf("LoadAccount() key = %s, want %s", got.ASC.Path, want)
	}
}

func TestLoadAccount_NoneSaysWhatToWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	_, err := config.LoadAccount(dir, t.TempDir())

	configRefusal(t, err,
		"press has no account config at "+filepath.Join(dir, "account.toml"),
		"write one with schema = 2, [apple] team, and [app_store_connect] key_id and issuer (docs/phase-2-plan.md §2.2); PRESS_CONFIG_DIR names another folder")
}

func TestLoadAccount_ConfigTomlAloneSaysItIsThePythonPresss(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "config.toml"), "[signing]\n")

	_, err := config.LoadAccount(dir, t.TempDir())

	configRefusal(t, err,
		dir+" has config.toml, the Python press's config, and no account.toml",
		"press 2 reads account.toml and machine.toml (docs/phase-2-plan.md §2.2, §2.3)")
}

func TestLoadAccount_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		text     string
		wantWhat string
		wantFix  string
	}{
		{name: "team", text: strings.Replace(account, `"ABCDE12345"`, `"example"`, 1), wantWhat: "apple.team must be a team ID, as ABCDE12345"},
		{name: "key ID", text: strings.Replace(account, `"KEY1234567"`, `"key1"`, 1), wantWhat: "app_store_connect.key_id must be an App Store Connect key ID, as KEY1234567"},
		{name: "the placeholder left", text: strings.Replace(account, `"KEY1234567"`, `"NEWKEYID"`, 1), wantWhat: "app_store_connect.key_id must be an App Store Connect key ID, as KEY1234567"},
		{name: "issuer", text: strings.Replace(account, `"00000000-0000-0000-0000-000000000000"`, `"example"`, 1), wantWhat: "app_store_connect.issuer must be the key's issuer ID, a lower-case UUID, as App Store Connect shows it"},
		{name: "an upper-case issuer", text: strings.Replace(account, `"00000000-0000-0000-0000-000000000000"`, `"0000000A-0000-0000-0000-000000000000"`, 1), wantWhat: "app_store_connect.issuer must be the key's issuer ID, a lower-case UUID, as App Store Connect shows it"},
		{name: "repo", text: strings.Replace(account, `"example/homebrew-tools"`, `"homebrew-tools"`, 1), wantWhat: "tap.repo must be a repository, as owner/name"},
		{name: "a repo that climbs out of a path", text: strings.Replace(account, `"example/homebrew-tools"`, `"../.."`, 1), wantWhat: "tap.repo must be a repository, as owner/name"},
		{name: "workflow", text: strings.Replace(account, `"write-formula.yml"`, `"write-formula"`, 1), wantWhat: "tap.workflow must name a workflow's file, ending .yml or .yaml"},
		{name: "a relative key", text: strings.Replace(account, `"~/keys/AuthKey_KEY1234567.p8"`, `"AuthKey.p8"`, 1), wantWhat: "app_store_connect.key must be an absolute path, or one from ~/"},
		{name: "no issuer", text: strings.Replace(account, "issuer = \"00000000-0000-0000-0000-000000000000\"\n", "", 1), wantWhat: "app_store_connect.issuer is required"},
		{name: "no team", text: strings.Replace(account, "team = \"ABCDE12345\"\n", "", 1), wantWhat: "apple.team is required"},
		{name: "no apple", text: "schema = 2\n[app_store_connect]\nkey_id = \"KEY1234567\"\nissuer = \"00000000-0000-0000-0000-000000000000\"\n", wantWhat: "apple is required"},
		{name: "no tap repo", text: strings.Replace(account, "repo = \"example/homebrew-tools\"\n", "", 1), wantWhat: "tap.repo is required"},
		{name: "unknown key", text: account + "title = \"x\"\n", wantWhat: "unknown key tap.title"},
		{name: "a key of the wrong type", text: strings.Replace(account, `key_id = "KEY1234567"`, "key_id = 3", 1), wantWhat: "app_store_connect.key_id must be a string, not empty"},
		{name: "no schema", text: strings.Replace(account, "schema = 2\n", "", 1), wantWhat: "schema is required", wantFix: "account.toml says schema = 2 at its top"},
		{name: "schema 1", text: strings.Replace(account, "schema = 2", "schema = 1", 1), wantWhat: "schema must be 2"},
		{name: "schema 3", text: strings.Replace(account, "schema = 2", "schema = 3", 1), wantWhat: "schema 3 is newer than this press reads (1 and 2)", wantFix: "brew upgrade leeovery/tools/press"},
		{name: "not TOML", text: "[apple\n", wantWhat: "isn't TOML: line 2: expected '.' or ']' to end table name, but got '\\n' instead"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write(t, filepath.Join(dir, "account.toml"), tt.text)

			_, err := config.LoadAccount(dir, t.TempDir())

			configRefusal(t, err, filepath.Join(dir, "account.toml")+": "+tt.wantWhat, tt.wantFix)
		})
	}
}

func TestAccount_TapForAnOutput(t *testing.T) {
	t.Parallel()
	a := config.Account{Path: "/Users/someone/.config/press/account.toml", Tap: &config.Tap{Repo: "example/homebrew-tools", Workflow: "write-formula.yml", Event: "write-formula"}}

	if got, err := a.TapFor(config.TapOutput{Kind: config.TapKindFormula, Token: "kit"}); err != nil || got != *a.Tap {
		t.Errorf("TapFor(kit's formula) = %+v, %v, want the account's tap", got, err)
	}
	got, err := a.TapFor(config.TapOutput{Kind: config.TapKindCask, Token: "kit", Repo: "example/homebrew-other"})
	if want := (config.Tap{Repo: "example/homebrew-other", Workflow: "write-formula.yml", Event: "write-formula"}); err != nil || got != want {
		t.Errorf("TapFor(a cask in another tap) = %+v, %v, want %+v", got, err, want)
	}
}

func TestAccount_TapForNeedsTheAccountsTap(t *testing.T) {
	t.Parallel()
	a := config.Account{Path: "/Users/someone/.config/press/account.toml"}

	_, err := a.TapFor(config.TapOutput{Kind: config.TapKindFormula, Token: "kit", Repo: "example/homebrew-other"})

	configRefusal(t, err,
		"/Users/someone/.config/press/account.toml has no [tap] saying how to tell a Homebrew tap, and .press.toml ships a formula",
		`add [tap] to it, with repo = "owner/homebrew-tap"`)
}

func TestDir_IsPressConfigDirsElseTheConfigFolder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		given string
		want  string
	}{
		{name: "the default", want: "/Users/someone/.config/press"},
		{name: "another folder", given: "/tmp/press-config", want: "/tmp/press-config"},
		{name: "one from ~/", given: "~/press", want: "/Users/someone/press"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(name string) string {
				if name == "PRESS_CONFIG_DIR" {
					return tt.given
				}
				return ""
			}
			if got := config.Dir(getenv, "/Users/someone"); got != tt.want {
				t.Errorf("Dir(PRESS_CONFIG_DIR=%q) = %s, want %s", tt.given, got, tt.want)
			}
		})
	}
}

// configRefusal checks err is a config error saying what, then fix.
func configRefusal(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.Kind != failure.KindConfig {
		t.Fatalf("error = %v, want a config error", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
