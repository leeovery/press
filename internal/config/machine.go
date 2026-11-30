package config

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/leeovery/press/internal/failure"
)

// DefaultPasswordVariable is the variable that holds the signing keychain's
// password where machine.toml names none.
const DefaultPasswordVariable = "APPLE_SIGNING_PASSWORD"

// variableRule is an environment variable's name.
var variableRule = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Machine is machine.toml: what can differ between Macs. Every key has a
// default, so a Mac without the file takes them all.
type Machine struct {
	// Path is the file, read or not.
	Path string
	// Keychain is the signing keychain, unlocked with the password in the
	// variable PasswordVariable names, else the one PasswordFile sets.
	Keychain, PasswordVariable, PasswordFile string
	// Cache holds kept releases, a folder a project; Logs the logs.
	Cache, Logs string
	Fixes       Fixes
}

// Fixes are how this Mac puts each kind of failure right, said as its fix.
type Fixes struct {
	// Signing is said after any failure about the signing keychain or an
	// identity in it.
	Signing string
	// AppStoreConnect is said after any failure reading or signing in with
	// the App Store Connect key.
	AppStoreConnect string
}

// SigningFix is what puts the signing keychain right: given, machine.toml's
// [fixes] signing, else the page that sets one up.
func SigningFix(given string) string {
	return cmp.Or(given, "set the signing keychain up as "+failure.Doc("signing-keychain.md")+" says")
}

// KeyFix is what puts right an App Store Connect key press can't read:
// given, machine.toml's [fixes] app_store_connect, else the page that sets
// one up.
func KeyFix(given string) string {
	return cmp.Or(given, "set the App Store Connect key up as "+failure.Doc("app-store-connect-key.md")+" says")
}

// LoadMachine reads machine.toml in the config folder dir, its ~/ paths read
// as home, taking each key's default where the file, or the key, isn't there.
func LoadMachine(dir, home string) (Machine, error) {
	path := filepath.Join(dir, "machine.toml")
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		text = []byte("schema = 2\n")
	} else if err != nil {
		return Machine{}, configError(path+": can't be read: "+err.Error(), "")
	}
	d, root, err := parse(path, text)
	if err != nil {
		return Machine{}, err
	}
	root.only("schema", "signing", "folders", "fixes")
	checkSchema2(d, root, "machine.toml")
	signing, _ := root.optSub("signing")
	signing.only("keychain", "password_variable", "password_file")
	folders, _ := root.optSub("folders")
	folders.only("cache", "logs")
	fixes, _ := root.optSub("fixes")
	fixes.only("signing", "app_store_connect")
	m := Machine{
		Path:             path,
		Keychain:         signing.optStr("keychain", "~/Library/Keychains/signing.keychain-db"),
		PasswordVariable: signing.optStr("password_variable", DefaultPasswordVariable),
		PasswordFile:     signing.optStr("password_file", ""),
		Cache:            folders.optStr("cache", "~/Library/Caches/press"),
		Logs:             folders.optStr("logs", "~/Library/Logs/press"),
		Fixes: Fixes{
			Signing:         fix(fixes.optStr("signing", "")),
			AppStoreConnect: fix(fixes.optStr("app_store_connect", "")),
		},
	}
	if d.err != nil {
		return Machine{}, d.err
	}
	m.check(d, home)
	if d.err != nil {
		return Machine{}, d.err
	}
	return m, nil
}

// check refuses a variable that can't name one, or a path that's neither
// absolute nor from ~/, reading each from ~/ as home.
func (m *Machine) check(d *doc, home string) {
	if !variableRule.MatchString(m.PasswordVariable) {
		d.fail("signing.password_variable must be an environment variable's name, as APPLE_SIGNING_PASSWORD")
	}
	m.Keychain = absolute(d, "signing.keychain", m.Keychain, home)
	if m.PasswordFile != "" {
		m.PasswordFile = absolute(d, "signing.password_file", m.PasswordFile, home)
	}
	m.Cache = absolute(d, "folders.cache", m.Cache, home)
	m.Logs = absolute(d, "folders.logs", m.Logs, home)
}

// fix is a fix as the config writes it, its closing full stop dropped: it's
// said on the fix line of a failure, which ends with no punctuation.
func fix(s string) string {
	return strings.TrimSuffix(strings.TrimSpace(s), ".")
}
