package smoke

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/leeovery/press/internal/config"
)

// Folders are where the smoke test's press keeps releases and writes its
// logs, never the real ones.
type Folders struct {
	Cache, Logs string
}

// Config is how the smoke test's config differs from the real one.
type Config struct {
	Folders Folders
	// NoPasswordFile leaves the password file out, so press can open the
	// signing keychain with the environment's password alone.
	NoPasswordFile bool
	// TapURL, where given, is the account's tap in place of its own: a
	// repository of the smoke test's, its files where press puts them by
	// default, so press pushes to no real tap.
	TapURL string
}

// WriteConfig writes the config folder dir that press runs the smoke test
// with, from the real one, real, its ~/ paths read as home: account.toml
// copied whole, but for its tap where c gives one, and a machine.toml
// with the real signing keychain, password and fixes, but as c says.
func WriteConfig(real, dir, home string, c Config) error {
	if _, err := config.LoadAccount(real, home); err != nil {
		return err
	}
	account, err := accountFile(filepath.Join(real, "account.toml"), c.TapURL)
	if err != nil {
		return err
	}
	m, err := config.LoadMachine(real, home)
	if err != nil {
		return err
	}
	m.Cache, m.Logs = c.Folders.Cache, c.Folders.Logs
	if c.NoPasswordFile {
		m.PasswordFile = ""
	}
	machine, err := machineFile(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "account.toml"), account, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "machine.toml"), machine, 0o600)
}

// accountFile is the account.toml at path, its tap the one at tapURL where
// that's given.
func accountFile(path, tapURL string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("copy the real account.toml: %w", err)
	}
	if tapURL == "" {
		return data, nil
	}
	var account map[string]any
	if _, err := toml.Decode(string(data), &account); err != nil {
		return nil, fmt.Errorf("read the real account.toml: %w", err)
	}
	account["tap"] = map[string]any{"url": tapURL}
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(account); err != nil {
		return nil, fmt.Errorf("write the smoke test's account.toml: %w", err)
	}
	return b.Bytes(), nil
}

// machineFile is machine.toml as press reads m.
func machineFile(m config.Machine) ([]byte, error) {
	type signing struct {
		Keychain         string `toml:"keychain"`
		PasswordVariable string `toml:"password_variable"`
		PasswordFile     string `toml:"password_file,omitempty"`
	}
	type dirs struct {
		Cache string `toml:"cache"`
		Logs  string `toml:"logs"`
	}
	type fixes struct {
		Signing         string `toml:"signing,omitempty"`
		AppStoreConnect string `toml:"app_store_connect,omitempty"`
	}
	file := struct {
		Schema  int     `toml:"schema"`
		Signing signing `toml:"signing"`
		Folders dirs    `toml:"folders"`
		Fixes   fixes   `toml:"fixes"`
	}{
		Schema:  2,
		Signing: signing{Keychain: m.Keychain, PasswordVariable: m.PasswordVariable, PasswordFile: m.PasswordFile},
		Folders: dirs{Cache: m.Cache, Logs: m.Logs},
		Fixes:   fixes{Signing: m.Fixes.Signing, AppStoreConnect: m.Fixes.AppStoreConnect},
	}
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(file); err != nil {
		return nil, fmt.Errorf("write the smoke test's machine.toml: %w", err)
	}
	return b.Bytes(), nil
}

// Env is the environment environ as press runs under the smoke test: its
// config folder dir, and none of press's own variables, nor mint's, which a
// release running the smoke test sets for press's own version, nor git's,
// which would lead the fixture's git to another repository, nor gh's that
// would lead gh to another repository or host; nor the variables withheld.
func Env(environ []string, dir string, withheld ...string) []string {
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(withheld, name) || slices.Contains([]string{"GH_REPO", "GH_HOST"}, name) ||
			strings.HasPrefix(name, "PRESS_") || strings.HasPrefix(name, "MINT_") || strings.HasPrefix(name, "GIT_")
	})
	return append(env, "PRESS_CONFIG_DIR="+dir)
}

// BeforeSchema2 reports whether text, a .press.toml, is in a schema older
// than 2, or gives none: one this press refuses. A file that isn't TOML
// isn't, so reading it fails as press fails it.
func BeforeSchema2(text string) bool {
	var f struct {
		Schema int64 `toml:"schema"`
	}
	_, err := toml.Decode(text, &f)
	return err == nil && f.Schema < 2
}
