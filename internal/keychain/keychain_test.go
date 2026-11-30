package keychain_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
	"github.com/leeovery/press/internal/shell"
)

const fix = "kit status apple-signing says what's wrong, and kit apply puts it right"

// mac is a Mac's signing keychain and password file, for runnertest's
// scripts to name, and the small binary its trials sign a copy of.
type mac struct {
	machine config.Machine
	trial   string
}

// trialBytes are the trial program's.
const trialBytes = "a small binary\n"

func newMac(t *testing.T) mac {
	t.Helper()
	home := t.TempDir()
	m := config.Machine{
		Keychain:         filepath.Join(home, "signing.keychain-db"),
		PasswordVariable: "APPLE_SIGNING_PASSWORD",
		PasswordFile:     filepath.Join(home, ".secrets.zsh"),
		Fixes:            config.Fixes{Signing: fix},
	}
	write(t, m.Keychain, "keychain")
	write(t, m.PasswordFile, "export APPLE_SIGNING_PASSWORD=file-pw\n")
	trial := filepath.Join(home, "true")
	write(t, trial, trialBytes)
	return mac{machine: m, trial: trial}
}

// opens is a password opening the keychain: which, tried checks.
func (m mac) opens() runnertest.Answer {
	return runnertest.Answer{Argv: []string{"security", "unlock-keychain", m.machine.Keychain}}
}

// refuses is a password not opening the keychain.
func (m mac) refuses() runnertest.Answer {
	a := m.opens()
	a.Result = runner.Result{Code: 51, Stderr: "security: SecKeychainUnlock: The user name or passphrase you entered is not correct."}
	return a
}

// tried fails t unless the keychain was tried with each of passwords, in
// order, each on stdin, a line, and never on the command line.
func tried(t *testing.T, fake *runnertest.Fake, passwords ...string) {
	t.Helper()
	var got []string
	for _, c := range fake.Ran() {
		if c.Name != "security" || c.Args[0] != "unlock-keychain" {
			continue
		}
		got = append(got, c.Input)
		if slices.ContainsFunc(passwords, func(pw string) bool { return slices.Contains(c.Args, pw) }) || !c.Secret {
			t.Errorf("ran %q, secret %v, want the password off the command line, and the command secret", c.Args, c.Secret)
		}
	}
	want := make([]string, len(passwords))
	for i, pw := range passwords {
		want[i] = pw + "\n"
	}
	if !slices.Equal(got, want) {
		t.Errorf("tried the keychain with %q on stdin, want %q", got, want)
	}
}

func (m mac) readFile(password string) runnertest.Answer {
	script := "source " + shell.Quote(m.machine.PasswordFile) + ` && print -rn -- "${APPLE_SIGNING_PASSWORD-}"`
	return runnertest.Answer{Argv: []string{"zsh", "-fc", script}, Result: runner.Result{Stdout: password}}
}

func (m mac) searchList(first string) runnertest.Answer {
	return runnertest.Answer{
		Argv:   []string{"security", "list-keychains", "-d", "user"},
		Result: runner.Result{Stdout: "    \"" + first + "\"\n    \"/Users/someone/Library/Keychains/login.keychain-db\"\n"},
	}
}

func (m mac) keychain(r runner.Runner, env string) *keychain.Keychain {
	return keychain.New(r, getenv(env), m.machine, m.trial)
}

func getenv(password string) func(string) string {
	return func(name string) string {
		if name == "APPLE_SIGNING_PASSWORD" {
			return password
		}
		return ""
	}
}

func TestUnlock_TheEnvironmentsPasswordFirst(t *testing.T) {
	t.Parallel()
	m := newMac(t)
	fake := runnertest.New(t, m.opens(), m.searchList(m.machine.Keychain))
	k := m.keychain(fake, "env-pw")

	if err := k.Unlock(t.Context()); err != nil {
		t.Fatalf("Unlock() error = %v", err)
	}
	if err := k.Unlock(t.Context()); err != nil {
		t.Errorf("Unlock() again error = %v, want nothing run, and nil", err)
	}
	tried(t, fake, "env-pw")
}

func TestUnlock_ThenTheFilesWhereItDiffers(t *testing.T) {
	t.Parallel()
	m := newMac(t)
	fake := runnertest.New(t, m.refuses(), m.readFile("file-pw"), m.opens(), m.searchList(m.machine.Keychain))

	if err := m.keychain(fake, "stale-pw").Unlock(t.Context()); err != nil {
		t.Errorf("Unlock() with a stale environment's password error = %v, want the file's to open it", err)
	}
	tried(t, fake, "stale-pw", "file-pw")
}

