package codesign_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/runner"
)

// entitlements are the entitlements a part is signed with, as a project's
// file holds them.
const entitlements = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>com.apple.security.cs.allow-jit</key>
    <true/>
</dict>
</plist>
`

// signer signs on m with its Developer ID identity, of its team.
func signer(m *fakemac.Mac) codesign.Signer {
	return codesign.Signer{
		R:        m,
		Identity: keychain.Identity{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Keychain: m.Keychain.Path},
		Team:     fakemac.Team,
		Temp:     m.Home,
	}
}

// unlocked is a Mac whose signing keychain security has unlocked, as press
// does before it signs, so its codesign can use the keychain's key.
func unlocked(t *testing.T) *fakemac.Mac {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	if res := m.Run(t.Context(), runner.Command{Name: "security", Args: []string{"unlock-keychain", "-p", fakemac.Password, m.Keychain.Path}}); !res.OK() {
		t.Fatalf("security unlock-keychain = %+v", res)
	}
	return m
}

// binary writes a binary built for a chip at path, unsigned.
func binary(t *testing.T, path string) {
	t.Helper()
	if err := fakemac.WriteBuilt(path, fakemac.Built{Archs: []string{"arm64"}}); err != nil {
		t.Fatal(err)
	}
}

// app lays out an app at path, unsigned, whose Info.plist names it
// identifier.
func app(t *testing.T, path, identifier string) {
	t.Helper()
	write(t, filepath.Join(path, "Contents", "Info.plist"), `{"CFBundleIdentifier": "`+identifier+`"}`)
	binary(t, filepath.Join(path, "Contents", "MacOS", strings.TrimSuffix(filepath.Base(path), ".app")))
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// signs are the argv of each codesign --sign m ran.
func signs(m *fakemac.Mac) [][]string {
	return slices.DeleteFunc(m.Argvs("codesign"), func(argv []string) bool { return !slices.Contains(argv, "--sign") })
}

func TestSign_SignsWithTheRuntimeTheTimestampAndTheKeychainsIdentity(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		timestamp    codesign.Timestamp
		entitlements bool
		wantFlags    []string
	}{
		{name: "a release's", timestamp: codesign.TimestampSecure, wantFlags: []string{"--timestamp"}},
		{name: "--dev's", timestamp: codesign.TimestampNone, wantFlags: []string{"--timestamp=none"}},
		{name: "with entitlements", timestamp: codesign.TimestampSecure, entitlements: true, wantFlags: []string{"--timestamp"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := unlocked(t)
			bin, file := filepath.Join(m.Home, "kit"), filepath.Join(m.Home, "kit.entitlements")
			binary(t, bin)
			write(t, file, entitlements)
			c := codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}
			if tt.entitlements {
				c.Entitlements = file
			}

			err := signer(m).Sign(t.Context(), c, tt.timestamp)

			want := slices.Concat([]string{"codesign", "--force", "--options", "runtime"}, tt.wantFlags, []string{"--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, "--identifier", "com.example.kit.cli"})
			if tt.entitlements {
				want = append(want, "--entitlements", file)
			}
			want = append(want, bin)
			if got := signs(m); err != nil || !slices.EqualFunc(got, [][]string{want}, slices.Equal) {
				t.Errorf("Sign(%s) = %v, signing %q, want %q", tt.name, err, got, want)
			}
		})
	}
}

func TestSign_ABundleIsSignedAsItsInfoPlistNamesItOnceThatsTheConfigs(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	kit := filepath.Join(m.Home, "kit.app")
	app(t, kit, "com.example.kit")

	err := signer(m).Sign(t.Context(), codesign.Code{Path: kit, Identifier: "com.example.kit"}, codesign.TimestampSecure)

	want := [][]string{{"codesign", "--force", "--options", "runtime", "--timestamp", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, kit}}
	if got := signs(m); err != nil || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Sign(kit.app) = %v, signing %q, want %q", err, got, want)
	}
}

func TestSign_ABundlesIdentifierMustBeTheConfigs(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	kit := filepath.Join(m.Home, "kit.app")
	app(t, kit, "com.example.other")

	err := signer(m).Sign(t.Context(), codesign.Code{Path: kit, Identifier: "com.example.kit"}, codesign.TimestampSecure)

	e, ok := errors.AsType[*failure.Error](err)
	if want := kit + "'s Info.plist names it com.example.other, not com.example.kit, as .press.toml says"; !ok || e.What != want {
		t.Errorf("Sign() of an app named otherwise = %v, want %q", err, want)
	}
	if got := signs(m); len(got) != 0 {
		t.Errorf("Sign() of an app named otherwise signed %q, want nothing", got)
	}
}

func TestSign_CodesignThatCantUseTheKeySaysWhatLetsIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)

	err := signer(m).Sign(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "codesign couldn't sign "+bin+": "+bin+": errSecInternalComponent" ||
		e.Fix != "the signing keychain may have locked again, and running press again unlocks it; or macOS may be asking on the Mac's screen to let codesign use its key, and security set-key-partition-list lets codesign use it with no dialog" {
		t.Errorf("Sign() with a key codesign can't use = %#v", err)
	}
}

func TestSign_AnotherFailureSaysNothingOfTheKey(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)
	m.On(fakemac.Argv("codesign", "--force"), fakemac.Gives(runner.Result{Code: 1, Stderr: bin + ": main executable failed strict validation"}))

	err := signer(m).Sign(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "codesign couldn't sign "+bin+": "+bin+": main executable failed strict validation" || e.Fix != "" {
		t.Errorf("Sign() codesign refuses = %#v, want codesign's words and no fix", err)
	}
}

func TestSign_EntitlementsPressCantReadAreRefusedFirst(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// lay lays out the entitlements file at path.
		lay      func(t *testing.T, path string)
		wantWhat func(path, bin string) string
		wantFix  string
	}{
		{
			name: "a file that isn't there",
			lay:  func(*testing.T, string) {},
			wantWhat: func(path, bin string) string {
				return "there are no entitlements at " + path + " for " + bin
			},
			wantFix: ".press.toml gives the entitlements file's path in the repository: put the file there, or give the path it's at",
		},
		{
			name: "a file press can't read",
			lay: func(t *testing.T, path string) {
				t.Helper()
				write(t, path, entitlements)
				if err := os.Chmod(path, 0o000); err != nil {
					t.Fatal(err)
				}
			},
			wantWhat: func(path, bin string) string {
				return "can't read the entitlements for " + bin + ": open " + path + ": permission denied"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := unlocked(t)
			bin, file := filepath.Join(m.Home, "kit"), filepath.Join(m.Home, "kit.entitlements")
			binary(t, bin)
			tt.lay(t, file)

			err := signer(m).Sign(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli", Entitlements: file}, codesign.TimestampSecure)

			e, ok := errors.AsType[*failure.Error](err)
			if want := tt.wantWhat(file, bin); !ok || e.What != want || e.Fix != tt.wantFix {
				t.Errorf("Sign() with entitlements in %s = %#v, want %q, fix %q", tt.name, err, want, tt.wantFix)
			}
			if got := signs(m); len(got) != 0 {
				t.Errorf("Sign() with entitlements in %s ran %q, want no codesign", tt.name, got)
			}
		})
	}
}

func TestProblems_EntitlementsThatArentThereAreRefused(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	bin, file := filepath.Join(m.Home, "kit"), filepath.Join(m.Home, "kit.entitlements")
	binary(t, bin)
	if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.kit.cli", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, SHA1: fakemac.DeveloperIDSHA1, Runtime: true, Timestamp: true}); err != nil {
		t.Fatal(err)
	}

	_, err := signer(m).Problems(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli", Entitlements: file}, codesign.TimestampSecure)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || !errors.Is(err, fs.ErrNotExist) || e.What != "there are no entitlements at "+file+" for "+bin {
		t.Errorf("Problems() with no entitlements file = %#v", err)
	}
}

func TestProblems_EachProblemASignatureCheckFinds(t *testing.T) {
	t.Parallel()
	release := fakemac.Signature{Identifier: "com.example.kit.cli", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, SHA1: fakemac.DeveloperIDSHA1, Runtime: true, Timestamp: true}
	without := func(change func(*fakemac.Signature)) *fakemac.Signature {
		sig := release
		change(&sig)
		return &sig
	}
	tests := []struct {
		name string
		// sig is the binary's signature, nil for none.
		sig *fakemac.Signature
		// entitlements is what the file .press.toml names holds, "" for no file.
		entitlements string
		timestamp    codesign.Timestamp
		want         []string
	}{
		{name: "signed as .press.toml says", sig: &release},
		{name: "unsigned", want: []string{"its signature doesn't verify: BIN: code object is not signed at all"}},
		{name: "as another identifier", sig: without(func(s *fakemac.Signature) { s.Identifier = "com.example.other" }), want: []string{"not signed as com.example.kit.cli"}},
		{name: "with no timestamp", sig: without(func(s *fakemac.Signature) { s.Timestamp = false }), want: []string{"no secure timestamp"}},
		{name: "with no timestamp, for --dev", sig: without(func(s *fakemac.Signature) { s.Timestamp = false }), timestamp: codesign.TimestampNone},
		{name: "without the entitlements given", sig: &release, entitlements: entitlements, want: []string{"its entitlements aren't .press.toml's"}},
		{
			name: "with other entitlements",
			sig: without(func(s *fakemac.Signature) {
				s.Entitlements = "<dict><key>com.apple.security.automation.apple-events</key><true/></dict>"
			}),
			entitlements: entitlements,
			want:         []string{"its entitlements aren't .press.toml's"},
		},
		{
			name: "with entitlements none are given",
			sig: without(func(s *fakemac.Signature) {
				s.Entitlements = "<dict><key>com.apple.security.cs.allow-jit</key><true/></dict>"
			}),
			want: []string{"it has entitlements .press.toml doesn't give it"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			bin := filepath.Join(m.Home, "kit")
			binary(t, bin)
			if tt.sig != nil {
				if err := fakemac.Sign(bin, *tt.sig); err != nil {
					t.Fatal(err)
				}
			}
			c := codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}
			if tt.entitlements != "" {
				c.Entitlements = filepath.Join(m.Home, "kit.entitlements")
				write(t, c.Entitlements, tt.entitlements)
			}

			got, err := signer(m).Problems(t.Context(), c, tt.timestamp)

			want := make([]string, len(tt.want))
			for i, w := range tt.want {
				want[i] = strings.ReplaceAll(w, "BIN", bin)
			}
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("Problems() of a binary %s = %q, %v, want %q", tt.name, got, err, want)
			}
		})
	}
}

func TestProblems_AuthorityTeamAndRuntimeAreRead(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)
	if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.kit.cli", Authority: "Developer ID Application: Other Ltd (ZZZZZZZZZZ)", Team: "ZZZZZZZZZZ", SHA1: fakemac.OtherDeveloperIDSHA1, Timestamp: true}); err != nil {
		t.Fatal(err)
	}

	got, err := signer(m).Problems(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	want := []string{"not signed by " + fakemac.DeveloperIDName, "not of team ABCDE12345", "no hardened runtime"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Problems() of a binary another team signed with no runtime = %q, %v, want %q", got, err, want)
	}
}

func TestProblems_EntitlementsCompareAsPlutilLaysThemOut(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	bin, file := filepath.Join(m.Home, "kit"), filepath.Join(m.Home, "kit.entitlements")
	binary(t, bin)
	write(t, file, entitlements)
	c := codesign.Code{Path: bin, Identifier: "com.example.kit.cli", Entitlements: file}
	if err := signer(m).Sign(t.Context(), c, codesign.TimestampSecure); err != nil {
		t.Fatal(err)
	}

	got, err := signer(m).Problems(t.Context(), c, codesign.TimestampSecure)

	shown := m.Run(t.Context(), runner.Command{Name: "codesign", Args: []string{"-d", "--entitlements", "-", "--xml", bin}})
	if shown.Stdout == entitlements {
		t.Fatalf("codesign printed the entitlements as the file lays them out, so this proves nothing")
	}
	if err != nil || len(got) != 0 {
		t.Errorf("Problems() of a binary signed with its file's entitlements = %q, %v, want none", got, err)
	}
}

func TestProblems_ABundleIsVerifiedDeepAndABinaryIsnt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	kit, bin := filepath.Join(m.Home, "kit.app"), filepath.Join(m.Home, "kit")
	app(t, kit, "com.example.kit")
	binary(t, bin)

	_, appErr := signer(m).Problems(t.Context(), codesign.Code{Path: kit, Identifier: "com.example.kit"}, codesign.TimestampSecure)
	_, binErr := signer(m).Problems(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	verified := slices.DeleteFunc(m.Argvs("codesign"), func(argv []string) bool { return !slices.Contains(argv, "--verify") })
	want := [][]string{{"codesign", "--verify", "--strict", "--deep", kit}, {"codesign", "--verify", "--strict", bin}}
	if appErr != nil || binErr != nil || !slices.EqualFunc(verified, want, slices.Equal) {
		t.Errorf("Problems() verified %q (%v, %v), want %q", verified, appErr, binErr, want)
	}
}

func TestProblems_APartThatIsntThere(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	gone := filepath.Join(m.Home, "gone")

	got, err := signer(m).Problems(t.Context(), codesign.Code{Path: gone, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	if want := []string{gone + " isn't there"}; err != nil || !slices.Equal(got, want) || len(m.Commands()) != 0 {
		t.Errorf("Problems() of a part that isn't there = %q, %v, running %d commands, want %q and none", got, err, len(m.Commands()), want)
	}
}

func TestEnsure_SignsOnlyWhatIsntSignedAsTheConfigSays(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)
	c := codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}

	first, firstErr := signer(m).Ensure(t.Context(), c, codesign.TimestampNone)
	again, againErr := signer(m).Ensure(t.Context(), c, codesign.TimestampNone)
	release, releaseErr := signer(m).Ensure(t.Context(), c, codesign.TimestampSecure)

	if firstErr != nil || againErr != nil || releaseErr != nil {
		t.Fatalf("Ensure() = %v, %v, %v", firstErr, againErr, releaseErr)
	}
	if first != codesign.OutcomeSigned || again != codesign.OutcomeAlreadySigned || release != codesign.OutcomeSigned || len(signs(m)) != 2 {
		t.Errorf("Ensure() unsigned, again, then for a release = %v, %v, %v, signing %d times, want Signed, Already signed, Signed and 2", first, again, release, len(signs(m)))
	}
}

func TestEnsure_AFailureClaimsNoOutcome(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)

	got, err := signer(m).Ensure(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	if err == nil || got != codesign.OutcomeUnknown {
		t.Errorf("Ensure() with a key codesign can't use = %v, %v, want an error and no outcome", got, err)
	}
}

func TestCheck_SaysWhatDiffers(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)
	if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.other", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, SHA1: fakemac.DeveloperIDSHA1, Runtime: true}); err != nil {
		t.Fatal(err)
	}

	err := signer(m).Check(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	e, ok := errors.AsType[*failure.Error](err)
	if want := bin + " isn't signed as .press.toml says: not signed as com.example.kit.cli; no secure timestamp"; !ok || e.What != want {
		t.Errorf("Check() = %v, want %q", err, want)
	}
}

func TestProblems_ACertificateOfTheIdentitysNameButNotItsIsAProblem(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)
	renewed := fakemac.Signature{Identifier: "com.example.kit.cli", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, SHA1: fakemac.OtherDeveloperIDSHA1, Runtime: true, Timestamp: true}
	if err := fakemac.Sign(bin, renewed); err != nil {
		t.Fatal(err)
	}

	got, err := signer(m).Problems(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	want := []string{"signed by another certificate named " + fakemac.DeveloperIDName + ": its SHA-1 is " + fakemac.OtherDeveloperIDSHA1 + ", not " + fakemac.DeveloperIDSHA1}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Problems() of a binary signed by another certificate of %s = %q, %v, want %q", fakemac.DeveloperIDName, got, err, want)
	}
}

func TestProblems_ASignatureCarryingNoCertificateIsntTheIdentitys(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)
	if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.kit.cli", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, SHA1: fakemac.DeveloperIDSHA1, Runtime: true, Timestamp: true}); err != nil {
		t.Fatal(err)
	}
	// An ad hoc signature, as codesign extracts it: nothing written, exit 0.
	m.On(fakemac.Argv("codesign", "-d"), func(c runner.Command) runner.Result {
		if strings.HasPrefix(c.Args[1], "--extract-certificates=") {
			return runner.Result{Stderr: "Executable=" + bin + "\n"}
		}
		return m.Simulate(c)
	})

	got, err := signer(m).Problems(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

	if want := []string{"not signed by " + fakemac.DeveloperIDName}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Problems() of a binary whose signature carries no certificate = %q, %v, want %q", got, err, want)
	}
}

func TestLeafSHA1_IsTheSHA1OfTheCertificateItWasSignedWith(t *testing.T) {
	t.Parallel()
	m := unlocked(t)
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)
	if err := signer(m).Sign(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure); err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()

	got, err := codesign.LeafSHA1(t.Context(), m, bin, scratch)

	if err != nil || got != fakemac.DeveloperIDSHA1 {
		t.Errorf("LeafSHA1(a binary press signed) = %q, %v, want the identity's, %s", got, err, fakemac.DeveloperIDSHA1)
	}
	if left, err := os.ReadDir(scratch); err != nil || len(left) != 0 {
		t.Errorf("LeafSHA1() left %v in its scratch folder, %v, want nothing", left, err)
	}
}

func TestLeafSHA1_CodesignFailingIsSaidInPresssWords(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	binary(t, bin)

	_, err := codesign.LeafSHA1(t.Context(), m, bin, t.TempDir())

	if want := "codesign can't read the certificates " + bin + " is signed with: " + bin + ": code object is not signed at all"; err == nil || err.Error() != want {
		t.Errorf("LeafSHA1(an unsigned binary) = %v, want %q", err, want)
	}
}

func TestProblems_CodesignFailingToShowASignatureIsAFailureNotAProblem(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		argv  []string
		wantf string
	}{
		{name: "its details", argv: []string{"codesign", "-dvv"}, wantf: "codesign can't show how %s is signed: codesign broke"},
		{name: "its entitlements", argv: []string{"codesign", "-d", "--entitlements"}, wantf: "codesign can't read the entitlements %s is signed with: codesign broke"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			bin := filepath.Join(m.Home, "kit")
			binary(t, bin)
			if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.kit.cli", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, SHA1: fakemac.DeveloperIDSHA1, Runtime: true, Timestamp: true}); err != nil {
				t.Fatal(err)
			}
			m.On(fakemac.Argv(tt.argv...), fakemac.Gives(runner.Result{Code: 1, Stderr: "codesign broke"}))

			got, err := signer(m).Problems(t.Context(), codesign.Code{Path: bin, Identifier: "com.example.kit.cli"}, codesign.TimestampSecure)

			if want := fmt.Sprintf(tt.wantf, bin); err == nil || err.Error() != want || got != nil {
				t.Errorf("Problems() with codesign failing to read %s = %q, %v, want the failure %q", tt.name, got, err, want)
			}
		})
	}
}
