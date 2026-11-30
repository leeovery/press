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
url = "git@github.com:example/homebrew-tap.git"
formula = "Formula/tools/{token}.rb"
cask = "Casks/{token}.rb"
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
	got.Tap = nil
	if got != want {
		t.Errorf("LoadAccount() = %+v, want %+v", got, want)
	}
}

func TestLoadAccount_ReadsTheTap(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "account.toml"), account)

	got, err := config.LoadAccount(dir, home)

	want := config.Tap{URL: "git@github.com:example/homebrew-tap.git", Formula: "Formula/tools/{token}.rb", Cask: "Casks/{token}.rb"}
	if err != nil || got.Tap == nil || *got.Tap != want {
		t.Errorf("LoadAccount() tap = %+v, %v, want %+v", got.Tap, err, want)
	}
}

func TestLoadAccount_TheTapsPathsDefault(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "account.toml"), strings.Replace(account, "formula = \"Formula/tools/{token}.rb\"\ncask = \"Casks/{token}.rb\"\n", "", 1))

	got, err := config.LoadAccount(dir, home)

	want := config.Tap{URL: "git@github.com:example/homebrew-tap.git", Formula: "Formula/{token}.rb", Cask: "Casks/{token}.rb"}
	if err != nil || got.Tap == nil || *got.Tap != want {
		t.Errorf("LoadAccount() tap = %+v, %v, want %+v", got.Tap, err, want)
	}
}

func TestLoadAccount_TheTapIsOptional(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "account.toml"), account[:strings.Index(account, "[tap]")])

	got, err := config.LoadAccount(dir, home)

	if err != nil || got.Tap != nil {
		t.Errorf("LoadAccount() with no [tap] = %+v, %v, want no tap", got.Tap, err)
	}
}

func TestLoadAccount_TakesEachURLGitClones(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, url string }{
		{name: "ssh, as scp writes it", url: "git@github.com:example/homebrew-tap.git"},
		{name: "ssh", url: "ssh://git@github.com/example/homebrew-tap.git"},
		{name: "https", url: "https://github.com/example/homebrew-tap"},
		{name: "an absolute path", url: "/Users/someone/smoke/homebrew-tap.git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home, dir := t.TempDir(), t.TempDir()
			write(t, filepath.Join(dir, "account.toml"), strings.Replace(account, "git@github.com:example/homebrew-tap.git", tt.url, 1))

			got, err := config.LoadAccount(dir, home)

			if err != nil || got.Tap == nil || got.Tap.URL != tt.url {
				t.Errorf("LoadAccount() of tap.url %s = %+v, %v, want it read", tt.url, got.Tap, err)
			}
		})
	}
}

func TestTap_FileIsTheKindsPathWithTheToken(t *testing.T) {
	t.Parallel()
	tap := config.Tap{URL: "git@github.com:example/homebrew-tap.git", Formula: "Formula/{token}.rb", Cask: "Casks/{token}.rb"}
	tests := []struct {
		kind config.TapKind
		want string
	}{
		{kind: config.TapKindFormula, want: "Formula/kit.rb"},
		{kind: config.TapKindCask, want: "Casks/kit.rb"},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			t.Parallel()
			if got := tap.File(tt.kind, "kit"); got != tt.want {
				t.Errorf("File(%s, kit) = %s, want %s", tt.kind, got, tt.want)
			}
		})
	}
}

func TestTap_NameIsTheURLsLastPartWithoutGit(t *testing.T) {
	t.Parallel()
	tests := []struct{ url, want string }{
		{url: "git@github.com:example/homebrew-tap.git", want: "homebrew-tap"},
		{url: "git@github.com:homebrew-tap.git", want: "homebrew-tap"},
		{url: "ssh://git@github.com/example/homebrew-tap.git", want: "homebrew-tap"},
		{url: "https://github.com/example/homebrew-tap/", want: "homebrew-tap"},
		{url: "/Users/someone/smoke/homebrew-smoke.git", want: "homebrew-smoke"},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()
			if got := (config.Tap{URL: tt.url}).Name(); got != tt.want {
				t.Errorf("Tap{URL: %s}.Name() = %s, want %s", tt.url, got, tt.want)
			}
		})
	}
}

