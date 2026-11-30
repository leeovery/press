package devid

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/bundle"
	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/job"
)

// Sign signs each shipped app inside out, then each Mac binary, as built,
// skipping what's signed as .press.toml says. Where anything is to be
// signed, it forgets any notarisation first: Apple has seen none of it as
// it's signed then. --dev signs with no timestamp.
func Sign(ctx context.Context, j *job.Job) error {
	parts, err := builtParts(j, j.Project.DarwinTargets())
	if err != nil {
		return err
	}
	if parts.empty() {
		return failure.Fail("nothing .press.toml signs is in "+j.Work.Out, "")
	}
	t := signingTimestamp(j)
	s, err := signer(ctx, j)
	if err != nil {
		return err
	}
	asked, err := signedAsAsked(ctx, j, s, parts, t)
	if err != nil {
		return err
	}
	if !asked {
		if err := forgetNotarisation(j); err != nil {
			return err
		}
	}
	return signParts(ctx, j, s, parts, t)
}

// signedAsAsked reports whether every part of l is signed with t as
// .press.toml says already, so signing changes nothing Apple notarised.
func signedAsAsked(ctx context.Context, j *job.Job, s codesign.Signer, l located, t codesign.Timestamp) (bool, error) {
	var codes []codesign.Code
	for _, a := range l.apps {
		for _, part := range a.app.Inside {
			codes = append(codes, codeOf(filepath.Join(a.at, part.Path), part, l.base))
		}
		codes = append(codes, codeOf(a.at, a.app.Part, l.base))
	}
	for _, b := range l.binaries {
		codes = append(codes, binaryCode(j, b.at))
	}
	for _, c := range codes {
		problems, err := s.Problems(ctx, c, t)
		if err != nil || len(problems) > 0 {
			return false, err
		}
	}
	return true, nil
}

// located are the apps and Mac binaries a step signs or checks, where each
// is found, and base, the folder the entitlements .press.toml names are in.
type located struct {
	base     string
	apps     []locatedApp
	binaries []locatedBinary
}

// locatedApp is app, found at at.
type locatedApp struct {
	at  string
	app config.App
}

// locatedBinary is the binary built for target, found at at.
type locatedBinary struct {
	at     string
	target config.Target
}

func (l located) empty() bool { return len(l.apps) == 0 && len(l.binaries) == 0 }

// builtParts are what's built: each shipped app, and the binary built for
// each of targets, their entitlements in the worktree they were built in;
// refused where one of them wasn't built.
func builtParts(j *job.Job, targets []config.Target) (located, error) {
	l := located{base: j.Work.Tree}
	for _, app := range j.Project.Shipped() {
		l.apps = append(l.apps, locatedApp{at: filepath.Join(j.Work.Apps, app.Path), app: app})
	}
	for _, t := range targets {
		l.binaries = append(l.binaries, locatedBinary{at: j.Work.Binary(t, j.Project.Name), target: t})
	}
	if err := l.built(j); err != nil {
		return located{}, err
	}
	return l, nil
}

// built refuses l where an app or binary it lists wasn't built: an app
// that's no folder holding Contents/Info.plist, or a binary that's no
// regular file.
func (l located) built(j *job.Job) error {
	for _, a := range l.apps {
		if !bundle.IsBundle(a.at) {
			return wasntBuilt(j, a.at)
		}
	}
	for _, b := range l.binaries {
		if !files.IsRegular(b.at) {
			return wasntBuilt(j, b.at)
		}
	}
	return nil
}

// wasntBuilt refuses path, a part of j's build that isn't there, saying how
// j's process, else its route's blocks, build it.
func wasntBuilt(j *job.Job, path string) error {
	return failure.Fail(path+" wasn't built", j.Builds("<version>")+" builds it")
}

// forgetNotarisation empties the state's notarised: a signature made now
// changes what Apple would have to see.
func forgetNotarisation(j *job.Job) error {
	state, err := j.Work.Load()
	if err != nil {
		return err
	}
	state.Notarised = ""
	return j.Work.Save(state)
}

// signParts signs each part of l with s and the timestamp t, as signApp
// signs an app, saying what it signed and what was signed already.
func signParts(ctx context.Context, j *job.Job, s codesign.Signer, l located, t codesign.Timestamp) error {
	for _, a := range l.apps {
		outcome, err := signApp(ctx, s, a, l.base, t)
		if err != nil {
			return err
		}
		j.Log.Sayf("%s %s", outcome, filepath.Base(a.at))
	}
	for _, b := range l.binaries {
		outcome, err := s.Ensure(ctx, binaryCode(j, b.at), t)
		if err != nil {
			return err
		}
		j.Log.Sayf("%s %s for %s", outcome, j.Project.Name, b.target)
	}
	return nil
}

// signApp signs the app a inside out with the timestamp t: each part
// .press.toml lists inside it, in order, where its signature isn't as
// .press.toml says; then the app, where its own isn't, or where a part was
// signed, which breaks the app's seal. It says whether it signed any.
func signApp(ctx context.Context, s codesign.Signer, a locatedApp, base string, t codesign.Timestamp) (codesign.Outcome, error) {
	partSigned := false
	for _, part := range a.app.Inside {
		at := filepath.Join(a.at, part.Path)
		if _, err := os.Lstat(at); err != nil {
			return codesign.OutcomeUnknown, failure.Fail(fmt.Sprintf("%s holds no %s, which .press.toml signs inside it", a.at, part.Path), "")
		}
		outcome, err := s.Ensure(ctx, codeOf(at, part, base), t)
		if err != nil {
			return codesign.OutcomeUnknown, err
		}
		partSigned = partSigned || outcome == codesign.OutcomeSigned
	}
	whole := codeOf(a.at, a.app.Part, base)
	if !partSigned {
		return s.Ensure(ctx, whole, t)
	}
	if err := s.Sign(ctx, whole, t); err != nil {
		return codesign.OutcomeUnknown, err
	}
	if err := s.Check(ctx, whole, t); err != nil {
		return codesign.OutcomeUnknown, err
	}
	return codesign.OutcomeSigned, nil
}

// signer signs with the account's one Developer ID identity in the signing
// keychain, unlocking it first.
func signer(ctx context.Context, j *job.Job) (codesign.Signer, error) {
	id, err := j.Keychain.One(ctx, j.Account.DeveloperID, j.Account.Team)
	if err != nil {
		return codesign.Signer{}, err
	}
	return codesign.Signer{R: j.Runner, Identity: id, Team: j.Account.Team, Temp: j.Temp}, nil
}

// codeOf is part found at at, its entitlements in base.
func codeOf(at string, part config.Part, base string) codesign.Code {
	c := codesign.Code{Path: at, Identifier: part.Identifier}
	if part.Entitlements != "" {
		c.Entitlements = filepath.Join(base, part.Entitlements)
	}
	return c
}

// binaryCode is the project's binary found at at.
func binaryCode(j *job.Job, at string) codesign.Code {
	return codesign.Code{Path: at, Identifier: j.Project.Binary.Identifier}
}

// signingTimestamp is the timestamp j signs with and checks for: none with
// --dev.
func signingTimestamp(j *job.Job) codesign.Timestamp {
	if j.Dev {
		return codesign.TimestampNone
	}
	return codesign.TimestampSecure
}
