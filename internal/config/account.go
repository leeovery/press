package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// The rules account.toml is held to.
var (
	teamRule     = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	keyIDRule    = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	issuerRule   = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	workflowRule = regexp.MustCompile(`\.ya?ml$`)
)

// Account is account.toml: facts about the Apple and GitHub accounts press
// releases for, the same on every Mac.
type Account struct {
	// Path is the file read.
	Path string
	// Team is the team every signature is checked to be of, and Xcode
	// archives for.
	Team string
	// DeveloperID and Development are the kinds of identity press signs
	// with: Mac software shipped outside the App Store, and App Store builds.
	DeveloperID, Development string
	ASC                      ASCKey
	// Tap is the Homebrew tap a formula or cask is written to, nil where the
	// account names none.
	Tap *Tap
}

// ASCKey is the App Store Connect team key press notarises, archives,
// uploads and asks Apple's API with.
type ASCKey struct {
	KeyID, Issuer string
	// Path is the .p8.
	Path string
}

// Tap is a Homebrew tap and the workflow there that writes a formula or cask,
// started by a repository_dispatch of Event.
type Tap struct {
	Repo, Workflow, Event string
}

// LoadAccount reads account.toml in the config folder dir, its ~/ paths read
// as home. It's required: without it, press says what to write.
func LoadAccount(dir, home string) (Account, error) {
	path := filepath.Join(dir, "account.toml")
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Account{}, noAccount(dir, path)
	}
	if err != nil {
		return Account{}, configError(path+": can't be read: "+err.Error(), "")
	}
	d, root, err := parse(path, text)
	if err != nil {
		return Account{}, err
	}
	root.only("schema", "apple", "app_store_connect", "tap")
	checkSchema2(d, root, "account.toml")
	apple := root.sub("apple")
	apple.only("team", "developer_id", "development")
	a := Account{
		Path:        path,
		Team:        apple.str("team"),
		DeveloperID: apple.optStr("developer_id", "Developer ID Application"),
		Development: apple.optStr("development", "Apple Development"),
	}
	asc := root.sub("app_store_connect")
	asc.only("key_id", "issuer", "key")
	a.ASC = ASCKey{KeyID: asc.str("key_id"), Issuer: asc.str("issuer"), Path: asc.optStr("key", "")}
	if t, ok := root.optSub("tap"); ok {
		t.only("repo", "workflow", "event")
		a.Tap = &Tap{Repo: t.str("repo"), Workflow: t.optStr("workflow", "write-formula.yml"), Event: t.optStr("event", "write-formula")}
	}
	if d.err != nil {
		return Account{}, d.err
	}
	a.check(d, home)
	if d.err != nil {
		return Account{}, d.err
	}
	return a, nil
}

// check refuses an account whose team, key or tap can't be what they say,
// and finds the key where Apple keeps it unless it's given.
func (a *Account) check(d *doc, home string) {
	if !teamRule.MatchString(a.Team) {
		d.fail("apple.team must be a team ID, as ABCDE12345")
	}
	if !keyIDRule.MatchString(a.ASC.KeyID) {
		d.fail("app_store_connect.key_id must be an App Store Connect key ID, as KEY1234567")
	}
	if !issuerRule.MatchString(a.ASC.Issuer) {
		d.fail("app_store_connect.issuer must be the key's issuer ID, a lower-case UUID, as App Store Connect shows it")
	}
	if a.ASC.Path == "" {
		a.ASC.Path = "~/.appstoreconnect/private_keys/AuthKey_" + a.ASC.KeyID + ".p8"
	}
	a.ASC.Path = absolute(d, "app_store_connect.key", a.ASC.Path, home)
	if a.Tap != nil && !isRepo(a.Tap.Repo) {
		d.fail("tap.repo must be a repository, as owner/name")
	}
	if a.Tap != nil && !workflowRule.MatchString(a.Tap.Workflow) {
		d.fail("tap.workflow must name a workflow's file, ending .yml or .yaml")
	}
}

// TapFor is the tap o is written to and how: the account's, at o's repo
// where it names another. A project with a tap output fails without the
// account's [tap].
func (a Account) TapFor(o TapOutput) (Tap, error) {
	if a.Tap == nil {
		return Tap{}, configError(
			a.Path+" has no [tap] saying how to tell a Homebrew tap, and .press.toml ships a "+string(o.Kind),
			"add [tap] to it, with repo = \"owner/homebrew-tap\"",
		)
	}
	t := *a.Tap
	if o.Repo != "" {
		t.Repo = o.Repo
	}
	return t, nil
}

// noAccount says what's missing where there's no account.toml: the Python
// press's config, where that's there instead.
func noAccount(dir, path string) error {
	if _, err := os.Stat(filepath.Join(dir, "config.toml")); err == nil {
		return configError(
			dir+" has config.toml, the Python press's config, and no account.toml",
			"press 2 reads account.toml and machine.toml (docs/phase-2-plan.md §2.2, §2.3)",
		)
	}
	return configError(
		"press has no account config at "+path,
		"write one with schema = 2, [apple] team, and [app_store_connect] key_id and issuer (docs/phase-2-plan.md §2.2); PRESS_CONFIG_DIR names another folder",
	)
}

// checkSchema2 refuses a file that doesn't say schema = 2, as account.toml
// and machine.toml must.
func checkSchema2(d *doc, root table, file string) {
	schema, given := root.integer("schema")
	switch {
	case d.err != nil:
	case !given:
		d.failFix(file+" says schema = 2 at its top", "schema is required")
	case schema > 2:
		d.failFix("brew upgrade leeovery/tools/press", "schema %d is newer than this press reads (1 and 2)", schema)
	case schema != 2:
		d.fail("schema must be 2")
	}
}

// absolute is p, key's value, with ~/ read as home, refused where it's then
// not absolute.
func absolute(d *doc, key, p, home string) string {
	full, ok := expand(p, home)
	if !ok {
		d.fail("%s must be an absolute path, or one from ~/", key)
	}
	return full
}
