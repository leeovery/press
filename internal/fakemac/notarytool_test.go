package fakemac_test

import (
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

// keyArgs are notarytool's arguments signing in with the key at path, of
// the ID and issuer Apple knows.
func keyArgs(path string) []string {
	return []string{"--key", path, "--key-id", fakemac.KeyID, "--issuer", fakemac.Issuer}
}

// p8 writes an App Store Connect key on m, and is its path.
func p8(t *testing.T, m *fakemac.Mac) string {
	t.Helper()
	path := filepath.Join(m.Home, ".appstoreconnect", "private_keys", "AuthKey_"+fakemac.KeyID+".p8")
	write(t, path, "a made-up key\n")
	return path
}

// releaseSignature is how a release signs code: by the Developer ID, with
// a secure timestamp and the hardened runtime.
func releaseSignature() fakemac.Signature {
	return fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Runtime: true, Timestamp: true}
}

// withGetTaskAllow is a release's signature whose entitlements, as codesign
// keeps them, give com.apple.security.get-task-allow the value given, its
// element: true or false.
func withGetTaskAllow(given string) fakemac.Signature {
	sig := releaseSignature()
	sig.Entitlements = `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>com.apple.security.get-task-allow</key><` + given + `/></dict></plist>`
	return sig
}

// notarytool runs xcrun notarytool verb on m, signed in with the key at
// key, with extra after.
func notarytool(t *testing.T, m *fakemac.Mac, key, verb string, extra ...string) runner.Result {
	t.Helper()
	var subject []string
	if len(extra) > 0 && !strings.HasPrefix(extra[0], "--") {
		subject, extra = extra[:1], extra[1:]
	}
	argv := append(append(append([]string{"xcrun", "notarytool", verb}, subject...), keyArgs(key)...), extra...)
	return run(t, m, argv...)
}

// submitted zips the folder submit, as press does, and sends it, giving
// the submission's id.
func submitted(t *testing.T, m *fakemac.Mac, key, submit string) string {
	t.Helper()
	zip := filepath.Join(m.Home, "notarise.zip")
	if res := run(t, m, "ditto", "-c", "-k", "--norsrc", "--noextattr", "--noqtn", "--noacl", "--keepParent", submit, zip); !res.OK() {
		t.Fatalf("ditto -c of the submission = %+v", res)
	}
	res := notarytool(t, m, key, "submit", zip, "--no-wait", "--output-format", "json")
	var sent struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &sent); err != nil || sent.ID == "" {
		t.Fatalf("notarytool submit = %+v, want a submission's id", res)
	}
	return sent.ID
}

func TestNotarytool_SignsInWithTheKeyAppleKnows(t *testing.T) {
	t.Parallel()
	unauthorised := "Error: HTTP status code: 401. Unable to authenticate. Invalid issuer, key id, or private key."
	tests := []struct {
		name string
		// args are notarytool's sign-in arguments, given the key's path.
		args       func(key string) []string
		wantStderr string
	}{
		{name: "the key", args: keyArgs},
		{
			name: "another key ID",
			args: func(key string) []string {
				return []string{"--key", key, "--key-id", "OTHER12345", "--issuer", fakemac.Issuer}
			},
			wantStderr: unauthorised,
		},
		{
			name: "another issuer",
			args: func(key string) []string {
				return []string{"--key", key, "--key-id", fakemac.KeyID, "--issuer", "11111111-1111-1111-1111-111111111111"}
			},
			wantStderr: unauthorised,
		},
		{
			name:       "no .p8 there",
			args:       func(key string) []string { return keyArgs(key + ".gone") },
			wantStderr: "Error: The file “AuthKey_KEY1234567.p8.gone” couldn’t be opened because there is no such file.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())

			res := run(t, m, append([]string{"xcrun", "notarytool", "history"}, tt.args(p8(t, m))...)...)

			if res.OK() != (tt.wantStderr == "") || res.Stderr != tt.wantStderr {
				t.Errorf("notarytool history with %s = %+v, want stderr %q", tt.name, res, tt.wantStderr)
			}
		})
	}
}

func TestNotarytool_AKeychainProfileFailsTheTest(t *testing.T) {
	t.Parallel()
	rec := &recorder{TB: t}
	m := fakemac.New(rec, t.TempDir())

	res := m.Run(t.Context(), runner.Command{Name: "xcrun", Args: []string{"notarytool", "history", "--keychain-profile", "press"}})

	if want := "fakemac: unexpected command xcrun notarytool history --keychain-profile press"; res.OK() || !slices.Equal(rec.errors, []string{want}) {
		t.Errorf("notarytool with a keychain profile = %+v, failing the test with %q, want %q", res, rec.errors, want)
	}
}

func TestNotarytool_AcceptsWhatsSignedForARelease(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	key := p8(t, m)
	submit := filepath.Join(m.Home, "submit")
	app, bin := filepath.Join(submit, "kit.app"), filepath.Join(submit, "darwin_arm64", "kit")
	appAt(t, app)
	code(t, bin)
	for _, path := range []string{app, bin} {
		if err := fakemac.Sign(path, releaseSignature()); err != nil {
			t.Fatal(err)
		}
	}

	id := submitted(t, m, key, submit)
	waited := notarytool(t, m, key, "wait", id, "--timeout", "900", "--output-format", "json")
	log := notarytool(t, m, key, "log", id)

	if !waited.OK() || !strings.Contains(waited.Stdout, `"status": "Accepted"`) {
		t.Errorf("notarytool wait = %+v, want Accepted", waited)
	}
	if !log.OK() || !strings.Contains(log.Stdout, `"statusSummary": "Ready for distribution"`) {
		t.Errorf("notarytool log = %+v, want it ready for distribution", log)
	}
	if got := m.Notary.Submissions; len(got) != 1 || got[0].ID != id || len(got[0].Notarised) != 2 {
		t.Errorf("Apple's submissions = %+v, want %s notarising the app and the binary", got, id)
	}
}

