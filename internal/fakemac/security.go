package fakemac

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leeovery/press/internal/runner"
)

// Keychain is the Mac's signing keychain.
type Keychain struct {
	// Path is its file, there from New on.
	Path string
	// Password opens it.
	Password string
	// SearchList is the keychain search list, first to last.
	SearchList []string
	// Identities are its valid codesigning identities.
	Identities []Identity

	// unlocked is whether security unlock-keychain has unlocked it: until
	// it has, codesign can't sign with its key.
	unlocked atomic.Bool
	once     sync.Once
	key      *ecdsa.PrivateKey
}

// Identity is a codesigning identity: its certificate's SHA-1, its name, and
// the team its certificate's subject names as its OU, "" for none.
type Identity struct {
	SHA1, Name, Team string
}

func newKeychain(tb testing.TB, path string) *Keychain {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fake keychain"), 0o600); err != nil {
		tb.Fatal(err)
	}
	return &Keychain{
		Path:       path,
		Password:   Password,
		SearchList: []string{path, filepath.Join(filepath.Dir(path), "login.keychain-db")},
		Identities: []Identity{
			{SHA1: DeveloperIDSHA1, Name: DeveloperIDName, Team: Team},
			{SHA1: DevelopmentSHA1, Name: DevelopmentName, Team: Team},
		},
	}
}

// security simulates security's subcommands on the signing keychain.
func (m *Mac) security(c runner.Command) runner.Result {
	k := m.Keychain
	if len(c.Args) == 0 {
		return m.unexpected(c)
	}
	switch args := c.Args; {
	case args[0] == "unlock-keychain" && len(args) == 4 && args[1] == "-p":
		return k.unlock(args[2], args[3])
	case args[0] == "unlock-keychain" && len(args) == 2:
		// With no terminal, security reads the password's line from stdin.
		line, _, _ := strings.Cut(c.Input, "\n")
		return k.unlock(line, args[1])
	case args[0] == "list-keychains" && len(args) == 3 && args[1] == "-d" && args[2] == "user":
		return k.list()
	case args[0] == "find-identity" && len(args) == 5 && args[1] == "-v" && args[2] == "-p" && args[3] == "codesigning":
		return k.findIdentity(args[4])
	case args[0] == "find-certificate" && len(args) == 7 && strings.Join(args[1:4], " ") == "-a -Z -p" && args[4] == "-c":
		return k.findCertificate(m.t, args[5], args[6])
	}
	return m.unexpected(c)
}

func (k *Keychain) unlock(password, path string) runner.Result {
	if path != k.Path || !exists(path) {
		return failed(50, "security: SecKeychainOpen "+path+": The specified keychain could not be found.")
	}
	switch {
	case k.unlocked.Load():
		return ok("")
	case password != k.Password:
		return failed(51, "security: SecKeychainUnlock "+path+": The user name or passphrase you entered is not correct.")
	}
	k.unlocked.Store(true)
	return ok("")
}

func (k *Keychain) list() runner.Result {
	var b strings.Builder
	for _, p := range k.SearchList {
		fmt.Fprintf(&b, "    %q\n", p)
	}
	return ok(b.String())
}

// in are the identities security finds in the keychain at path: none, but
// in the signing keychain.
func (k *Keychain) in(path string) []Identity {
	if path != k.Path {
		return nil
	}
	return k.Identities
}

func (k *Keychain) findIdentity(path string) runner.Result {
	var b strings.Builder
	found := k.in(path)
	for i, id := range found {
		fmt.Fprintf(&b, "  %d) %s %q\n", i+1, id.SHA1, id.Name)
	}
	fmt.Fprintf(&b, "     %d valid identities found\n", len(found))
	return ok(b.String())
}

// findCertificate prints each certificate whose name holds name, as security
// does: its SHA-256, its SHA-1, then the certificate itself, a real one whose
// subject names the identity and its team.
func (k *Keychain) findCertificate(tb testing.TB, name, path string) runner.Result {
	tb.Helper()
	var b strings.Builder
	for _, id := range k.in(path) {
		if !strings.Contains(id.Name, name) {
			continue
		}
		fmt.Fprintf(&b, "SHA-256 hash: %s\nSHA-1 hash: %s\n%s", strings.Repeat("0", 64), id.SHA1, k.certificate(tb, id))
	}
	if b.Len() == 0 {
		return failed(44, "security: SecKeychainSearchCopyNext: The specified item could not be found in the keychain.")
	}
	return ok(b.String())
}

// certificate is id's certificate as PEM: self-signed, by one key the
// keychain makes once.
func (k *Keychain) certificate(tb testing.TB, id Identity) string {
	tb.Helper()
	k.once.Do(func() {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			tb.Fatal(err)
		}
		k.key = key
	})
	subject := pkix.Name{CommonName: id.Name, Organization: []string{"Example Ltd"}, Country: []string{"US"}}
	if id.Team != "" {
		subject.OrganizationalUnit = []string{id.Team}
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      subject,
		NotBefore:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &k.key.PublicKey, k.key)
	if err != nil {
		tb.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
