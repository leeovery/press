package config

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The rules account.toml is held to.
var (
	teamRule   = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	keyIDRule  = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	issuerRule = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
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
	// Tap is the Homebrew tap a formula or cask is pushed to, nil where the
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

// Tap is the Homebrew tap a formula or cask is pushed to, from press's own
// clone of it: the URL git clones it from, and where each kind of file
// lives in it, {token} standing for the output's token.
type Tap struct {
	URL           string
	Formula, Cask string
}

// The tap's rules: the URLs git clones a tap from, but an absolute path;
// and the name a URL's last part gives the tap, without .git.
var (
	tapURLRule  = regexp.MustCompile(`^(git@[A-Za-z0-9.-]+:|(ssh|https)://[^/\s]+/)\S+$`)
	tapNameRule = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// tokenPlaceholder is what the output's token fills in a tap's file's path.
const tokenPlaceholder = "{token}"

// readTap reads [tap]: its file's paths Formula/{token}.rb and
// Casks/{token}.rb, unless given.
func readTap(t table) *Tap {
	if old := slices.DeleteFunc(t.keys(), func(key string) bool { return !slices.Contains(oldTapKeys, key) }); len(old) > 0 {
		refuseOldTap(t, old)
	}
	t.only("url", "formula", "cask")
	return &Tap{
		URL:     t.str("url"),
		Formula: t.optStr("formula", "Formula/"+tokenPlaceholder+".rb"),
		Cask:    t.optStr("cask", "Casks/"+tokenPlaceholder+".rb"),
	}
}

// oldTapKeys are [tap]'s keys from when press dispatched the tap's workflow.
var oldTapKeys = []string{"repo", "workflow", "event"}

// refuseOldTap refuses old, the keys t gives from when press dispatched the
// tap's workflow, in the file's order: to be removed where t gives url
// too, else replaced with it.
func refuseOldTap(t table, old []string) {
	names := make([]string, len(old))
	for i, key := range old {
		names[i] = t.name(key)
	}
	listed, are, them := names[0], "is", "it"
	if last := len(names) - 1; last > 0 {
		listed, are, them = strings.Join(names[:last], ", ")+" and "+names[last], "are", "them"
	}
	fix := "replace " + them + ` with url = "<the tap's git URL>", as url = "git@github.com:owner/homebrew-tap.git"`
	if t.has("url") {
		fix = "remove " + listed
	}
	t.d.failFix(fix, "%s %s gone: press pushes to the tap itself, from its own clone, so [tap] takes the tap's git URL", listed, are)
}

// check refuses a tap git can't clone, or press can't name its clone of, a
// file's path that isn't one in the tap, holding the token once, and a
// formula's path that is a cask's.
func (t Tap) check(d *doc) {
	if !tapURLRule.MatchString(t.URL) && !path.IsAbs(t.URL) {
		d.fail("tap.url must be a URL git clones: git@<host>:<path>, ssh://<host>/<path>, https://<host>/<path>, or an absolute path")
		return
	}
	if name := t.Name(); !tapNameRule.MatchString(name) || name == "." || name == ".." {
		d.failFix("end it in the tap's name, as homebrew-tap.git", "tap.url ends in %q, which can't name press's clone of the tap", name)
	}
	checkTapPath(d, "tap.formula", t.Formula)
	checkTapPath(d, "tap.cask", t.Cask)
	if strings.EqualFold(t.Formula, t.Cask) {
		d.failFix("give each its own path, as Formula/"+tokenPlaceholder+".rb and Casks/"+tokenPlaceholder+".rb",
			"tap.formula, %s, and tap.cask, %s, name one file, as a Mac reads them", t.Formula, t.Cask)
	}
}

// checkTapPath refuses key's path, p, where it isn't relative, inside the
// tap, with no .. and no glob, or doesn't hold {token} exactly once.
func checkTapPath(d *doc, key, p string) {
	if !inRepo(p) || strings.ContainsAny(p, "*?[") {
		d.failFix("give it relative, inside the tap, with no .. and no glob", "%s is %s, which isn't a path inside the tap", key, p)
	}
	if strings.Count(p, tokenPlaceholder) != 1 {
		d.failFix("put "+tokenPlaceholder+" where the output's token goes, as Formula/"+tokenPlaceholder+".rb", "%s must hold %s exactly once", key, tokenPlaceholder)
	}
}

// File is the path in the tap of the file of kind that token names.
func (t Tap) File(kind TapKind, token string) string {
	pattern := t.Formula
	if kind == TapKindCask {
		pattern = t.Cask
	}
	return strings.Replace(pattern, tokenPlaceholder, token, 1)
}

// Name is the tap's name, which names press's clone of it: its URL's last
// part, without .git, as homebrew-tap.
func (t Tap) Name() string {
	u := strings.TrimRight(t.URL, "/")
	last := u[strings.LastIndexAny(u, "/:")+1:]
	return strings.TrimSuffix(last, ".git")
}

// Shown is the tap's URL as press says it, ShownURL.
func (t Tap) Shown() string { return ShownURL(t.URL) }

// ShownURL is a git URL, u, as press says it: a URL's user and password,
// which may hold a token, left out. A git@host:path's user is no secret.
func ShownURL(u string) string {
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme == "" || parsed.User == nil {
		return u
	}
	parsed.User = nil
	return parsed.String()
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
		a.Tap = readTap(t)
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
	if a.Tap != nil {
		a.Tap.check(d)
	}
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