func TestUnlock_TheFileOnceWhereItIsTheSame(t *testing.T) {
	t.Parallel()
	m := newMac(t)
	fake := runnertest.New(t, m.refuses(), m.readFile("pw"))

	err := m.keychain(fake, "pw").Unlock(t.Context())

	refused(t, err, "the signing keychain doesn't open with APPLE_SIGNING_PASSWORD, the environment's or the file's", fix)
	tried(t, fake, "pw")
}

func TestUnlock_TheFileIsReadOnlyWhereTheEnvironmentsPasswordFails(t *testing.T) {
	t.Parallel()
	m := newMac(t)
	fake := runnertest.New(t, m.readFile("file-pw"), m.opens(), m.searchList(m.machine.Keychain))

	if err := m.keychain(fake, "").Unlock(t.Context()); err != nil {
		t.Errorf("Unlock() with no environment's password error = %v, want the file's to open it", err)
	}
	tried(t, fake, "file-pw")
}

func TestUnlock_ThePasswordNeverReachesTheLog(t *testing.T) {
	t.Parallel()
	m := newMac(t)
	fake := runnertest.New(t, m.refuses(), m.readFile("file-pw"), m.opens(), m.searchList(m.machine.Keychain))
	log := logs.New(io.Discard, nil)
	path := filepath.Join(t.TempDir(), "press.log")
	if err := log.Open(path, logs.AnnounceNothing, []string{"check"}); err != nil {
		t.Fatal(err)
	}

	if err := m.keychain(runner.WithLog(fake, log), "env-pw").Unlock(t.Context()); err != nil {
		t.Fatalf("Unlock() error = %v", err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}

	written := read(t, path)
	if strings.Contains(written, "env-pw") || strings.Contains(written, "file-pw") {
		t.Errorf("the log holds a password:\n%s", written)
	}
	if !strings.Contains(written, "$ security … (secret)") || !strings.Contains(written, "$ zsh … (secret)") {
		t.Errorf("the log doesn't say the secret commands ran:\n%s", written)
	}
}

func TestUnlock_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		env     string
		arrange func(t *testing.T, m *mac) []runnertest.Answer
		want    func(m mac) string
	}{
		{
			name: "no keychain",
			env:  "env-pw",
			arrange: func(t *testing.T, m *mac) []runnertest.Answer {
				t.Helper()
				m.machine.Keychain = filepath.Join(t.TempDir(), "none.keychain-db")
				return nil
			},
			want: func(m mac) string { return "there's no signing keychain at " + m.machine.Keychain },
		},
		{
			name: "neither password",
			arrange: func(_ *testing.T, m *mac) []runnertest.Answer {
				return []runnertest.Answer{m.readFile("")}
			},
			want: func(m mac) string {
				return "APPLE_SIGNING_PASSWORD isn't set, nor in " + m.machine.PasswordFile + ", so the signing keychain can't be unlocked"
			},
		},
		{
			name: "no password, and no file",
			arrange: func(_ *testing.T, m *mac) []runnertest.Answer {
				m.machine.PasswordFile = ""
				return nil
			},
			want: func(mac) string { return "APPLE_SIGNING_PASSWORD isn't set, so the signing keychain can't be unlocked" },
		},
		{
			name: "the wrong password",
			env:  "env-pw",
			arrange: func(_ *testing.T, m *mac) []runnertest.Answer {
				return []runnertest.Answer{m.refuses(), m.readFile("file-pw"), m.refuses()}
			},
			want: func(mac) string {
				return "the signing keychain doesn't open with APPLE_SIGNING_PASSWORD, the environment's or the file's"
			},
		},
		{
			name: "not first on the search list",
			env:  "env-pw",
			arrange: func(_ *testing.T, m *mac) []runnertest.Answer {
				return []runnertest.Answer{m.opens(), m.searchList("/Users/someone/Library/Keychains/login.keychain-db")}
			},
			want: func(mac) string {
				return "the signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names"
			},
		},
		{
			name: "no search list",
			env:  "env-pw",
			arrange: func(_ *testing.T, m *mac) []runnertest.Answer {
				failed := runnertest.Answer{Argv: []string{"security", "list-keychains", "-d", "user"}, Result: runner.Result{Code: 1, Stderr: "security: SecKeychainCopySearchList: failed"}}
				return []runnertest.Answer{m.opens(), failed}
			},
			want: func(mac) string {
				return "security can't list the keychains: security: SecKeychainCopySearchList: failed"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newMac(t)
			fake := runnertest.New(t, tt.arrange(t, &m)...)

			err := m.keychain(fake, tt.env).Unlock(t.Context())

			refused(t, err, tt.want(m), fix)
		})
	}
}

