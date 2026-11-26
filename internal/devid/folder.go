package devid

import (
	"context"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/job"
)

// SignFolder signs the parts .press.toml lists, as found in j.Folder, as
// Sign signs what's built: for everyday builds, sign --dev.
func SignFolder(ctx context.Context, j *job.Job) error {
	parts := folderParts(j)
	if parts.empty() {
		return failure.Fail("nothing .press.toml signs is in "+j.Folder, "")
	}
	return signParts(ctx, j, parts, signingTimestamp(j))
}

// VerifyFolder checks the parts .press.toml lists, as found in j.Folder, as
// Verify checks what's built, but for their versions, which press doesn't
// know of a folder.
func VerifyFolder(ctx context.Context, j *job.Job) error {
	parts := folderParts(j)
	if parts.empty() {
		return failure.Fail("nothing .press.toml checks is in "+j.Folder, "")
	}
	v, err := newVerifier(ctx, j, verifying{timestamp: signingTimestamp(j)})
	if err != nil {
		return err
	}
	return v.each(ctx, parts)
}

// folderParts are the parts .press.toml lists as found in j.Folder, their
// entitlements in the checkout: each app at its path there, and each Mac
// binary in a folder named for its target there, else at its top.
func folderParts(j *job.Job) located {
	l := located{base: j.Repo.Root}
	for _, app := range j.Project.Apps {
		at := filepath.Join(j.Folder, app.Path)
		if _, err := os.Stat(at); err == nil {
			l.apps = append(l.apps, locatedApp{at: at, app: app})
		}
	}
	for _, t := range j.Project.DarwinTargets() {
		if at, found := binaryIn(j.Folder, t, j.Project.Name); found {
			l.binaries = append(l.binaries, locatedBinary{at: at, target: t})
		}
	}
	return l
}

// binaryIn is the binary name built for t in folder: in a folder named for
// t, else at folder's top.
func binaryIn(folder string, t config.Target, name string) (string, bool) {
	for _, at := range []string{filepath.Join(folder, t.Dir(), name), filepath.Join(folder, name)} {
		if files.IsRegular(at) {
			return at, true
		}
	}
	return "", false
}
