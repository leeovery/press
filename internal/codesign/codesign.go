// Package codesign is press's codesign: signing a part of a release with the
// signing keychain's identity, and what differs between a part's signature
// and the one .press.toml says it should carry.
package codesign

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/bundle"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/runner"
)

// Timestamp is the time a signature carries: Apple's secure timestamp, as
// what ships must, or none, as for builds that never leave the Mac.
type Timestamp int

// The timestamps. The zero value is a release's.
const (
	// TimestampSecure is a secure timestamp from Apple's server.
	TimestampSecure Timestamp = iota
	// TimestampNone is none: press's --dev.
	TimestampNone
)

func (t Timestamp) String() string {
	switch t {
	case TimestampSecure:
		return "secure"
	case TimestampNone:
		return "none"
	}
	return fmt.Sprintf("Timestamp(%d)", int(t))
}

// flag is codesign's flag asking for t.
func (t Timestamp) flag() string {
	if t == TimestampNone {
		return "--timestamp=none"
	}
	return "--timestamp"
}

// Outcome is what Ensure did to code.
type Outcome int

// The outcomes. The zero value is unknown, as beside an error.
const (
	// OutcomeUnknown is no claim of what was done.
	OutcomeUnknown Outcome = iota
	// OutcomeAlreadySigned is code found signed as .press.toml says, and
	// left as it was.
	OutcomeAlreadySigned
	// OutcomeSigned is code signed.
	OutcomeSigned
)

// String is o as press says it of a part: "Already signed" or "Signed".
func (o Outcome) String() string {
	switch o {
	case OutcomeUnknown:
		return "Unknown"
	case OutcomeAlreadySigned:
		return "Already signed"
	case OutcomeSigned:
		return "Signed"
	}
	return fmt.Sprintf("Outcome(%d)", int(o))
}

// Code is a part of a release where it's found: its path, the identifier
// it's signed as, and the entitlements file it's signed with, "" for none.
type Code struct {
	Path, Identifier, Entitlements string
}

// Signer signs code with one identity of the signing keychain, and checks
// code is signed with it, of Team, as .press.toml says. Temp is the folder
// a check extracts the certificates code is signed with in.
type Signer struct {
	R        runner.Runner
	Identity keychain.Identity
	Team     string
	Temp     string
}

// keyFix is what lets codesign use the signing keychain's key, where it says
// keychain.LockedKey.
const keyFix = "the signing keychain may have locked again, and running press again unlocks it; or macOS may be asking on the Mac's screen to let codesign use its key, and security set-key-partition-list lets codesign use it with no dialog"

// Sign signs c, with the hardened runtime and the timestamp t: a bundle as
// its Info.plist names it, checked first to be c's identifier, and a bare
// binary as c's identifier. Entitlements press can't read are refused before
// codesign is asked.
func (s Signer) Sign(ctx context.Context, c Code, t Timestamp) error {
	if err := c.readableEntitlements(); err != nil {
		return err
	}
	args := []string{"--force", "--options", "runtime", t.flag(), "--keychain", s.Identity.Keychain, "--sign", s.Identity.SHA1}
	if bundle.IsBundle(c.Path) {
		if err := bundle.CheckIdentifier(ctx, s.R, c.Path, c.Identifier); err != nil {
			return err
		}
	} else {
		args = append(args, "--identifier", c.Identifier)
	}
	if c.Entitlements != "" {
		args = append(args, "--entitlements", c.Entitlements)
	}
	res, err := runner.Try(ctx, s.R, runner.Command{Name: "codesign", Args: append(args, c.Path)}, "sign "+c.Path)
	if err != nil || res.OK() {
		return err
	}
	what := fmt.Sprintf("codesign couldn't sign %s: %s", c.Path, cmp.Or(res.Both(), fmt.Sprintf("it exited %d", res.Code)))
	if strings.Contains(res.Both(), keychain.LockedKey) {
		return failure.Fail(what, keyFix)
	}
	return failure.Fail(what, "")
}

// Ensure signs c where its signature isn't as .press.toml says, then checks
// it is, saying which it did: OutcomeUnknown with an error.
func (s Signer) Ensure(ctx context.Context, c Code, t Timestamp) (Outcome, error) {
	problems, err := s.Problems(ctx, c, t)
	switch {
	case err != nil:
		return OutcomeUnknown, err
	case len(problems) == 0:
		return OutcomeAlreadySigned, nil
	}
	if err := s.Sign(ctx, c, t); err != nil {
		return OutcomeUnknown, err
	}
	if err := s.Check(ctx, c, t); err != nil {
		return OutcomeUnknown, err
	}
	return OutcomeSigned, nil
}

// Check refuses c where its signature isn't as .press.toml says, saying
// what differs.
func (s Signer) Check(ctx context.Context, c Code, t Timestamp) error {
	problems, err := s.Problems(ctx, c, t)
	if err != nil || len(problems) == 0 {
		return err
	}
	return failure.Failf("%s isn't signed as .press.toml says: %s", c.Path, strings.Join(problems, "; "))
}