func TestUnlock_WithNoFixOfMachinesTheFixIsThePageSettingTheKeychainUp(t *testing.T) {
	t.Parallel()
	m := newMac(t)
	m.machine.Fixes = config.Fixes{}
	m.machine.Keychain = filepath.Join(t.TempDir(), "none.keychain-db")

	err := m.keychain(runnertest.New(t), "env-pw").Unlock(t.Context())

	refused(t, err, "there's no signing keychain at "+m.machine.Keychain,
		"set the signing keychain up as https://github.com/leeovery/press/blob/main/docs/signing-keychain.md says")
}

func TestOne_SignsByTheOneIdentitysHash(t *testing.T) {
	t.Parallel()
	mac := fakemac.New(t, t.TempDir())
	k := fakeKeychain(mac)

	id, err := k.One(t.Context(), "Developer ID Application", fakemac.Team)

	want := keychain.Identity{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Keychain: mac.Keychain.Path}
	if err != nil || id != want {
		t.Errorf("One(Developer ID Application) = %+v, %v, want %+v", id, err, want)
	}
}

func TestOne_AppleDevelopmentsTeamIsItsCertificates(t *testing.T) {
	t.Parallel()
	mac := fakemac.New(t, t.TempDir())
	k := fakeKeychain(mac)

	id, err := k.One(t.Context(), "Apple Development", fakemac.Team)

	if err != nil || id.SHA1 != fakemac.DevelopmentSHA1 {
		t.Errorf("One(Apple Development) = %+v, %v, want %s, its certificate of team %s, though its name says FGHIJ67890", id, err, fakemac.DevelopmentSHA1, fakemac.Team)
	}
}

func TestOne_FindsItOnce(t *testing.T) {
	t.Parallel()
	mac := fakemac.New(t, t.TempDir())
	k := fakeKeychain(mac)

	first, err := k.One(t.Context(), "Developer ID Application", fakemac.Team)
	if err != nil {
		t.Fatal(err)
	}
	again, err := k.One(t.Context(), "Developer ID Application", fakemac.Team)

	if err != nil || again != first || len(mac.Argvs("security")) != 4 {
		t.Errorf("One() again = %+v, %v, after %d security commands, want %+v and the 4 the first ran", again, err, len(mac.Argvs("security")), first)
	}
}

func TestOne_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		identities []fakemac.Identity
		wantWhat   string
		wantFix    string
	}{
		{
			name:       "none",
			identities: []fakemac.Identity{{SHA1: fakemac.DevelopmentSHA1, Name: fakemac.DevelopmentName, Team: fakemac.Team}},
			wantWhat:   "the signing keychain has no valid Developer ID Application identity to sign with",
			wantFix:    fix,
		},
		{
			name: "two",
			identities: []fakemac.Identity{
				{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Team: fakemac.Team},
				{SHA1: "3333333333333333333333333333333333333333", Name: fakemac.DeveloperIDName, Team: fakemac.Team},
			},
			wantWhat: "the signing keychain has 2 valid Developer ID Application identities, and press signs with one",
			wantFix:  "remove all but one from it; " + fix,
		},
		{
			name:       "another team's",
			identities: []fakemac.Identity{{SHA1: fakemac.DeveloperIDSHA1, Name: "Developer ID Application: Other Ltd (ZZZZZ99999)", Team: "ZZZZZ99999"}},
			wantWhat:   "the signing keychain's Developer ID Application identity, Developer ID Application: Other Ltd (ZZZZZ99999), is of team ZZZZZ99999, not ABCDE12345, as account.toml says",
			wantFix:    fix,
		},
		{
			name:       "no team its certificate names",
			identities: []fakemac.Identity{{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName}},
			wantWhat:   "the signing keychain's Developer ID Application identity, " + fakemac.DeveloperIDName + ", is of team none its certificate names, not ABCDE12345, as account.toml says",
			wantFix:    fix,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mac := fakemac.New(t, t.TempDir())
			mac.Keychain.Identities = tt.identities

			_, err := fakeKeychain(mac).One(t.Context(), "Developer ID Application", fakemac.Team)

			refused(t, err, tt.wantWhat, tt.wantFix)
		})
	}
}

// signer is codesign signing a trial copy, noting what the copy held.
type signer struct {
	c    runner.Command
	held string
	mode os.FileMode
}

func (s *signer) Run(_ context.Context, c runner.Command) runner.Result {
	s.c = c
	copied := c.Args[len(c.Args)-1]
	data, err := os.ReadFile(copied)
	info, serr := os.Stat(copied)
	if err != nil || serr != nil {
		return runner.Result{Code: 1, Stderr: copied + ": No such file or directory"}
	}
	s.held, s.mode = string(data), info.Mode().Perm()
	return runner.Result{}
}

