package appstore_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/asc/asctest"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/runner"
)

// macLines are what press check says of the Mac of an App Store project.
var macLines = []string{
	"the Mac",
	"  Xcode             Xcode 26.1, Build version 17B55",
	"  Apple's tools     first on xcodebuild's PATH: rsync is /usr/bin/rsync",
	"  App Store key     KEY1234567 signs in to App Store Connect",
	"  signing keychain  opens, first on the search list",
	"  signing           Apple Development: Someone (FGHIJ67890) signs from it, asking nothing",
}

func TestCheck_SaysHowXcodeTheKeyAndTheProjectStand(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, out := newJob(t, m, s, nil)

	if err := pipeline.Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	want := append(slices.Clone(macLines),
		"Ferry",
		"  config            schema 2 from HEAD, aaaaaaa: Ferry.xcodeproj, scheme Ferry; TestFlight, internal testing only",
		"  process           ios-app, from ~/.config/press/processes.toml",
		"    prepare         archive, keep",
		"    publish         testflight",
		"  tag               v{version}",
		"  app               com.example.ferry, team ABCDE12345, app 1234567890 in App Store Connect",
		"  version           1.2, the project's own: a test build, with no tag",
		"  checkout          clean at aaaaaaa",
		"  worktree files    Config/Local.xcconfig, untracked and ignored",
	)
	if got := out.lines(); !slices.Equal(got, want) {
		t.Errorf("Check() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCheck_OfARelease(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, out := newJob(t, m, s, nil)
	j.Version = "1.2.3"

	if err := pipeline.Check(t.Context(), j); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	for _, line := range []string{"  version           1.2.3", "  checkout          clean at aaaaaaa; v1.2.3 is free"} {
		if !out.has(line) {
			t.Errorf("Check() of 1.2.3 said\n%s\nwant %q among it", strings.Join(out.lines(), "\n"), line)
		}
	}
}

func TestCheck_SaysAMissingWorktreeFileBeforeTheTeamItSets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// link, where it's given, is where the file's place links, else
		// nothing is there.
		link              string
		wantWhat, wantFix string
	}{
		{
			name:     "missing",
			wantWhat: "worktree_include lists Config/Local.xcconfig, which isn't in the checkout",
			wantFix:  "the build copies it from the checkout into the worktree, so put it there",
		},
		{
			name:     "a link to nothing",
			link:     "Missing.xcconfig",
			wantWhat: "worktree_include lists Config/Local.xcconfig, a link to Missing.xcconfig, which doesn't resolve from the worktree",
			wantFix:  "link to an absolute path, or to a file the worktree holds",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferry)
			file := filepath.Join(m.Repo.Root, "Config", "Local.xcconfig")
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if tt.link != "" {
				if err := os.Symlink(tt.link, file); err != nil {
					t.Fatal(err)
				}
			}
			j, _ := newJob(t, m, s, nil)
			j.Version = "1.2.3"

			err := pipeline.Check(t.Context(), j)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestCheck_SignsOnlyAScratchFileWithTheDevelopmentIdentity(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	if _, err := appstore.CheckMac(t.Context(), j); err != nil {
		t.Fatalf("CheckMac() error = %v", err)
	}

	signed := m.Argvs("codesign")
	if len(signed) != 1 {
		t.Fatalf("CheckMac() ran codesign %q, want one trial signing", signed)
	}
	want := []string{"codesign", "--force", "--timestamp=none", "--keychain", m.Keychain.Path, "--sign", fakemac.DevelopmentSHA1}
	trial := signed[0][len(signed[0])-1]
	if !slices.Equal(signed[0][:len(want)], want) || len(signed[0]) != len(want)+1 || !strings.HasPrefix(trial, filepath.Join(j.Temp, "press-check-")) {
		t.Errorf("CheckMac() signed %q, want %q and a scratch copy in %s", signed[0], want, j.Temp)
	}
	if left, _ := os.ReadDir(j.Temp); len(left) != 0 {
		t.Errorf("CheckMac() left %d entries in the temporary folder, want the scratch copy gone", len(left))
	}
}

func TestCheck_UnlocksTheSigningKeychainFirst(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	if _, err := appstore.CheckMac(t.Context(), j); err != nil {
		t.Fatalf("CheckMac() error = %v", err)
	}

	calls := m.Argvs("security")
	unlocked := slices.IndexFunc(calls, func(argv []string) bool { return argv[1] == "unlock-keychain" })
	listed := slices.IndexFunc(calls, func(argv []string) bool { return argv[1] == "find-identity" })
	if unlocked < 0 || listed < 0 || unlocked > listed {
		t.Errorf("CheckMac() ran security %q, want the keychain unlocked before its identities are listed", calls)
	}
}

func TestCheck_AnIdentityOnlyInTheLoginKeychainPointsToTheKitStep(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.Keychain.Identities = []fakemac.Identity{{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Team: fakemac.Team}}
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	_, err := appstore.CheckMac(t.Context(), j)

	refusedWith(t, err, "the signing keychain has no valid Apple Development identity to sign with", signingFix)
}

func TestCheck_AKeyCodesignCantUseFailsPointingToTheKitStep(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.On(fakemac.Argv("codesign", "--force", "--timestamp=none"), fakemac.Gives(runner.Result{Code: 1, Stderr: "true: errSecInternalComponent"}))
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	_, err := appstore.CheckMac(t.Context(), j)

	refusedWith(t, err,
		"codesign can't use the Apple Development: Someone (FGHIJ67890) key in the signing keychain (errSecInternalComponent): its partition list likely doesn't let codesign use it with no dialog, which a session over SSH can't show",
		"security set-key-partition-list lets it; "+signingFix)
}

func TestCheck_ReadsTheCheckoutWithItsWorktreeFiles(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	for _, item := range []func(*testing.T, *job.Job) error{checkMac, checkApp} {
		if err := item(t, j); err != nil {
			t.Fatalf("a check item error = %v, want the team Config/Local.xcconfig sets in the checkout", err)
		}
	}

	for _, c := range m.Commands() {
		if c.Name == "xcodebuild" && c.Dir != m.Repo.Root {
			t.Errorf("the check ran %s in %s, want the checkout, %s", c, c.Dir, m.Repo.Root)
		}
	}
}

func TestCheck_NoVersionGivenNorTheProjectsOwnSaysToGiveItToCheck(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.Xcode.Projects["Ferry.xcodeproj"].Targets[0].Version = ""
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferry)

	err := checkApp(t, j)

	refusedWith(t, err, "no version: Ferry.xcodeproj's MARKETING_VERSION is unset, not a version Apple reads, as 1.2 or 1.2.3", "give it, as press check 1.2.3")
}

func checkMac(t *testing.T, j *job.Job) error {
	t.Helper()
	_, err := appstore.CheckMac(t.Context(), j)
	return err
}

func checkApp(t *testing.T, j *job.Job) error {
	t.Helper()
	_, err := appstore.CheckApp(t.Context(), j)
	return err
}

func TestCheck_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		arrange func(*testing.T, *fakemac.Mac, *asctest.Server)
		// wantWhat says <key> for the key's path, and <root> for the
		// checkout's.
		wantWhat string
		wantFix  string
	}{
		{
			name:     "the Command Line Tools alone",
			arrange:  func(_ *testing.T, m *fakemac.Mac, _ *asctest.Server) { m.Xcode.Version = "" },
			wantWhat: "xcodebuild can't run: xcode-select: error: tool 'xcodebuild' requires Xcode, but active developer directory '/Library/Developer/CommandLineTools' is a command line tools instance",
			wantFix:  "an App Store build needs Xcode, not only the Command Line Tools: install it, then sudo xcode-select -s /Applications/Xcode.app",
		},
		{
			name:     "Homebrew's rsync",
			arrange:  func(_ *testing.T, m *fakemac.Mac, _ *asctest.Server) { m.Found["rsync"] = "/opt/homebrew/bin/rsync" },
			wantWhat: `xcodebuild would find rsync /opt/homebrew/bin/rsync, not Apple's, and an export with another fails, "Copy failed"`,
		},
		{
			name: "a key it can't read",
			arrange: func(t *testing.T, _ *fakemac.Mac, s *asctest.Server) {
				t.Helper()
				if err := os.Remove(s.Key.Path); err != nil {
					t.Fatal(err)
				}
			},
			wantWhat: "there's no App Store Connect key to read at <key>",
			wantFix:  keyFix,
		},
		{
			name: "no project",
			arrange: func(t *testing.T, m *fakemac.Mac, _ *asctest.Server) {
				t.Helper()
				if err := os.RemoveAll(filepath.Join(m.Repo.Root, "Ferry.xcodeproj")); err != nil {
					t.Fatal(err)
				}
			},
			wantWhat: "<root> has no Ferry.xcodeproj, which .press.toml's xcode.project names",
			wantFix:  "name the repository's Xcode project there, as App.xcodeproj",
		},
		{
			name: "no scheme",
			arrange: func(_ *testing.T, m *fakemac.Mac, _ *asctest.Server) {
				m.Xcode.Projects["Ferry.xcodeproj"].Schemes = []string{"FerryDev", "FerryUITests"}
			},
			wantWhat: "Ferry.xcodeproj has no scheme Ferry, which .press.toml's xcode.scheme names: it has FerryDev, FerryUITests",
			wantFix:  "name one of its schemes there",
		},
		{
			name: "another team",
			arrange: func(_ *testing.T, m *fakemac.Mac, _ *asctest.Server) {
				m.Repo.Write("Config/Local.xcconfig", "DEVELOPMENT_TEAM = ZZZZZ99999\n")
			},
			wantWhat: "Ferry.xcodeproj signs for team ZZZZZ99999, not ABCDE12345, as account.toml's apple.team says",
			wantFix:  "set DEVELOPMENT_TEAM in its build settings",
		},
		{
			name: "no Apple Development identity",
			arrange: func(_ *testing.T, m *fakemac.Mac, _ *asctest.Server) {
				m.Keychain.Identities = []fakemac.Identity{{SHA1: fakemac.DeveloperIDSHA1, Name: fakemac.DeveloperIDName, Team: fakemac.Team}}
			},
			wantWhat: "the signing keychain has no valid Apple Development identity to sign with",
			wantFix:  signingFix,
		},
		{
			name: "two Apple Development identities",
			arrange: func(_ *testing.T, m *fakemac.Mac, _ *asctest.Server) {
				m.Keychain.Identities = append(m.Keychain.Identities, fakemac.Identity{SHA1: fakemac.LoginDevelopmentSHA1, Name: fakemac.DevelopmentName, Team: fakemac.Team})
			},
			wantWhat: "the signing keychain has 2 valid Apple Development identities, and press signs with one",
			wantFix:  "remove all but one from it; " + signingFix,
		},
		{
			name: "an app App Store Connect doesn't have",
			arrange: func(_ *testing.T, m *fakemac.Mac, _ *asctest.Server) {
				m.Xcode.Projects["Ferry.xcodeproj"].Targets[0].BundleID = "com.example.other"
			},
			wantWhat: "App Store Connect has no app with the bundle ID com.example.other",
			wantFix:  "add it at https://appstoreconnect.apple.com/apps, then run press again",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferry)
			tt.arrange(t, m, s)
			j, _ := newJob(t, m, s, nil)
			use(t, j, ferry)

			_, err := appstore.CheckMac(t.Context(), j)

			refusedWith(t, err, strings.NewReplacer("<key>", s.Key.Path, "<root>", m.Repo.Root).Replace(tt.wantWhat), tt.wantFix)
		})
	}
}
