package appstore

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/runner"
)

// checkSigner refuses the archive at archive where the app it holds, at
// app, isn't signed with id, the identity the check tried: the leaf of the
// certificates its signature carries must be id's, by its SHA-1.
func checkSigner(ctx context.Context, j *job.Job, archive, app string, id keychain.Identity) error {
	scratch, err := os.MkdirTemp(j.Work.Temp, "certificates-")
	if err != nil {
		return fmt.Errorf("make a folder for the archive's certificates: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	prefix := filepath.Join(scratch, "cert")
	c := runner.Command{Name: "codesign", Args: []string{"-d", "--extract-certificates=" + prefix, app}}
	if _, err := runner.Must(ctx, j.Runner, c, "codesign can't read the certificates "+filepath.Base(archive)+"'s app is signed with"); err != nil {
		return err
	}
	leaf, err := os.ReadFile(prefix + "0")
	if err != nil {
		return failure.Fail("codesign found no certificate "+filepath.Base(archive)+"'s app is signed with", "")
	}
	sum := sha1.Sum(leaf)
	if got := strings.ToUpper(hex.EncodeToString(sum[:])); got != id.SHA1 {
		return failure.Fail(
			fmt.Sprintf("%s is signed with another key than %s, which press check tried in the signing keychain: its certificate's SHA-1 is %s, not %s", filepath.Base(archive), id.Name, got, id.SHA1),
			sentences("keep that identity in the signing keychain, and no other of its name in any keychain, as Xcode can take one in its place", j.Machine.Fixes.Signing),
		)
	}
	return nil
}

// sentences are each fix given, as sentences of one fix.
func sentences(fixes ...string) string {
	var given []string
	for _, f := range fixes {
		if f != "" {
			given = append(given, f)
		}
	}
	return strings.Join(given, ". ")
}