func TestTap_ShownLeavesOutAURLsUserAndPassword(t *testing.T) {
	t.Parallel()
	tests := []struct{ url, want string }{
		{url: "https://someone:secret@git.example.com/example/homebrew-tap.git", want: "https://git.example.com/example/homebrew-tap.git"},
		{url: "https://token@git.example.com/example/homebrew-tap.git", want: "https://git.example.com/example/homebrew-tap.git"},
		{url: "ssh://git@github.com/example/homebrew-tap.git", want: "ssh://github.com/example/homebrew-tap.git"},
		{url: "https://github.com/example/homebrew-tap.git", want: "https://github.com/example/homebrew-tap.git"},
		{url: "git@github.com:example/homebrew-tap.git", want: "git@github.com:example/homebrew-tap.git"},
		{url: "/Users/someone/smoke/homebrew-smoke.git", want: "/Users/someone/smoke/homebrew-smoke.git"},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()
			if got := (config.Tap{URL: tt.url}).Shown(); got != tt.want {
				t.Errorf("Tap{URL: %s}.Shown() = %s, want %s", tt.url, got, tt.want)
			}
		})
	}
}

func TestLoadAccount_DefaultsWhatItCan(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "account.toml"), "schema = 2\n[apple]\nteam = \"ABCDE12345\"\n[app_store_connect]\nkey_id = \"KEY1234567\"\nissuer = \"00000000-0000-0000-0000-000000000000\"\n")

	got, err := config.LoadAccount(dir, home)

	if err != nil {
		t.Fatalf("LoadAccount() error = %v", err)
	}
	if got.DeveloperID != "Developer ID Application" || got.Development != "Apple Development" {
		t.Errorf("LoadAccount() kinds = %q, %q, want Apple's", got.DeveloperID, got.Development)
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
	const (
		url    = "tap.url must be a URL git clones: git@<host>:<path>, ssh://<host>/<path>, https://<host>/<path>, or an absolute path"
		token  = "put {token} where the output's token goes, as Formula/{token}.rb"
		inTap  = "give it relative, inside the tap, with no .. and no glob"
		gone   = "gone: press pushes to the tap itself, from its own clone, so [tap] takes the tap's git URL"
		urlFix = ` with url = "<the tap's git URL>", as url = "git@github.com:owner/homebrew-tap.git"`
		olds   = "tap.repo, tap.workflow and tap.event are "
		clash  = "give each its own path, as Formula/{token}.rb and Casks/{token}.rb"
	)
	noURL := strings.Split(account, "[tap]")[0] + "[tap]\n"
	oldKeys := "repo = \"example/homebrew-tools\"\nworkflow = \"write-formula.yml\"\nevent = \"write-formula\"\n"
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
		{name: "no tap url", text: strings.Replace(account, "url = \"git@github.com:example/homebrew-tap.git\"\n", "", 1), wantWhat: "tap.url is required"},
		{name: "a tap url git doesn't clone", text: strings.Replace(account, `"git@github.com:example/homebrew-tap.git"`, `"example/homebrew-tap"`, 1), wantWhat: url},
		{name: "a tap url of a relative path", text: strings.Replace(account, `"git@github.com:example/homebrew-tap.git"`, `"taps/homebrew-tap.git"`, 1), wantWhat: url},
		{name: "a tap url naming no tap", text: strings.Replace(account, `"git@github.com:example/homebrew-tap.git"`, `"https://github.com/.git"`, 1), wantWhat: `tap.url ends in "", which can't name press's clone of the tap`, wantFix: "end it in the tap's name, as homebrew-tap.git"},
		{name: "a tap url naming its tap ..", text: strings.Replace(account, `"git@github.com:example/homebrew-tap.git"`, `"/Users/someone/.."`, 1), wantWhat: `tap.url ends in "..", which can't name press's clone of the tap`, wantFix: "end it in the tap's name, as homebrew-tap.git"},
		{name: "a formula's path without the token", text: strings.Replace(account, `"Formula/tools/{token}.rb"`, `"Formula/kit.rb"`, 1), wantWhat: "tap.formula must hold {token} exactly once", wantFix: token},
		{name: "a cask's path with the token twice", text: strings.Replace(account, `"Casks/{token}.rb"`, `"Casks/{token}/{token}.rb"`, 1), wantWhat: "tap.cask must hold {token} exactly once", wantFix: token},
		{name: "an absolute path in the tap", text: strings.Replace(account, `"Formula/tools/{token}.rb"`, `"/Formula/{token}.rb"`, 1), wantWhat: "tap.formula is /Formula/{token}.rb, which isn't a path inside the tap", wantFix: inTap},
		{name: "a path climbing out of the tap", text: strings.Replace(account, `"Casks/{token}.rb"`, `"Casks/../../{token}.rb"`, 1), wantWhat: "tap.cask is Casks/../../{token}.rb, which isn't a path inside the tap", wantFix: inTap},
		{name: "a glob in the tap", text: strings.Replace(account, `"Casks/{token}.rb"`, `"Casks/*/{token}.rb"`, 1), wantWhat: "tap.cask is Casks/*/{token}.rb, which isn't a path inside the tap", wantFix: inTap},
		{name: "the tap's repo of old", text: account + "repo = \"example/homebrew-tools\"\n", wantWhat: "tap.repo is " + gone, wantFix: "remove tap.repo"},
		{name: "the tap's workflow of old", text: account + "workflow = \"write-formula.yml\"\n", wantWhat: "tap.workflow is " + gone, wantFix: "remove tap.workflow"},
		{name: "the tap's event of old", text: account + "event = \"write-formula\"\n", wantWhat: "tap.event is " + gone, wantFix: "remove tap.event"},
		{name: "the tap's keys of old, with url", text: account + oldKeys, wantWhat: olds + gone, wantFix: "remove tap.repo, tap.workflow and tap.event"},
		{name: "the tap of old, with no url", text: noURL + oldKeys, wantWhat: olds + gone, wantFix: "replace them" + urlFix},
		{name: "the tap's repo of old, with no url", text: noURL + "repo = \"example/homebrew-tools\"\n", wantWhat: "tap.repo is " + gone, wantFix: "replace it" + urlFix},
		{name: "a formula's path a cask's", text: strings.Replace(account, `"Formula/tools/{token}.rb"`, `"Casks/{token}.rb"`, 1), wantWhat: "tap.formula, Casks/{token}.rb, and tap.cask, Casks/{token}.rb, name one file, as a Mac reads them", wantFix: clash},
		{name: "a formula's path a cask's but for case", text: strings.Replace(account, `"Formula/tools/{token}.rb"`, `"casks/{token}.rb"`, 1), wantWhat: "tap.formula, casks/{token}.rb, and tap.cask, Casks/{token}.rb, name one file, as a Mac reads them", wantFix: clash},
		{name: "a relative key", text: strings.Replace(account, `"~/keys/AuthKey_KEY1234567.p8"`, `"AuthKey.p8"`, 1), wantWhat: "app_store_connect.key must be an absolute path, or one from ~/"},
		{name: "no issuer", text: strings.Replace(account, "issuer = \"00000000-0000-0000-0000-000000000000\"\n", "", 1), wantWhat: "app_store_connect.issuer is required"},
		{name: "no team", text: strings.Replace(account, "team = \"ABCDE12345\"\n", "", 1), wantWhat: "apple.team is required"},
		{name: "no apple", text: "schema = 2\n[app_store_connect]\nkey_id = \"KEY1234567\"\nissuer = \"00000000-0000-0000-0000-000000000000\"\n", wantWhat: "apple is required"},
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

func TestShownPath_IsFromHomeWhereItsUnderIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, path, want string
	}{
		{name: "under the home folder", path: "/Users/someone/home/.config/press/processes.toml", want: "~/.config/press/processes.toml"},
		{name: "elsewhere", path: "/tmp/press-config/processes.toml", want: "/tmp/press-config/processes.toml"},
		{name: "a folder whose name begins as the home's", path: "/Users/someone/homework/processes.toml", want: "/Users/someone/homework/processes.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := config.ShownPath(tt.path, "/Users/someone/home"); got != tt.want {
				t.Errorf("ShownPath(%s) = %s, want %s", tt.path, got, tt.want)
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