func TestNotarytool_AcceptsGetTaskAllowFalse(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	key := p8(t, m)
	submit := filepath.Join(m.Home, "submit")
	bin := filepath.Join(submit, "darwin_arm64", "kit")
	code(t, bin)
	if err := fakemac.Sign(bin, withGetTaskAllow("false")); err != nil {
		t.Fatal(err)
	}

	id := submitted(t, m, key, submit)
	waited := notarytool(t, m, key, "wait", id, "--timeout", "900", "--output-format", "json")

	if !strings.Contains(waited.Stdout, `"status": "Accepted"`) {
		t.Errorf("notarytool wait on a binary whose get-task-allow is false = %+v, want Accepted", waited)
	}
}

func TestNotarytool_RefusesWhatAppleWould(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		sig  fakemac.Signature
		// change changes the binary at bin once it's signed with sig.
		change func(t *testing.T, bin string)
		want   string
	}{
		{name: "a dev signature", sig: fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Runtime: true}, want: "The signature does not include a secure timestamp."},
		{name: "no hardened runtime", sig: fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Timestamp: true}, want: "The executable does not have the hardened runtime enabled."},
		{name: "an Apple Development signature", sig: fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DevelopmentName, Team: fakemac.Team, Runtime: true, Timestamp: true}, want: "The binary is not signed with a valid Developer ID certificate."},
		{name: "a binary built again since it was signed", sig: releaseSignature(), change: changeBuild, want: "The signature of the binary is invalid."},
		{name: "a binary a debugger may attach to", sig: withGetTaskAllow("true"), want: "The executable requests the com.apple.security.get-task-allow entitlement."},
		{
			name: "an unsigned binary",
			change: func(t *testing.T, bin string) {
				t.Helper()
				code(t, bin)
			},
			want: "The binary is not signed.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			key := p8(t, m)
			submit := filepath.Join(m.Home, "submit")
			bin := filepath.Join(submit, "darwin_arm64", "kit")
			code(t, bin)
			if err := fakemac.Sign(bin, tt.sig); err != nil {
				t.Fatal(err)
			}
			if tt.change != nil {
				tt.change(t, bin)
			}

			id := submitted(t, m, key, submit)
			waited := notarytool(t, m, key, "wait", id, "--timeout", "900", "--output-format", "json")
			log := notarytool(t, m, key, "log", id)

			if !strings.Contains(waited.Stdout, `"status": "Invalid"`) {
				t.Errorf("notarytool wait on %s = %+v, want Invalid", tt.name, waited)
			}
			var said struct {
				Issues []fakemac.NotaryIssue `json:"issues"`
			}
			want := []fakemac.NotaryIssue{{Path: "notarise.zip/submit/darwin_arm64/kit", Message: tt.want}}
			if err := json.Unmarshal([]byte(log.Stdout), &said); err != nil || !slices.Equal(said.Issues, want) {
				t.Errorf("notarytool log of %s = %s, want the issues %+v", tt.name, log.Stdout, want)
			}
		})
	}
}

func TestNotarytool_AWaitSleepsUntilAppleAnswersOrItsTimeoutRunsOut(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := fakemac.New(t, t.TempDir())
		m.Notary.Takes = 20 * time.Minute
		key := p8(t, m)
		bin := filepath.Join(m.Home, "submit", "darwin_arm64", "kit")
		code(t, bin)
		if err := fakemac.Sign(bin, releaseSignature()); err != nil {
			t.Fatal(err)
		}
		id := submitted(t, m, key, filepath.Join(m.Home, "submit"))
		started := time.Now()

		early := notarytool(t, m, key, "log", id)
		first := notarytool(t, m, key, "wait", id, "--timeout", "900", "--output-format", "json")
		timedOut := time.Since(started)
		second := notarytool(t, m, key, "wait", id, "--timeout", "900", "--output-format", "json")
		answered := time.Since(started)

		if early.OK() {
			t.Errorf("notarytool log before Apple answered = %+v, want no log yet", early)
		}
		if first.OK() || first.Stdout != "" || timedOut != 15*time.Minute {
			t.Errorf("the first wait = %+v after %v, want no answer once its 15 minutes ran out", first, timedOut)
		}
		if !second.OK() || !strings.Contains(second.Stdout, `"status": "Accepted"`) || answered != 20*time.Minute {
			t.Errorf("the second wait = %+v after %v in all, want Accepted at 20 minutes", second, answered)
		}
	})
}

func TestNotary_AcceptRefusesWhatsUnsigned(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	code(t, bin)

	err := m.Notary.Accept(bin)

	if want := "fakemac: Apple notarises nothing unsigned, as " + bin + " is"; err == nil || err.Error() != want {
		t.Errorf("Accept() of an unsigned binary = %v, want %q", err, want)
	}
}