// Problems is what differs between c's signature and the one .press.toml
// says it carries, none where nothing does: that it's there and verifies,
// deep for a bundle; its identifier; that its leaf certificate is the
// identity's, by its SHA-1, as a certificate renewed keeps its name; its
// team and hardened runtime;
// a secure timestamp where t asks for one; and its entitlements, each side
// laid out by plutil, as codesign prints them laid out its own way.
// Entitlements press can't read are refused.
func (s Signer) Problems(ctx context.Context, c Code, t Timestamp) ([]string, error) {
	_, err := os.Lstat(c.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return []string{c.Path + " isn't there"}, nil
	case err != nil:
		return nil, fmt.Errorf("check the signature of %s: %w", c.Path, err)
	}
	if err := c.readableEntitlements(); err != nil {
		return nil, err
	}
	verify := []string{"--verify", "--strict"}
	if bundle.IsBundle(c.Path) {
		verify = append(verify, "--deep")
	}
	verified, err := s.verify(ctx, append(verify, c.Path))
	if err != nil {
		return nil, err
	}
	if !verified.OK() {
		return []string{"its signature doesn't verify: " + verified.Both()}, nil
	}
	shown, err := runner.Must(ctx, s.R, runner.Command{Name: "codesign", Args: []string{"-dvv", c.Path}}, "codesign can't show how "+c.Path+" is signed")
	if err != nil {
		return nil, err
	}
	leaf, err := LeafSHA1(ctx, s.R, c.Path, s.Temp)
	if err != nil {
		return nil, err
	}
	problems := s.detailProblems(shown.Both(), leaf, c, t)
	differ, err := s.entitlementsDiffer(ctx, c)
	switch {
	case err != nil:
		return nil, err
	case differ && c.Entitlements != "":
		problems = append(problems, "its entitlements aren't .press.toml's")
	case differ:
		problems = append(problems, "it has entitlements .press.toml doesn't give it")
	}
	return problems, nil
}

// detailProblems is what shown, codesign -dvv's words, and leaf, the SHA-1
// of the certificate it was signed with, say differs from c signed by s with
// the timestamp t.
func (s Signer) detailProblems(shown, leaf string, c Code, t Timestamp) []string {
	lines := strings.Split(shown, "\n")
	var problems []string
	if !slices.Contains(lines, "Identifier="+c.Identifier) {
		problems = append(problems, "not signed as "+c.Identifier)
	}
	if problem := s.signerProblem(lines, leaf); problem != "" {
		problems = append(problems, problem)
	}
	if !slices.Contains(lines, "TeamIdentifier="+s.Team) {
		problems = append(problems, "not of team "+s.Team)
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "CodeDirectory") && strings.Contains(l, "(runtime)") }) {
		problems = append(problems, "no hardened runtime")
	}
	if t == TimestampSecure && !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "Timestamp=") }) {
		problems = append(problems, "no secure timestamp")
	}
	return problems
}

// signerProblem is what's wrong with who signed it, "" where nothing is:
// leaf is the SHA-1 of the certificate it was signed with, and lines are
// codesign -dvv's, whose first Authority names that certificate. One of the
// identity's name but not its own, as the certificate a renewal replaced,
// is said apart, with both SHA-1s, as codesign shows the same name for each.
func (s Signer) signerProblem(lines []string, leaf string) string {
	switch {
	case leaf == s.Identity.SHA1:
		return ""
	case leaf != "" && firstAuthority(lines) == s.Identity.Name:
		return fmt.Sprintf("signed by another certificate named %s: its SHA-1 is %s, not %s", s.Identity.Name, leaf, s.Identity.SHA1)
	}
	return "not signed by " + s.Identity.Name
}

// firstAuthority is the name of the certificate codesign -dvv's lines say
// signed it, the first of its chain, "" where there's none.
func firstAuthority(lines []string) string {
	for _, line := range lines {
		if name, found := strings.CutPrefix(line, "Authority="); found {
			return name
		}
	}
	return ""
}

// entitlementsDiffer reports whether the entitlements c is signed with
// aren't those of its entitlements file: none where it has none.
func (s Signer) entitlementsDiffer(ctx context.Context, c Code) (bool, error) {
	shown, err := runner.Must(ctx, s.R, runner.Command{Name: "codesign", Args: []string{"-d", "--entitlements", "-", "--xml", c.Path}}, "codesign can't read the entitlements "+c.Path+" is signed with")
	if err != nil {
		return false, err
	}
	signed := ""
	if text := strings.TrimSpace(shown.Stdout); text != "" {
		res, err := runner.Must(ctx, s.R, runner.Command{Name: "plutil", Args: []string{"-convert", "xml1", "-o", "-", "-"}, Input: text}, "plutil can't read the entitlements "+c.Path+" is signed with")
		if err != nil {
			return false, err
		}
		signed = res.Stdout
	}
	wanted := ""
	if c.Entitlements != "" {
		res, err := runner.Must(ctx, s.R, runner.Command{Name: "plutil", Args: []string{"-convert", "xml1", "-o", "-", c.Entitlements}}, "plutil can't read "+c.Entitlements)
		if err != nil {
			return false, err
		}
		wanted = res.Stdout
	}
	return signed != wanted, nil
}

// verify runs codesign --verify with args, checking the signature of what
// they end with, and what it came to: a signature that doesn't verify is
// an answer, not a failure.
func (s Signer) verify(ctx context.Context, args []string) (runner.Result, error) {
	return runner.Try(ctx, s.R, runner.Command{Name: "codesign", Args: args}, "check the signature of "+args[len(args)-1])
}

// entitlementsFix is what puts right entitlements that aren't where
// .press.toml says.
const entitlementsFix = ".press.toml gives the entitlements file's path in the repository: put the file there, or give the path it's at"

// readableEntitlements refuses c's entitlements file where press can't read
// it, saying whether it isn't there.
func (c Code) readableEntitlements() error {
	if c.Entitlements == "" {
		return nil
	}
	f, err := os.Open(c.Entitlements)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &failure.Error{Kind: failure.KindFailed, What: fmt.Sprintf("there are no entitlements at %s for %s", c.Entitlements, c.Path), Fix: entitlementsFix, Err: err}
	case err != nil:
		return failure.Failf("can't read the entitlements for %s: %w", c.Path, err)
	}
	return f.Close()
}
