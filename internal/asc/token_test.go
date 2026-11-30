package asc_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/asc"
	"github.com/leeovery/press/internal/config"
)

const (
	keyID  = "KEY1234567"
	issuer = "00000000-0000-0000-0000-000000000000"
	// fix is what puts the key right on the test's Mac.
	fix = "kit secret sync writes it from 1Password."
)

// now is when every test's token is issued.
var now = time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)

// newKey is a key of the test's own, its .p8 written as App Store Connect
// gives one.
func newKey(t *testing.T) (*ecdsa.PrivateKey, config.ASCKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "AuthKey_"+keyID+".p8")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return key, config.ASCKey{KeyID: keyID, Issuer: issuer, Path: path}
}

// parts are a token's header and claims, as JSON, and its signature.
func parts(t *testing.T, token string) (header, claims string, sig []byte) {
	t.Helper()
	split := strings.Split(token, ".")
	if len(split) != 3 {
		t.Fatalf("token %q has %d parts, want 3", token, len(split))
	}
	decoded := make([][]byte, 3)
	for i, part := range split {
		var err error
		if decoded[i], err = base64.RawURLEncoding.DecodeString(part); err != nil {
			t.Fatalf("token part %q isn't base64url: %v", part, err)
		}
	}
	return string(decoded[0]), string(decoded[1]), decoded[2]
}

func TestToken_IsAnES256JWTTheKeySigns(t *testing.T) {
	t.Parallel()
	key, ascKey := newKey(t)
	c := &asc.Client{Key: ascKey}

	token, err := c.Token(now)
	if err != nil {
		t.Fatalf("Token() error = %v", err)
	}

	header, claims, sig := parts(t, token)
	if want := `{"alg":"ES256","kid":"KEY1234567","typ":"JWT"}`; header != want {
		t.Errorf("Token()'s header = %s, want %s", header, want)
	}
	if want := fmt.Sprintf(`{"iss":"%s","iat":%d,"exp":%d,"aud":"appstoreconnect-v1"}`, issuer, now.Unix(), now.Unix()+1200); claims != want {
		t.Errorf("Token()'s claims = %s, want %s", claims, want)
	}
	signed := token[:strings.LastIndex(token, ".")]
	digest := sha256.Sum256([]byte(signed))
	if len(sig) != 64 || !ecdsa.Verify(&key.PublicKey, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Errorf("Token()'s signature, %d bytes, isn't r and s that the key's public half verifies", len(sig))
	}
}

func TestToken_LivesTwentyMinutesAndIsReusedForTen(t *testing.T) {
	t.Parallel()
	_, ascKey := newKey(t)
	c := &asc.Client{Key: ascKey}

	first, err := c.Token(now)
	if err != nil {
		t.Fatalf("Token(%v) error = %v", now, err)
	}
	reused, err := c.Token(now.Add(10*time.Minute - time.Second))
	if err != nil {
		t.Fatalf("Token(9m59s later) error = %v", err)
	}
	later := now.Add(10 * time.Minute)
	fresh, err := c.Token(later)
	if err != nil {
		t.Fatalf("Token(10m later) error = %v", err)
	}

	if reused != first {
		t.Error("Token() 9m59s after the first made another, want the first reused")
	}
	if _, claims, _ := parts(t, fresh); fresh == first || !strings.Contains(claims, fmt.Sprintf(`"iat":%d,"exp":%d`, later.Unix(), later.Unix()+1200)) {
		t.Errorf("Token() 10m after the first = claims %s, want a new token issued then, living 20 minutes", claims)
	}
}

func TestToken_AKeyItCantReadSaysHowToFixIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	notAKey := filepath.Join(dir, "AuthKey_KEY1234567.p8")
	if err := os.WriteFile(notAKey, []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "no file", path: filepath.Join(dir, "missing.p8"), want: "there's no App Store Connect key to read at " + filepath.Join(dir, "missing.p8")},
		{name: "a file that's no key", path: notAKey, want: notAKey + " isn't an App Store Connect key: it holds no PEM private key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := &asc.Client{Key: config.ASCKey{KeyID: keyID, Issuer: issuer, Path: tt.path}, Fix: fix}

			_, err := c.Token(now)

			refusedWith(t, err, tt.want, fix)
		})
	}
}

func TestToken_AKeyItCantReadWithNoFixOfMachinesPointsAtThePageSettingItUp(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing.p8")
	c := &asc.Client{Key: config.ASCKey{KeyID: keyID, Issuer: issuer, Path: path}}

	_, err := c.Token(now)

	refusedWith(t, err, "there's no App Store Connect key to read at "+path,
		"set the App Store Connect key up as https://github.com/leeovery/press/blob/main/docs/app-store-connect-key.md says")
}
