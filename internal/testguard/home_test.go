package testguard

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestWatchReal_ChangesToTheRealConfig(t *testing.T) {
	t.Parallel()
	account := filepath.Join(configDir, "account.toml")
	machine := filepath.Join(configDir, "machine.toml")
	processes := filepath.Join(configDir, "processes.toml")
	tests := []struct {
		name string
		// files are what the home holds before, by path from it.
		files []string
		// run changes the home at home.
		run  func(t *testing.T, home string)
		want []string
	}{
		{
			name:  "nothing",
			files: []string{account, machine},
			run:   func(*testing.T, string) {},
		},
		{
			name: "account.toml written where there was none",
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, account), "schema = 2\n")
			},
			want: []string{"the real ~/.config/press/account.toml was created"},
		},
		{
			name:  "machine.toml overwritten in place",
			files: []string{account, machine},
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, machine), "schema = 2\n[folders]\n")
			},
			want: []string{"the real ~/.config/press/machine.toml was modified"},
		},
		{
			name:  "account.toml touched",
			files: []string{account},
			run: func(t *testing.T, home string) {
				now := time.Now()
				if err := os.Chtimes(filepath.Join(home, account), now, now); err != nil {
					t.Fatal(err)
				}
			},
			want: []string{"the real ~/.config/press/account.toml was modified"},
		},
		{
			name:  "machine.toml removed",
			files: []string{machine},
			run: func(t *testing.T, home string) {
				if err := os.Remove(filepath.Join(home, machine)); err != nil {
					t.Fatal(err)
				}
			},
			want: []string{"the real ~/.config/press/machine.toml was removed"},
		},
		{
			name:  "processes.toml overwritten in place",
			files: []string{account, machine, processes},
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, processes), "schema = 2\n[go-tool]\n")
			},
			want: []string{"the real ~/.config/press/processes.toml was modified"},
		},
		{
			name:  "only other files",
			files: []string{account},
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, configDir, "config.toml"), "")
				write(t, filepath.Join(home, ".config", "other", "account.toml"), "")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			for _, file := range tt.files {
				write(t, filepath.Join(home, file), "before\n")
			}
			backdate(t, home)
			watched := watchReal(home, noEnv)

			tt.run(t, home)

			if got := watched.changes(); !slices.Equal(got, tt.want) {
				t.Errorf("changes() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWatchReal_ChangesToTheRealConfigThroughLinks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// set links the config, kept in dotfiles, into home.
		set func(t *testing.T, home, dotfiles string)
	}{
		{
			name: "the folder linked in",
			set: func(t *testing.T, home, dotfiles string) {
				symlink(t, filepath.Join(dotfiles, "press"), filepath.Join(home, configDir))
			},
		},
		{
			name: "the file linked in",
			set: func(t *testing.T, home, dotfiles string) {
				symlink(t, filepath.Join(dotfiles, "press", "account.toml"), filepath.Join(home, configDir, "account.toml"))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home, dotfiles := t.TempDir(), t.TempDir()
			account := filepath.Join(dotfiles, "press", "account.toml")
			write(t, account, "schema = 2\n")
			tt.set(t, home, dotfiles)
			backdate(t, dotfiles)
			watched := watchReal(home, noEnv)

			write(t, account, "schema = 2\n[apple]\n")

			want := []string{"the real ~/.config/press/account.toml was modified"}
			if got := watched.changes(); !slices.Equal(got, want) {
				t.Errorf("changes() = %q, want %q", got, want)
			}
		})
	}
}

