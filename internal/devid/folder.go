package devid

import (
	"context"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/gobuild"
	"github.com/leeovery/press/internal/job"
)

// SignFolder signs the parts .press.toml lists, as found in j.Folder, as
// Sign signs what's built: for everyday builds, sign --dev.
func SignFolder(ctx context.Context, j *job.Job) error {
	parts, err := folderParts(ctx, j)
	if err != nil {
		return err
	}
	if parts.empty() {
		return failure.Fail("nothing .press.toml signs is in "+j.Folder, "")
	}
	s, err := signer(ctx, j)
	if err != nil {
		return err
	}
	return signParts(ctx, j, s, parts, signingTimestamp(j))
}

// VerifyFolder checks the parts .press.toml lists, as found in j.Folder, as
// Verify checks what's built, but for their versions, which press doesn't
// know of a folder.
func VerifyFolder(ctx context.Context, j *job.Job) error {
	parts, err := folderParts(ctx, j)
	if err != nil {
		return err
	}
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
// binary in a folder named for its target there, else, for this Mac's chip
// alone, at its top, where a plain go build leaves it.
func folderParts(ctx context.Context, j *job.Job) (located, error) {
	l := located{base: j.Repo.Root}
	for _, app := range j.Project.Apps {
		at := filepath.Join(j.Folder, app.Path)
		if _, err := os.Stat(at); err == nil {
			l.apps = append(l.apps, locatedApp{at: at, app: app})
		}
	}
	host := ""
	for _, t := range j.Project.DarwinTargets() {
		if at := filepath.Join(j.Folder, t.Dir(), j.Project.Name); files.IsRegular(at) {
			l.binaries = append(l.binaries, locatedBinary{at: at, target: t})
			continue
		}
		if host == "" {
			var err error
			if host, err = hostArch(ctx, j); err != nil {
				return located{}, err
			}
		}
		if at := filepath.Join(j.Folder, j.Project.Name); t.Arch == host && files.IsRegular(at) {
			l.binaries = append(l.binaries, locatedBinary{at: at, target: t})
		}
	}
	return l, nil
}

// hostKey is the memo's key for this Mac's chip.
type hostKey struct{}

// hostArch is this Mac's chip, as Go names it, asked once a run.
func hostArch(ctx context.Context, j *job.Job) (string, error) {
	return job.Remember(j.Memo, hostKey{}, func() (string, error) {
		silicon, err := gobuild.AppleSilicon(ctx, j.Runner)
		if err != nil || !silicon {
			return "amd64", err
		}
		return "arm64", nil
	})
}
