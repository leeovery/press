package devid

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/gobuild"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/runner"
)

// built is a binary built for target at path, and the build settings go
// stamped into it, none for an other binary.
type built struct {
	path   string
	target config.Target
	info   gobuild.Info
}

// buildBinary runs the binary's build command for t, then checks what it
// built as CheckBinary does, and a go binary's stamp, so one built from
// another commit is refused, naming it, before any binary is run.
func buildBinary(ctx context.Context, j *job.Job, t config.Target) (built, error) {
	p, b := j.Project, j.Project.Binary
	out := j.Work.Binary(t, p.Name)
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return built{}, fmt.Errorf("make the folder %s for %s is built in: %w", p.Name, t, err)
	}
	values := templates(j, out)
	values["os"], values["arch"] = t.OS, t.Arch
	env := gobuild.Cleared()
	if b.Kind == config.BinaryKindGo {
		env = gobuild.Env(*b, t)
	}
	if err := runBuild(ctx, j, config.FillShell(b.Build, values), env, fmt.Sprintf("%s's build for %s failed", p.Name, t)); err != nil {
		return built{}, err
	}
	if err := emptyTemp(j); err != nil {
		return built{}, err
	}
	if !files.IsRegular(out) {
		return built{}, failure.Fail(fmt.Sprintf("the build for %s left no binary at %s", t, out), "the build writes the binary at {out}")
	}
	info, err := checkMade(ctx, j, out, t)
	if err != nil {
		return built{}, err
	}
	if b.Kind == config.BinaryKindGo {
		if err := checkStamp(out, info, j.Commit); err != nil {
			return built{}, err
		}
	}
	j.Log.Sayf("Built %s for %s", p.Name, t)
	return built{path: out, target: t, info: info}, nil
}

// checkBuilt checks the version of what's built: the binary built for this
// Mac's chip is run for it, which proves the version it stamped, its own
// alone. Every go binary must then be built as that one was, else as the
// first built where none is for this Mac's chip, which runs none, as for
// a linux binary. A go build under -trimpath records no -ldflags, so a
// build stamping another version for one target alone isn't caught.
func checkBuilt(ctx context.Context, j *job.Job, builds []built) error {
	run, err := runTarget(ctx, j)
	if err != nil {
		return err
	}
	like := builds[0]
	if i := slices.IndexFunc(builds, func(b built) bool { return b.target == run }); i >= 0 {
		like = builds[i]
		if err := checkVersion(ctx, j, like.path, run); err != nil {
			return err
		}
	}
	if j.Project.Binary.Kind != config.BinaryKindGo {
		return nil
	}
	for _, b := range builds {
		if err := checkAlike(b, like); err != nil {
			return err
		}
	}
	return nil
}

// CheckBinary refuses the binary at path, built for t, where it isn't what
// .press.toml asks for: a go binary's build settings must name t, exactly
// binary.tags and binary.cgo, and no setting a release builds without; a
// Mac binary's chips must hold t's; and, where it's built for this Mac's
// chip, run with binary.version_flags it must print binary.version, of
// j.Version. A binary for any other target isn't run, so is checked by its
// build alone: Build proved it built as the one run was.
func CheckBinary(ctx context.Context, j *job.Job, path string, t config.Target) error {
	if _, err := checkMade(ctx, j, path, t); err != nil {
		return err
	}
	run, err := runTarget(ctx, j)
	if err != nil || t != run {
		return err
	}
	return checkVersion(ctx, j, path, t)
}

// runTarget is the one target whose binary press runs for its version: the
// Mac's, for this Mac's chip. Another Mac binary would need Rosetta, or an
// Intel Mac, to run.
func runTarget(ctx context.Context, j *job.Job) (config.Target, error) {
	arch, err := hostArch(ctx, j)
	return config.Target{OS: "darwin", Arch: arch}, err
}

// checkMade refuses the binary at path where it wasn't built as asked: a go
// binary by its build settings, which it gives, a Mac binary by its chips
// too. lipo reads Mach-O alone, so an other binary for linux is checked by
// nothing but being there.
func checkMade(ctx context.Context, j *job.Job, path string, t config.Target) (gobuild.Info, error) {
	b := j.Project.Binary
	var info gobuild.Info
	if b.Kind == config.BinaryKindGo {
		var err error
		if info, err = gobuild.ReadInfo(ctx, j.Runner, path); err != nil {
			return gobuild.Info{}, err
		}
		if err := checkSettings(path, info, *b, t); err != nil {
			return gobuild.Info{}, err
		}
	}
	if !t.Darwin() {
		return info, nil
	}
	return info, checkChips(ctx, j, path, t)
}

