package appstore

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
)

// checkSigner refuses the archive at archive where the app it holds, at
// app, isn't signed with id, the identity the check tried: the leaf of the
// certificates its signature carries must be id's, by its SHA-1.
func checkSigner(ctx context.Context, j *job.Job, archive, app string, id keychain.Identity) error {
	leaf, err := codesign.LeafSHA1(ctx, j.Runner, app, j.Work.Temp)
	switch {
	case err != nil:
		return err
	case leaf == "":
		return failure.Fail("codesign found no certificate "+filepath.Base(archive)+"'s app is signed with", "")
	case leaf != id.SHA1:
		return failure.Fail(
			fmt.Sprintf("%s is signed with another key than %s, which press check tried in the signing keychain: its certificate's SHA-1 is %s, not %s", filepath.Base(archive), id.Name, leaf, id.SHA1),
			failure.JoinFixes("keep that identity in the signing keychain, and no other of its name in any keychain, as Xcode can take one in its place", j.Machine.Fixes.Signing),
		)
	}
	return nil
}