func TestIdentities_ASecurityThatCantListThemSaysTheFix(t *testing.T) {
	t.Parallel()
	mac := fakemac.New(t, t.TempDir())
	mac.On(fakemac.Argv("security", "find-identity"), fakemac.Gives(runner.Result{Code: 1, Stderr: "security: SecKeychainSearchCreate: failed"}))

	_, err := fakeKeychain(mac).Identities(t.Context(), "Developer ID Application")

	refused(t, err, "security can't list the signing keychain's identities: security: SecKeychainSearchCreate: failed", fix)
}

func TestCertificateTeam_ASecurityThatCantFindItSaysTheFix(t *testing.T) {
	t.Parallel()
	mac := fakemac.New(t, t.TempDir())
	mac.On(fakemac.Argv("security", "find-certificate"), fakemac.Gives(runner.Result{Code: 44, Stderr: "security: SecKeychainSearchCopyNext: The specified item could not be found in the keychain."}))
	id := keychain.Identity{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Keychain: mac.Keychain.Path}

	_, err := fakeKeychain(mac).CertificateTeam(t.Context(), id)

	refused(t, err, "security can't find the certificate of "+fakemac.DeveloperIDName+": security: SecKeychainSearchCopyNext: The specified item could not be found in the keychain.", fix)
}

func TestTrySigning_SignsACopyOfASmallBinaryWithin30Seconds(t *testing.T) {
	t.Parallel()
	scratch := t.TempDir()
	id := keychain.Identity{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Keychain: "/Users/someone/Library/Keychains/signing.keychain-db"}
	s := &signer{}

	if err := newMac(t).keychain(s, "").TrySigning(t.Context(), id, scratch); err != nil {
		t.Fatalf("TrySigning() error = %v", err)
	}

	want := []string{"--force", "--timestamp=none", "--keychain", id.Keychain, "--sign", id.SHA1, filepath.Join(scratch, "true")}
	if s.c.Name != "codesign" || !slices.Equal(s.c.Args, want) || s.c.Timeout.Seconds() != 30 {
		t.Errorf("the trial signing ran %v, within %v, want codesign %q within 30s", s.c, s.c.Timeout, want)
	}
	if s.held != trialBytes || s.mode != 0o755 {
		t.Errorf("the trial copy held %q, mode %v, want the trial program's bytes, %q, runnable", s.held, s.mode, trialBytes)
	}
	if _, err := os.Stat(filepath.Join(scratch, "true")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("TrySigning() left its trial copy: %v", err)
	}
}

func TestTrySigning_ATimeoutMeansADialog(t *testing.T) {
	t.Parallel()
	trial(t, runner.Result{Code: runner.CodeTimedOut, Stderr: "codesign didn't finish within 30 seconds"},
		"codesign didn't sign a trial copy with "+fakemac.DeveloperIDName+" within 30 seconds: macOS is likely asking on the Mac's screen to let codesign use the signing keychain's key",
		"security set-key-partition-list lets it, with no dialog; "+fix)
}

func TestTrySigning_ALockedKeyMeansThePartitionList(t *testing.T) {
	t.Parallel()
	trial(t, runner.Result{Code: 1, Stderr: "/tmp/true: errSecInternalComponent"},
		"codesign can't use the "+fakemac.DeveloperIDName+" key in the signing keychain (errSecInternalComponent): its partition list likely doesn't let codesign use it with no dialog, which a session over SSH can't show",
		"security set-key-partition-list lets it; "+fix)
}

func TestTrySigning_AnyOtherFailureSaysWhatCodesignSaid(t *testing.T) {
	t.Parallel()
	trial(t, runner.Result{Code: 1, Stderr: "error: The specified item could not be found in the keychain."},
		"codesign can't sign with "+fakemac.DeveloperIDName+": error: The specified item could not be found in the keychain.",
		fix)
}

// trial checks a trial signing coming to res is refused saying what, then
// fix.
func trial(t *testing.T, res runner.Result, what, fix string) {
	t.Helper()
	scratch := t.TempDir()
	id := keychain.Identity{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Keychain: "/Users/someone/Library/Keychains/signing.keychain-db"}
	fake := runnertest.New(t, runnertest.Answer{Argv: []string{"codesign", "--force", "--timestamp=none", "--keychain", id.Keychain, "--sign", id.SHA1, filepath.Join(scratch, "true")}, Result: res})

	err := newMac(t).keychain(fake, "").TrySigning(t.Context(), id, scratch)

	refused(t, err, what, fix)
}

// fakeKeychain is the signing keychain of the fake Mac m, unlocked from the
// environment's password, which signs no trial.
func fakeKeychain(m *fakemac.Mac) *keychain.Keychain {
	machine := config.Machine{Keychain: m.Keychain.Path, PasswordVariable: "APPLE_SIGNING_PASSWORD", Fixes: config.Fixes{Signing: fix}}
	return keychain.New(m, getenv(fakemac.Password), machine, "")
}

// refused checks err is a failure saying what, then fix.
func refused(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