// checkSettings refuses a go binary built for other than t, with tags or
// cgo other than b's, or with a setting a release builds without.
func checkSettings(path string, info gobuild.Info, b config.Binary, t config.Target) error {
	if info.Target != t {
		return failure.Fail(fmt.Sprintf("%s was built for %s, not %s", path, info.Target, t), "build it with the GOOS and GOARCH press sets for each target")
	}
	if want := slices.Sorted(slices.Values(b.Tags)); !slices.Equal(info.Tags, want) {
		return failure.Fail(
			fmt.Sprintf("%s was built with tags %s, not %s, as binary.tags says", path, tagList(info.Tags), tagList(want)),
			"binary.tags lists exactly the tags the build passes to go build",
		)
	}
	if want := gobuild.CGO(b); info.CGO != want {
		return failure.Fail(
			fmt.Sprintf("%s was built with CGO_ENABLED=%s, not %s, as binary.cgo says", path, info.CGO, want),
			"build it with the CGO_ENABLED press sets",
		)
	}
	if unasked := info.Unasked(); len(unasked) > 0 {
		var names []string
		for _, s := range unasked {
			name, _, _ := strings.Cut(s, "=")
			names = append(names, name)
		}
		unless := ""
		if slices.Contains(names, "GOEXPERIMENT") {
			unless = ", unless the Go toolchain sets GOEXPERIMENT itself"
		}
		fix := "go env -u " + strings.Join(names, " ") + " clears what go env -w set" + unless + ", and the build command sets none of its own"
		return failure.Fail(fmt.Sprintf("%s was built with %s, which a release builds without", path, strings.Join(unasked, " and ")), fix)
	}
	return nil
}

// tagList is tags as a message names them.
func tagList(tags []string) string {
	if len(tags) == 0 {
		return "none"
	}
	return strings.Join(tags, ",")
}

// checkStamp refuses a go binary go didn't stamp as built from commit with
// nothing changed beside it, which the release tool would tag as what was
// built.
func checkStamp(path string, info gobuild.Info, commit string) error {
	switch {
	case info.Revision == "":
		return failure.Fail(path+" names no commit go stamped, so it can't be told built from "+commit, "build it in the worktree press made, without -buildvcs=false")
	case info.Revision != commit:
		return failure.Fail(fmt.Sprintf("%s was built from %s, not %s, the commit this release builds", path, info.Revision, commit), "build it in the worktree press made, not another checkout")
	case info.Modified:
		return failure.Fail(
			path+" was built with changes beside "+commit+": go stamped it vcs.modified=true",
			"the build writes nothing into the worktree that git doesn't ignore: write it to {temp} or {out}, or have git ignore it",
		)
	}
	return nil
}

// checkAlike refuses the go binary b where it wasn't built as like was:
// from the same package, by the same Go, with the settings every target
// builds with alike. checkSettings and checkStamp hold the rest for every
// binary: its own target, binary.tags and binary.cgo, and the commit,
// unmodified.
func checkAlike(b, like built) error {
	if d, differs := b.info.Unlike(like.info); differs {
		return failure.Fail(
			fmt.Sprintf("%s was built with %s, not %s, as %s was", b.path, d.Got, d.Want, like.path),
			"binary.build builds every target alike, but for its {os} and {arch}",
		)
	}
	return nil
}

// checkChips refuses a Mac binary lipo doesn't name t's chip among those
// it's built for.
func checkChips(ctx context.Context, j *job.Job, path string, t config.Target) error {
	res, err := runner.Must(ctx, j.Runner, runner.Command{Name: "lipo", Args: []string{"-archs", path}}, "lipo can't name the chips "+path+" is built for")
	if err != nil {
		return err
	}
	chips := strings.Fields(res.Stdout)
	if want := gobuild.Chip(t); !slices.Contains(chips, want) {
		return failure.Fail(fmt.Sprintf("%s is built for %s, not %s", path, strings.Join(chips, " "), want), "build it for "+t.String()+", as {os} and {arch} name it")
	}
	return nil
}

// checkVersion refuses the binary at path, built for t, this Mac's chip,
// where run it doesn't print binary.version of j.Version.
func checkVersion(ctx context.Context, j *job.Job, path string, t config.Target) error {
	b := j.Project.Binary
	home, err := os.MkdirTemp(j.Temp, "press-home-")
	if err != nil {
		return fmt.Errorf("make a scratch home to run %s in: %w", path, err)
	}
	defer func() { _ = os.RemoveAll(home) }()
	got, err := gobuild.RunVersion(ctx, j.Runner, gobuild.VersionRun{Path: path, Target: t, Flags: b.VersionFlags, Home: home})
	if err != nil {
		return err
	}
	if want := config.Fill(b.Version, map[string]string{"version": j.Version}); got != want {
		return failure.Fail(fmt.Sprintf("%s reports %q, not %q", path, got, want), "binary.version says what the binary prints, run with binary.version_flags")
	}
	return nil
}
