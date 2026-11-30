// Package keychain is the signing keychain: unlocking it from the password
// machine.toml names, without the password ever reaching a log; checking
// it's first on the search list, where codesign finds its key; the one
// identity of a kind it signs with, and its team; and a trial signing that
// fails a check where macOS would ask on the screen.
package keychain

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// Keychain is the signing keychain as machine.toml has it.
type Keychain struct {
	// Path is its file.
	Path string
	// PasswordVariable names the environment variable holding its password,
	// and PasswordFile a zsh file that sets it, read where the environment's
	// is missing or doesn't open it.
	PasswordVariable, PasswordFile string
	// Fix is what puts the keychain right on this Mac, said with any failure
	// about it or its identities: machine.toml's, else the page setting one
	// up.
	Fix string
	// TrialProgram is the small binary a trial signing signs a copy of.
	TrialProgram string

	r        runner.Runner
	getenv   func(string) string
	unlocked bool
	chosen   map[choice]Identity
}

// choice is the kind and team of an identity One found.
type choice struct{ kind, team string }

// Identity is a codesigning identity: its certificate's SHA-1, which press
// signs by, its name, and the keychain holding it.
type Identity struct {
	SHA1, Name, Keychain string
}

// identityLine is a line of security find-identity: an identity's SHA-1 and
// name.
var identityLine = regexp.MustCompile(`(?m)^\s*\d+\)\s+([0-9A-F]{40})\s+"([^"]*)"\s*$`)

// New is the signing keychain m names, its commands run by r, its password
// read through getenv, and its trials signing a copy of trial.
func New(r runner.Runner, getenv func(string) string, m config.Machine, trial string) *Keychain {
	return &Keychain{
		Path:             m.Keychain,
		PasswordVariable: m.PasswordVariable,
		PasswordFile:     m.PasswordFile,
		Fix:              cmp.Or(m.Fixes.Signing, "set the signing keychain up as "+failure.Doc("signing-keychain.md")+" says"),
		TrialProgram:     trial,
		r:                r,
		getenv:           getenv,
	}
}

// Unlock unlocks the keychain with the environment's password, then the
// file's where that's missing or doesn't open it and the file's differs,
// and checks it's first on the search list. Once it has, it does nothing.
func (k *Keychain) Unlock(ctx context.Context) error {
	if k.unlocked {
		return nil
	}
	if !files.IsRegular(k.Path) {
		return failure.Fail("there's no signing keychain at "+k.Path, k.Fix)
	}
	if err := k.open(ctx); err != nil {
		return err
	}
	first, err := k.firstOnSearchList(ctx)
	if err != nil {
		return err
	}
	if first != k.Path {
		return failure.Fail("the signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names", k.Fix)
	}
	k.unlocked = true
	return nil
}

// open unlocks the keychain: the environment's password first, and the
// file's only where that's missing or fails.
func (k *Keychain) open(ctx context.Context) error {
	env := k.getenv(k.PasswordVariable)
	if env != "" {
		opened, err := k.opens(ctx, env)
		if opened || err != nil {
			return err
		}
	}
	file, err := k.fromFile(ctx)
	if err != nil {
		return err
	}
	if env == "" && file == "" {
		where := ""
		if k.PasswordFile != "" {
			where = ", nor in " + k.PasswordFile
		}
		return failure.Fail(k.PasswordVariable+" isn't set"+where+", so the signing keychain can't be unlocked", k.Fix)
	}
	if file != "" && file != env {
		opened, err := k.opens(ctx, file)
		if opened || err != nil {
			return err
		}
	}
	return failure.Fail("the signing keychain doesn't open with "+k.PasswordVariable+", the environment's or the file's", k.Fix)
}

// opens reports whether password unlocks the keychain. The password goes
// on stdin, never the command line, where any process could read it: with
// no terminal, as Exec gives none, security reads it from there (measured
// on macOS 26).
func (k *Keychain) opens(ctx context.Context, password string) (bool, error) {
	res := k.r.Run(ctx, runner.Command{Name: "security", Args: []string{"unlock-keychain", k.Path}, Input: password + "\n", Secret: true})
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("unlock the signing keychain: %w", err)
	}
	return res.OK(), nil
}

