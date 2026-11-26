package gobuild

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// versionWait bounds a run of a binary built, which might wait on something
// a version flag shouldn't: long enough for Rosetta to translate it first.
const versionWait = time.Minute

// VersionRun is a run of a binary built, to read its version.
type VersionRun struct {
	// Path is the binary; Target what it was built for, whose chip runs it.
	Path   string
	Target config.Target
	// Flags are its version flags.
	Flags []string
	// Home is a scratch folder, its HOME.
	Home string
}

// Chip is the Mach-O name of t's chip, as arch and lipo name it.
func Chip(t config.Target) string {
	if t.Arch == "amd64" {
		return "x86_64"
	}
	return t.Arch
}

// RunVersion is what the binary prints, run as its chip with its flags, in
// an environment of its own: the scratch home, and PATH=/usr/bin:/bin, so
// nothing of the Mac's settings shapes it. Where it can't run, it's refused
// saying why: an Intel Mac, or no Rosetta. Where it ran and didn't print its
// version, it's refused with the first line of its stderr, or else its
// stdout, its reason, which the Python press left out. The run is bounded
// by versionWait, where the Python press's wasn't, so a binary waiting on
// what its version flags shouldn't fails rather than holding the release.
func RunVersion(ctx context.Context, r runner.Runner, v VersionRun) (string, error) {
	c := runner.Command{
		Name:     "arch",
		Args:     append([]string{"-" + Chip(v.Target), v.Path}, v.Flags...),
		Env:      []string{"HOME=" + v.Home, "PATH=/usr/bin:/bin"},
		CleanEnv: true,
		Timeout:  versionWait,
	}
	res := r.Run(ctx, c)
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("run %s for its version: %w", v.Path, err)
	}
	if res.OK() {
		return strings.TrimSpace(res.Stdout), nil
	}
	if err := cantRun(ctx, r, v); err != nil {
		return "", err
	}
	return "", noVersion(v, c, res)
}

// cantRun says why this Mac can't run v's binary, nil where it can: an
// Intel Mac runs no Apple-silicon binary, and a Mac without Rosetta no
// Intel one.
func cantRun(ctx context.Context, r runner.Runner, v VersionRun) error {
	if Chip(v.Target) == "x86_64" {
		rosetta := r.Run(ctx, runner.Command{Name: "arch", Args: []string{"-x86_64", "/usr/bin/true"}})
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("ask whether Rosetta runs: %w", err)
		}
		if !rosetta.OK() {
			return failure.Fail(v.Path+" needs Rosetta to run, so its version can't be checked", "install it with softwareupdate --install-rosetta --agree-to-license")
		}
		return nil
	}
	silicon, err := AppleSilicon(ctx, r)
	if err != nil || silicon {
		return err
	}
	return failure.Fail(v.Path+" doesn't run on this Intel Mac, so its version can't be checked", "a release needs an Apple-silicon Mac with Rosetta")
}

// AppleSilicon reports whether this Mac is Apple silicon, as sysctl says:
// 1 on one, and nothing on an Intel Mac, which has no such key.
func AppleSilicon(ctx context.Context, r runner.Runner) (bool, error) {
	res := r.Run(ctx, runner.Command{Name: "sysctl", Args: []string{"-in", "hw.optional.arm64"}})
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("ask whether this Mac is Apple silicon: %w", err)
	}
	return strings.TrimSpace(res.Stdout) == "1", nil
}

// noVersion refuses v's binary, run as c, where it came to res without
// printing its version, saying its reason: the first line of its stderr,
// or else of its stdout, as a Go binary says an unknown flag before its
// usage, and a panic before its stack.
func noVersion(v VersionRun, c runner.Command, res runner.Result) error {
	what := fmt.Sprintf("%s didn't print its version, run as %s", v.Path, c)
	if reason := cmp.Or(firstLine(res.Stderr), firstLine(res.Stdout)); reason != "" {
		what += ": " + reason
	}
	return failure.Fail(what, "binary.version_flags are the flags that make it print its version")
}

// firstLine is the first line of text that says anything, "" for none.
func firstLine(text string) string {
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
