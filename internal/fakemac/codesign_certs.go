package fakemac

import (
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// LoginDevelopmentSHA1 is an Apple Development identity of the same name as
// the signing keychain's, made with another key, as a copy in the login
// keychain can be: Xcode can sign with it in the signing keychain's place.
const LoginDevelopmentSHA1 = "507A26FF30DA5B2A44A1A52F3071B454AF8A1461"

// OtherDeveloperIDSHA1 is a Developer ID identity of the same name as the
// signing keychain's, made with another key, as the one a certificate's
// renewal replaced is: what it signed isn't signed as press asks.
const OtherDeveloperIDSHA1 = "D99F0B0780557C39789EE36C180F078B28161FB6"

// developerIDCertificate is the certificate of the signing keychain's
// Developer ID identity: its SHA-1 is DeveloperIDSHA1.
const developerIDCertificate = `-----BEGIN CERTIFICATE-----
MIIBwDCCAXKgAwIBAgIBAzAFBgMrZXAwdTELMAkGA1UEBhMCVVMxFDASBgNVBAoT
C0V4YW1wbGUgTHRkMRMwEQYDVQQLEwpBQkNERTEyMzQ1MTswOQYDVQQDEzJEZXZl
bG9wZXIgSUQgQXBwbGljYXRpb246IEV4YW1wbGUgTHRkIChBQkNERTEyMzQ1KTAe
Fw0yNjAxMDEwMDAwMDBaFw0zMTAxMDEwMDAwMDBaMHUxCzAJBgNVBAYTAlVTMRQw
EgYDVQQKEwtFeGFtcGxlIEx0ZDETMBEGA1UECxMKQUJDREUxMjM0NTE7MDkGA1UE
AxMyRGV2ZWxvcGVyIElEIEFwcGxpY2F0aW9uOiBFeGFtcGxlIEx0ZCAoQUJDREUx
MjM0NSkwKjAFBgMrZXADIQD5iHlTcWAXsa2fUnY/HQhMmys0C849EqNy/AhZcs9O
zaMnMCUwDgYDVR0PAQH/BAQDAgeAMBMGA1UdJQQMMAoGCCsGAQUFBwMDMAUGAytl
cANBAN3C8gDuU4nRrcdBbFe2q29O78OH8OGk8ux7ZR0E4npW5M8NiP/7qsbuPugH
M6TsWOzjbvEGXy8T1eWnczdBeA8=
-----END CERTIFICATE-----
`

// otherDeveloperIDCertificate is the certificate of the identity
// OtherDeveloperIDSHA1 names.
const otherDeveloperIDCertificate = `-----BEGIN CERTIFICATE-----
MIIBwDCCAXKgAwIBAgIBBDAFBgMrZXAwdTELMAkGA1UEBhMCVVMxFDASBgNVBAoT
C0V4YW1wbGUgTHRkMRMwEQYDVQQLEwpBQkNERTEyMzQ1MTswOQYDVQQDEzJEZXZl
bG9wZXIgSUQgQXBwbGljYXRpb246IEV4YW1wbGUgTHRkIChBQkNERTEyMzQ1KTAe
Fw0yNjAxMDEwMDAwMDBaFw0zMTAxMDEwMDAwMDBaMHUxCzAJBgNVBAYTAlVTMRQw
EgYDVQQKEwtFeGFtcGxlIEx0ZDETMBEGA1UECxMKQUJDREUxMjM0NTE7MDkGA1UE
AxMyRGV2ZWxvcGVyIElEIEFwcGxpY2F0aW9uOiBFeGFtcGxlIEx0ZCAoQUJDREUx
MjM0NSkwKjAFBgMrZXADIQC+q/z9f28fQof8bExWY1DdSjFs2rk9QfbO8tcMJNqq
BqMnMCUwDgYDVR0PAQH/BAQDAgeAMBMGA1UdJQQMMAoGCCsGAQUFBwMDMAUGAytl
cANBAHoHCQRoQNGhZGU/Uh/3hIGKzNPiC2eMeBqIXlamYUlzOi230oW8zbn3wfG5
iMOJlOYU9QbKZnlm7z0JKcS26Q4=
-----END CERTIFICATE-----
`

// developmentCertificate is the certificate of the signing keychain's Apple
// Development identity: its SHA-1 is DevelopmentSHA1, as an identity's is
// its certificate's.
const developmentCertificate = `-----BEGIN CERTIFICATE-----
MIIBqjCCAVygAwIBAgIBATAFBgMrZXAwajELMAkGA1UEBhMCVVMxFDASBgNVBAoT
C0V4YW1wbGUgTHRkMRMwEQYDVQQLEwpBQkNERTEyMzQ1MTAwLgYDVQQDEydBcHBs
ZSBEZXZlbG9wbWVudDogU29tZW9uZSAoRkdISUo2Nzg5MCkwHhcNMjYwMTAxMDAw
MDAwWhcNMzEwMTAxMDAwMDAwWjBqMQswCQYDVQQGEwJVUzEUMBIGA1UEChMLRXhh
bXBsZSBMdGQxEzARBgNVBAsTCkFCQ0RFMTIzNDUxMDAuBgNVBAMTJ0FwcGxlIERl
dmVsb3BtZW50OiBTb21lb25lIChGR0hJSjY3ODkwKTAqMAUGAytlcAMhAM2JLHXm
9hmif59rpITw0x8nSjf3kGpcyAixKXcy3PymoycwJTAOBgNVHQ8BAf8EBAMCB4Aw
EwYDVR0lBAwwCgYIKwYBBQUHAwMwBQYDK2VwA0EAXtirtILfiFEm67FPUIJNNrpG
7L923oX7Q9ApgIzJCcAw6frzeDJ5KeUGHGuDkGe8ozfzilRiGZmJ8RSuw+HeBw==
-----END CERTIFICATE-----
`

// loginDevelopmentCertificate is the certificate of the identity
// LoginDevelopmentSHA1 names.
const loginDevelopmentCertificate = `-----BEGIN CERTIFICATE-----
MIIBqjCCAVygAwIBAgIBAjAFBgMrZXAwajELMAkGA1UEBhMCVVMxFDASBgNVBAoT
C0V4YW1wbGUgTHRkMRMwEQYDVQQLEwpBQkNERTEyMzQ1MTAwLgYDVQQDEydBcHBs
ZSBEZXZlbG9wbWVudDogU29tZW9uZSAoRkdISUo2Nzg5MCkwHhcNMjYwMTAxMDAw
MDAwWhcNMzEwMTAxMDAwMDAwWjBqMQswCQYDVQQGEwJVUzEUMBIGA1UEChMLRXhh
bXBsZSBMdGQxEzARBgNVBAsTCkFCQ0RFMTIzNDUxMDAuBgNVBAMTJ0FwcGxlIERl
dmVsb3BtZW50OiBTb21lb25lIChGR0hJSjY3ODkwKTAqMAUGAytlcAMhADpHaT4U
wr1pQ4kIg3XQvdatbwAhi5dzTXwzJjs5xVhHoycwJTAOBgNVHQ8BAf8EBAMCB4Aw
EwYDVR0lBAwwCgYIKwYBBQUHAwMwBQYDK2VwA0EAEK4MYORnHZnhtlB7NIfW+2MV
1SKeHzV04Xqzs+sqyi4oEEuDVt1p9lZjcJgvWTo6TDmUMtMNHtVzT4tlygDoAA==
-----END CERTIFICATE-----
`

// certificates are the certificates the Mac knows, as PEM, by their SHA-1.
// An identity's SHA-1 is its certificate's, and no certificate can be made
// to a SHA-1 given, so only these identities can sign what codesign
// extracts certificates from. The keychain's find-certificate makes a
// certificate of its own for any identity, read for its team alone.
func certificates() map[string]string {
	return map[string]string{
		DeveloperIDSHA1:      developerIDCertificate,
		OtherDeveloperIDSHA1: otherDeveloperIDCertificate,
		DevelopmentSHA1:      developmentCertificate,
		LoginDevelopmentSHA1: loginDevelopmentCertificate,
	}
}

// certificatesOf are the certificates a signature by id carries, as DER, its
// own first: the Mac knows them only for the identities DeveloperIDSHA1,
// OtherDeveloperIDSHA1, DevelopmentSHA1 and LoginDevelopmentSHA1 name.
func certificatesOf(id Identity) ([][]byte, error) {
	text, known := certificates()[id.SHA1]
	if !known {
		return nil, errors.New("fakemac doesn't model the certificate of " + id.Name + " (" + id.SHA1 + "): only those DeveloperIDSHA1, OtherDeveloperIDSHA1, DevelopmentSHA1 and LoginDevelopmentSHA1 name")
	}
	block, _ := pem.Decode([]byte(text))
	return append([][]byte{block.Bytes}, chain()...), nil
}

// chain are the made-up certificates above a leaf, as a signature carries
// them after it: Apple's intermediate, then its root.
func chain() [][]byte {
	return [][]byte{
		[]byte("fakemac: Apple Worldwide Developer Relations Certification Authority"),
		[]byte("fakemac: Apple Root CA"),
	}
}

// AppSignature is how Xcode signed an iOS app it archived, kept in the app's
// _CodeSignature/fake.json, so a copy carries it: the signature, and the
// certificates it carries, leaf first, as DER.
type AppSignature struct {
	Signature    Signature `json:"signature"`
	Certificates [][]byte  `json:"certificates"`
}

// appRecord is where an iOS app's signature is kept: its own
// _CodeSignature, as the app is flat, with no Contents.
func appRecord(app string) string { return filepath.Join(app, "_CodeSignature", "fake.json") }

// readAppSignature is how the iOS app at app was signed, and whether it
// was.
func readAppSignature(app string) (AppSignature, bool, error) {
	data, err := os.ReadFile(appRecord(app))
	if errors.Is(err, fs.ErrNotExist) {
		return AppSignature{}, false, nil
	}
	if err != nil {
		return AppSignature{}, false, err
	}
	var sig AppSignature
	if err := json.Unmarshal(data, &sig); err != nil {
		return AppSignature{}, false, err
	}
	return sig, true, nil
}

// codesignCerts simulates codesign -d --extract-certificates=<prefix> on an
// iOS app Xcode archived, or a Mac part codesign signed: each certificate
// its signature carries, leaf first, written as <prefix>0, <prefix>1 and on.
func (m *Mac) codesignCerts(c runner.Command) runner.Result {
	args := c.Args
	if len(args) != 3 || args[0] != "-d" {
		return m.unexpected(c)
	}
	prefix, given := strings.CutPrefix(args[1], "--extract-certificates=")
	if !given {
		return m.unexpected(c)
	}
	path := args[2]
	if !exists(path) {
		return failed(1, path+": "+noSuchFile)
	}
	certs, signed, err := certificatesAt(path)
	switch {
	case err != nil:
		return failed(1, err.Error())
	case !signed:
		return failed(1, path+": "+notSigned)
	}
	for i, cert := range certs {
		if err := os.WriteFile(prefix+strconv.Itoa(i), cert, 0o644); err != nil {
			return failed(1, "fakemac: "+err.Error())
		}
	}
	return runner.Result{Stderr: "Executable=" + executableOf(path) + "\n"}
}

// certificatesAt are the certificates the signature of what's at path
// carries, and whether it's signed: an iOS app's, as Xcode kept them, or
// those of the identity that signed a Mac part, by its SHA-1.
func certificatesAt(path string) ([][]byte, bool, error) {
	if isFlatApp(path) {
		app, signed, err := readAppSignature(path)
		if err != nil {
			return nil, false, fmt.Errorf("fakemac: read how %s was signed: %w", path, err)
		}
		return app.Certificates, signed, nil
	}
	built, err := ReadBuilt(path)
	if err != nil || built.Signature == nil {
		return nil, false, err
	}
	sig := built.Signature
	if sig.SHA1 == "" {
		return nil, true, unmodelled(path, "a signature sealed with no certificate's SHA-1 carries no certificates it knows")
	}
	certs, err := certificatesOf(Identity{SHA1: sig.SHA1, Name: sig.Authority})
	return certs, true, err
}

// isFlatApp reports whether path is an app laid out flat, as an iOS app is,
// with no Contents.
func isFlatApp(path string) bool {
	return isFolder(path) && !exists(filepath.Join(path, "Contents"))
}

// executableOf is the executable codesign names of what's at path: an
// app's main executable, or path itself.
func executableOf(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	switch {
	case isFlatApp(path):
		return filepath.Join(path, name)
	case isFolder(path):
		return filepath.Join(path, "Contents", "MacOS", name)
	}
	return path
}