func TestWatchReal_ChangesToTheRealKeys(t *testing.T) {
	t.Parallel()
	key := filepath.Join(keysDir, "AuthKey_KEY1234567.p8")
	tests := []struct {
		name  string
		files []string
		run   func(t *testing.T, home string)
		want  []string
	}{
		{
			name:  "nothing",
			files: []string{key},
			run:   func(*testing.T, string) {},
		},
		{
			name: "a key put where there was none",
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, key), "a key\n")
			},
			want: []string{
				"the real ~/.appstoreconnect/private_keys was created",
				"the real ~/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8 was created",
			},
		},
		{
			name:  "a key overwritten",
			files: []string{key},
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, key), "another key\n")
			},
			want: []string{"the real ~/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8 was modified"},
		},
		{
			name:  "a key removed",
			files: []string{key},
			run: func(t *testing.T, home string) {
				if err := os.Remove(filepath.Join(home, key)); err != nil {
					t.Fatal(err)
				}
			},
			want: []string{
				"the real ~/.appstoreconnect/private_keys was modified",
				"the real ~/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8 was removed",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			for _, file := range tt.files {
				write(t, filepath.Join(home, file), "before\n")
			}
			backdate(t, home)
			watched := watchReal(home, noEnv)

			tt.run(t, home)

			if got := watched.changes(); !slices.Equal(got, tt.want) {
				t.Errorf("changes() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWatchReal_ChangesToTheRealSigningKeychain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		run  func(t *testing.T, home string)
		want []string
	}{
		{
			name: "nothing",
			run:  func(*testing.T, string) {},
		},
		{
			name: "touched",
			run: func(t *testing.T, home string) {
				now := time.Now()
				if err := os.Chtimes(filepath.Join(home, signingKeychain), now, now); err != nil {
					t.Fatal(err)
				}
			},
			want: []string{"the real ~/Library/Keychains/signing.keychain-db was modified"},
		},
		{
			name: "written",
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, signingKeychain), "a keychain, and longer\n")
			},
			want: []string{"the real ~/Library/Keychains/signing.keychain-db was modified"},
		},
		{
			name: "another keychain written",
			run: func(t *testing.T, home string) {
				write(t, filepath.Join(home, "Library", "Keychains", "login.keychain-db"), "another keychain\n")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			write(t, filepath.Join(home, signingKeychain), "a keychain\n")
			backdate(t, home)
			watched := watchReal(home, noEnv)

			tt.run(t, home)

			if got := watched.changes(); !slices.Equal(got, tt.want) {
				t.Errorf("changes() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWatchReal_ChangesWherePressConfigDirPutsTheConfig(t *testing.T) {
	t.Parallel()
	elsewhere := t.TempDir()
	write(t, filepath.Join(elsewhere, "account.toml"), "schema = 2\n")
	backdate(t, elsewhere)
	watched := watchReal(t.TempDir(), func(key string) string {
		return map[string]string{"PRESS_CONFIG_DIR": elsewhere}[key]
	})

	write(t, filepath.Join(elsewhere, "account.toml"), "schema = 2\n[apple]\n")
	write(t, filepath.Join(elsewhere, "machine.toml"), "schema = 2\n")

	want := []string{
		"the real " + filepath.ToSlash(filepath.Join(elsewhere, "account.toml")) + " was modified",
		"the real " + filepath.ToSlash(filepath.Join(elsewhere, "machine.toml")) + " was created",
	}
	if got := watched.changes(); !slices.Equal(got, want) {
		t.Errorf("changes() = %q, want %q", got, want)
	}
}

func TestWatchReal_NoHomeWatchesNothing(t *testing.T) {
	t.Parallel()
	if got := watchReal("", noEnv); len(got) > 0 {
		t.Errorf("watchReal() with no home watches %d places, want none", len(got))
	}
}

func TestWatchReal_ARelativeConfigDirIsNoneTestguardCanKnow(t *testing.T) {
	t.Parallel()
	got := watchReal("", func(key string) string { return map[string]string{"PRESS_CONFIG_DIR": "press"}[key] })
	if len(got) > 0 {
		t.Errorf("watchReal() watches %d places, want none: a relative folder leads wherever press runs", len(got))
	}
}

// noEnv is an environment without a variable set.
func noEnv(string) string { return "" }

// write writes content to a file at path, creating its folders.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// symlink links path to target, creating path's folders.
func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// backdate sets everything under dir as last modified an hour ago, so a change
// in the same tick as it was written still moves its time: everything but a
// link, which can't be set without setting where it leads.
func backdate(t *testing.T, dir string) {
	t.Helper()
	then := time.Now().Add(-time.Hour)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return err
		}
		return os.Chtimes(path, then, then)
	})
	if err != nil {
		t.Fatal(err)
	}
}
