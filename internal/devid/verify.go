package devid

import (
	"context"
	"path/filepath"

	"github.com/leeovery/press/internal/bundle"
	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/gatekeeper"
	"github.com/leeovery/press/internal/job"
)

// BinaryCheckFunc checks the binary at path, built for t, is the version built.
type BinaryCheckFunc func(ctx context.Context, j *job.Job, path string, t config.Target) error

// Verify checks what's built: each shipped app's signature, and its parts',
// and its version; each binary's signature, where it's a Mac's, and its
// version, by check; and, unless --dev, each app's stapled ticket and
// Gatekeeper's verdict on a quarantined copy. --dev needs no secure
// timestamp.
func Verify(ctx context.Context, j *job.Job, check BinaryCheckFunc) error {
	var targets []config.Target
	if j.Project.Binary != nil {
		targets = j.Project.Binary.Targets
	}
	parts, err := builtParts(j, targets)
	if err != nil {
		return err
	}
	v, err := newVerifier(ctx, j, verifying{timestamp: signingTimestamp(j), version: j.Version, check: check})
	if err != nil {
		return err
	}
	return v.each(ctx, parts)
}

// VerifyArchive checks each part of the archive a, unpacked in unpacked, as
// it ships: as Verify checks what's built, a release's way, whatever --dev.
func VerifyArchive(ctx context.Context, j *job.Job, unpacked string, a config.Archive, check BinaryCheckFunc) error {
	v, err := newVerifier(ctx, j, verifying{timestamp: codesign.TimestampSecure, version: j.Version, check: check})
	if err != nil {
		return err
	}
	for _, app := range a.Apps {
		if err := v.app(ctx, locatedApp{at: filepath.Join(unpacked, app.Path), app: app}, j.Work.Tree); err != nil {
			return err
		}
	}
	if a.Binary == nil {
		return nil
	}
	return v.binary(ctx, locatedBinary{at: filepath.Join(unpacked, j.Project.Name), target: *a.Binary})
}

// verifying is how a verify checks: timestamp is the signatures', none for
// --dev, whose builds Apple never sees, so with no ticket or Gatekeeper
// verdict; version is the version built, "" for a folder's, whose apps' and
// binaries' versions aren't checked; check checks a binary's version.
type verifying struct {
	timestamp codesign.Timestamp
	version   string
	check     BinaryCheckFunc
}

// verifier checks parts as one verify does, of j, their signatures checked
// by s.
type verifier struct {
	verifying
	j *job.Job
	s codesign.Signer
}

func newVerifier(ctx context.Context, j *job.Job, how verifying) (verifier, error) {
	s, err := signer(ctx, j)
	if err != nil {
		return verifier{}, err
	}
	return verifier{verifying: how, j: j, s: s}, nil
}

// each checks each part of l, saying what it verified.
func (v verifier) each(ctx context.Context, l located) error {
	for _, a := range l.apps {
		if err := v.app(ctx, a, l.base); err != nil {
			return err
		}
		v.j.Log.Sayf("Verified %s", a.app.Path)
	}
	for _, b := range l.binaries {
		if err := v.binary(ctx, b); err != nil {
			return err
		}
		v.j.Log.Sayf("Verified %s for %s", v.j.Project.Name, b.target)
	}
	return nil
}

// app checks the app a, its entitlements in base: each part's signature,
// then its own; its version and identifier; and, but for --dev, its ticket,
// then Gatekeeper's verdict.
func (v verifier) app(ctx context.Context, a locatedApp, base string) error {
	for _, part := range a.app.Inside {
		if err := v.s.Check(ctx, codeOf(filepath.Join(a.at, part.Path), part, base), v.timestamp); err != nil {
			return err
		}
	}
	if err := v.s.Check(ctx, codeOf(a.at, a.app.Part, base), v.timestamp); err != nil {
		return err
	}
	if v.version != "" {
		if err := bundle.CheckVersion(ctx, v.j.Runner, a.at, v.version); err != nil {
			return err
		}
		if err := bundle.CheckIdentifier(ctx, v.j.Runner, a.at, a.app.Identifier); err != nil {
			return err
		}
	}
	if v.timestamp == codesign.TimestampNone {
		return nil
	}
	if err := gatekeeper.Validate(ctx, v.j.Runner, a.at); err != nil {
		return err
	}
	return gatekeeper.Judge(ctx, v.j.Runner, a.at, gatekeeper.Quarantine{Temp: v.j.Temp, At: v.j.Now()})
}

// binary checks the binary b: its signature, where it's a Mac's, then its
// version.
func (v verifier) binary(ctx context.Context, b locatedBinary) error {
	if b.target.Darwin() {
		if err := v.s.Check(ctx, binaryCode(v.j, b.at), v.timestamp); err != nil {
			return err
		}
	}
	if v.version == "" {
		return nil
	}
	return v.check(ctx, v.j, b.at, b.target)
}
