package notary_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/notary"
	"github.com/leeovery/press/internal/runner"
)

// tool is notarytool on m, signed in with a key written at path.
func tool(t *testing.T, m *fakemac.Mac, path string) notary.Tool {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("a made-up key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return notary.Tool{R: m, Key: config.ASCKey{KeyID: fakemac.KeyID, Issuer: fakemac.Issuer, Path: path}, Fix: "kit secret sync writes it", Now: time.Now}
}

// sent is a submission Apple was sent of a binary signed for a release, its
// id.
func sent(t *testing.T, m *fakemac.Mac, n notary.Tool) string {
	t.Helper()
	submit := filepath.Join(m.Home, "submit")
	bin := filepath.Join(submit, "darwin_arm64", "kit")
	if err := fakemac.WriteBuilt(bin, fakemac.Built{Archs: []string{"arm64"}}); err != nil {
		t.Fatal(err)
	}
	if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Runtime: true, Timestamp: true}); err != nil {
		t.Fatal(err)
	}
	zip := filepath.Join(m.Home, "notarise.zip")
	if res := m.Run(t.Context(), runner.Command{Name: "ditto", Args: []string{"-c", "-k", "--keepParent", submit, zip}}); !res.OK() {
		t.Fatal(res)
	}
	id, err := n.Submit(t.Context(), zip)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestArgs_SignInWithTheKeyAlone(t *testing.T) {
	t.Parallel()
	n := notary.Tool{Key: config.ASCKey{KeyID: "KEY1234567", Issuer: "00000000-0000-0000-0000-000000000000", Path: "/Users/someone/AuthKey_KEY1234567.p8"}}

	got := strings.Join(n.Args(), " ")

	if want := "--key /Users/someone/AuthKey_KEY1234567.p8 --key-id KEY1234567 --issuer 00000000-0000-0000-0000-000000000000"; got != want {
		t.Errorf("Args() = %q, want %q", got, want)
	}
}

func TestWait_SaysApplesStatusAndHowLongItWaited(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		m.Notary.Takes = 5 * time.Minute
		n := tool(t, m, filepath.Join(m.Home, "AuthKey.p8"))
		id := sent(t, m, n)

		a, err := n.Wait(t.Context(), id)

		if err != nil || a.Status != notary.StatusAccepted || a.Elapsed != 5*time.Minute {
			t.Errorf("Wait() on a submission Apple answers in 5 minutes = %+v, %v, want Accepted after 5 minutes", a, err)
		}
	})
}

func TestWait_TimesTheWaitByTheRunsClock(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	n := tool(t, m, filepath.Join(m.Home, "AuthKey.p8"))
	id := sent(t, m, n)
	at := time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)
	n.Now = func() time.Time {
		at = at.Add(7 * time.Minute)
		return at
	}

	a, err := n.Wait(t.Context(), id)

	if err != nil || a.Elapsed != 7*time.Minute {
		t.Errorf("Wait() by a clock 7 minutes on each time it's read = %+v, %v, want 7 minutes waited", a, err)
	}
}

func TestWait_WithNoClockTimesByTheWallClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		m.Notary.Takes = 5 * time.Minute
		n := tool(t, m, filepath.Join(m.Home, "AuthKey.p8"))
		n.Now = nil
		id := sent(t, m, n)

		a, err := n.Wait(t.Context(), id)

		if err != nil || a.Elapsed != 5*time.Minute {
			t.Errorf("Wait() with no clock on a submission Apple answers in 5 minutes = %+v, %v, want 5 minutes waited", a, err)
		}
	})
}

func TestWait_ARunOutWaitGivesNoStatus(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		m.Notary.Takes = time.Hour
		n := tool(t, m, filepath.Join(m.Home, "AuthKey.p8"))
		id := sent(t, m, n)

		a, err := n.Wait(t.Context(), id)

		want := "Error: Timeout of 900 seconds reached while waiting on submission " + id + "."
		if err != nil || a.Status != "" || a.Elapsed != notary.WaitLimit || a.Said != want {
			t.Errorf("Wait() on a submission Apple answers in an hour = %+v, %v, want no status after %v, saying %q", a, err, notary.WaitLimit, want)
		}
	})
}

func TestReadable_SaysWhetherTheKeyIsntThereOrCantBeRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// lay lays out the key at path.
		lay     func(t *testing.T, path string)
		want    func(path string) string
		wantErr error
	}{
		{
			name:    "a key that isn't there",
			lay:     func(*testing.T, string) {},
			want:    func(path string) string { return "there's no App Store Connect key to read at " + path },
			wantErr: fs.ErrNotExist,
		},
		{
			name: "a key press can't read",
			lay: func(t *testing.T, path string) {
				t.Helper()
				if err := os.WriteFile(path, []byte("a made-up key\n"), 0o000); err != nil {
					t.Fatal(err)
				}
			},
			want: func(path string) string {
				return "can't read the App Store Connect key: open " + path + ": permission denied"
			},
			wantErr: fs.ErrPermission,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "AuthKey_KEY1234567.p8")
			tt.lay(t, path)
			n := notary.Tool{Key: config.ASCKey{KeyID: fakemac.KeyID, Issuer: fakemac.Issuer, Path: path}, Fix: "kit secret sync writes it"}

			err := n.Readable()

			e, ok := errors.AsType[*failure.Error](err)
			if want := tt.want(path); !ok || !errors.Is(err, tt.wantErr) || e.What != want || e.Fix != n.Fix {
				t.Errorf("Readable() of %s = %#v, want %q, fix %q", tt.name, err, want, n.Fix)
			}
		})
	}
}

func TestReadable_WithNoFixOfMachinesPointsAtThePageSettingTheKeyUp(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "AuthKey_KEY1234567.p8")
	n := notary.Tool{Key: config.ASCKey{KeyID: fakemac.KeyID, Issuer: fakemac.Issuer, Path: path}}

	err := n.Readable()

	what := "there's no App Store Connect key to read at " + path
	fix := "set the App Store Connect key up as https://github.com/leeovery/press/blob/main/docs/app-store-connect-key.md says"
	if e, ok := errors.AsType[*failure.Error](err); !ok || e.What != what || e.Fix != fix {
		t.Errorf("Readable() of a key that isn't there = %#v, want %q, fix %q", err, what, fix)
	}
}

func TestWaitCommand_QuotesWhatAShellWouldSplit(t *testing.T) {
	t.Parallel()
	n := notary.Tool{Key: config.ASCKey{KeyID: "KEY1234567", Issuer: "00000000-0000-0000-0000-000000000000", Path: "/Users/someone/App Store/AuthKey_KEY1234567.p8"}}

	got := n.WaitCommand("11111111-2222-3333-4444-000000000001")

	if want := "xcrun notarytool wait 11111111-2222-3333-4444-000000000001 --key '/Users/someone/App Store/AuthKey_KEY1234567.p8' --key-id KEY1234567 --issuer 00000000-0000-0000-0000-000000000000"; got != want {
		t.Errorf("WaitCommand() = %q, want %q", got, want)
	}
}
