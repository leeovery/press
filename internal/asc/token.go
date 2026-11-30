package asc

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"os"
	"time"

	"github.com/leeovery/press/internal/failure"
)

// TokenLife is how long a token lives: Apple refuses one that lives longer
// than 20 minutes. It's reused until half its life is gone.
const TokenLife = 20 * time.Minute

// audience is who a token is for.
const audience = "appstoreconnect-v1"

// header is a token's JOSE header.
type header struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

// claims are what a token says: its issuer, when it was issued and when it
// expires, in seconds since the epoch, and its audience.
type claims struct {
	Iss string `json:"iss"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
	Aud string `json:"aud"`
}

// Token is the token App Store Connect is asked with at now: an ES256 JWT
// the key signs, made again once half its life is gone.
func (c *Client) Token(now time.Time) (string, error) {
	c.mu.Lock()
	token, made := c.token, c.made
	c.mu.Unlock()
	if token != "" && now.Sub(made) < TokenLife/2 {
		return token, nil
	}
	token, err := c.sign(now)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.token, c.made = token, now
	c.mu.Unlock()
	return token, nil
}

// sign makes a token issued at now, signed with the key's .p8.
func (c *Client) sign(now time.Time) (string, error) {
	key, err := c.signingKey()
	if err != nil {
		return "", err
	}
	head, err := json.Marshal(header{Alg: "ES256", Kid: c.Key.KeyID, Typ: "JWT"})
	if err != nil {
		return "", fmt.Errorf("make App Store Connect's token: %w", err)
	}
	body, err := json.Marshal(claims{Iss: c.Key.Issuer, Iat: now.Unix(), Exp: now.Add(TokenLife).Unix(), Aud: audience})
	if err != nil {
		return "", fmt.Errorf("make App Store Connect's token: %w", err)
	}
	signed := encode(head) + "." + encode(body)
	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign App Store Connect's token: %w", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signed + "." + encode(sig), nil
}

// keyFix is what puts right a key press can't read: machine.toml's fix,
// else the page setting the key up.
func (c *Client) keyFix() string {
	return cmp.Or(c.Fix, "set the App Store Connect key up as "+failure.Doc("app-store-connect-key.md")+" says")
}

// signingKey is the key's .p8: a P-256 private key in PKCS#8, as App Store
// Connect gives it.
func (c *Client) signingKey() (*ecdsa.PrivateKey, error) {
	path := c.Key.Path
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &failure.Error{What: "there's no App Store Connect key to read at " + path, Fix: c.keyFix(), Err: err}
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, failure.Fail(path+" isn't an App Store Connect key: it holds no PEM private key", c.keyFix())
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, failure.Fail(path+" isn't an App Store Connect key: "+err.Error(), c.keyFix())
	}
	key, isEC := parsed.(*ecdsa.PrivateKey)
	if !isEC || key.Curve != elliptic.P256() {
		return nil, failure.Fail(path+" isn't an App Store Connect key: it isn't a P-256 key, which ES256 signs with", c.keyFix())
	}
	return key, nil
}

// encode is data as a JWT writes each part: base64url, unpadded.
func encode(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }
