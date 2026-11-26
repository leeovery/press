package keychain

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"regexp"

	"github.com/leeovery/press/internal/runner"
)

// certificateBlock is a certificate security find-certificate -Z prints:
// its SHA-1, then its PEM.
var certificateBlock = regexp.MustCompile(`(?s)SHA-1 hash: ([0-9A-F]{40})\s+(-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----)`)

// teamID is a team's ID, as a certificate's subject names it in its OU.
var teamID = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// CertificateTeam is the team id's certificate names as its subject's OU,
// "" where it names none. An Apple Development identity's name gives the
// person's ID, not the team's, so its certificate is the one place to read
// it.
func (k *Keychain) CertificateTeam(ctx context.Context, id Identity) (string, error) {
	res, err := k.must(ctx, runner.Command{Name: "security", Args: []string{"find-certificate", "-a", "-Z", "-p", "-c", id.Name, id.Keychain}}, "security can't find the certificate of "+id.Name)
	if err != nil {
		return "", err
	}
	for _, m := range certificateBlock.FindAllStringSubmatch(res.Stdout, -1) {
		if m[1] == id.SHA1 {
			return team([]byte(m[2])), nil
		}
	}
	return "", nil
}

// team is the team the PEM certificate's subject names, "" for none.
func team(data []byte) string {
	block, _ := pem.Decode(data)
	if block == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}
	for _, ou := range cert.Subject.OrganizationalUnit {
		if teamID.MatchString(ou) {
			return ou
		}
	}
	return ""
}
