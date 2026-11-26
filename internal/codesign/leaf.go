package codesign

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// LeafSHA1 is the SHA-1 of the certificate what's at path was signed with,
// the leaf of those its signature carries, as an identity's SHA-1 is its
// certificate's: "" where it carries none, as an ad hoc signature doesn't.
// codesign extracts them into a folder of their own in scratch, removed
// once read.
func LeafSHA1(ctx context.Context, r runner.Runner, path, scratch string) (string, error) {
	dir, err := os.MkdirTemp(scratch, "certificates-")
	if err != nil {
		return "", fmt.Errorf("make a folder for the certificates %s is signed with: %w", path, err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	prefix := filepath.Join(dir, "cert")
	c := runner.Command{Name: "codesign", Args: []string{"-d", "--extract-certificates=" + prefix, path}}
	if _, err := runner.Must(ctx, r, c, "codesign can't read the certificates "+path+" is signed with"); err != nil {
		return "", err
	}
	leaf, err := os.ReadFile(prefix + "0")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("read the certificate %s is signed with: %w", path, err)
	}
	sum := sha1.Sum(leaf)
	return strings.ToUpper(hex.EncodeToString(sum[:])), nil
}