// fromFile is the password the password file sets, "" where there's no file
// or it sets none.
func (k *Keychain) fromFile(ctx context.Context) (string, error) {
	if k.PasswordFile == "" || !files.IsRegular(k.PasswordFile) {
		return "", nil
	}
	script := "source " + shell.Quote(k.PasswordFile) + ` && print -rn -- "${` + k.PasswordVariable + `-}"`
	res := k.r.Run(ctx, runner.Command{Name: "zsh", Args: []string{"-fc", script}, Secret: true})
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("read the signing keychain's password file: %w", err)
	}
	if !res.OK() {
		return "", nil
	}
	return res.Stdout, nil
}

// firstOnSearchList is the keychain first on the user's search list.
func (k *Keychain) firstOnSearchList(ctx context.Context) (string, error) {
	res, err := k.must(ctx, runner.Command{Name: "security", Args: []string{"list-keychains", "-d", "user"}}, "security can't list the keychains")
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(strings.TrimSpace(res.Stdout), "\n")
	return strings.Trim(strings.TrimSpace(first), `"`), nil
}

// Identities are the keychain's valid codesigning identities of kind, as
// Developer ID Application, unlocking it first.
func (k *Keychain) Identities(ctx context.Context, kind string) ([]Identity, error) {
	if err := k.Unlock(ctx); err != nil {
		return nil, err
	}
	res, err := k.must(ctx, runner.Command{Name: "security", Args: []string{"find-identity", "-v", "-p", "codesigning", k.Path}}, "security can't list the signing keychain's identities")
	if err != nil {
		return nil, err
	}
	var found []Identity
	for _, m := range identityLine.FindAllStringSubmatch(res.Stdout, -1) {
		if strings.HasPrefix(m[2], kind+": ") {
			found = append(found, Identity{SHA1: m[1], Name: m[2], Keychain: k.Path})
		}
	}
	return found, nil
}

// One is the one valid identity of kind the keychain signs with, its
// certificate of team: refused where there's none, more than one, or one
// of another team. Once found, it's found again without asking security.
func (k *Keychain) One(ctx context.Context, kind, team string) (Identity, error) {
	if id, found := k.chosen[choice{kind, team}]; found {
		return id, nil
	}
	id, err := k.one(ctx, kind, team)
	if err != nil {
		return Identity{}, err
	}
	if k.chosen == nil {
		k.chosen = map[choice]Identity{}
	}
	k.chosen[choice{kind, team}] = id
	return id, nil
}

func (k *Keychain) one(ctx context.Context, kind, team string) (Identity, error) {
	found, err := k.Identities(ctx, kind)
	if err != nil {
		return Identity{}, err
	}
	switch len(found) {
	case 0:
		return Identity{}, failure.Fail(fmt.Sprintf("the signing keychain has no valid %s identity to sign with", kind), k.Fix)
	case 1:
	default:
		return Identity{}, failure.Fail(fmt.Sprintf("the signing keychain has %d valid %s identities, and press signs with one", len(found), kind), failure.JoinFixes("remove all but one from it", k.Fix))
	}
	id := found[0]
	got, err := k.CertificateTeam(ctx, id)
	if err != nil {
		return Identity{}, err
	}
	if got != team {
		return Identity{}, failure.Fail(fmt.Sprintf("the signing keychain's %s identity, %s, is of team %s, not %s, as account.toml says", kind, id.Name, cmp.Or(got, "none its certificate names"), team), k.Fix)
	}
	return id, nil
}

// must runs c as runner.Must does, its failure saying what puts the
// keychain right on this Mac.
func (k *Keychain) must(ctx context.Context, c runner.Command, why string) (runner.Result, error) {
	res, err := runner.Must(ctx, k.r, c, why)
	if e, isFailure := errors.AsType[*failure.Error](err); isFailure && e.Fix == "" {
		e.Fix = k.Fix
	}
	return res, err
}
