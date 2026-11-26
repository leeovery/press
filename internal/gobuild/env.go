// Package gobuild is how press builds and checks a binary: the environment a
// build runs with, Go's own settings cleared; the settings go env -w set; the
// build settings go stamps into a binary; and a run of the binary built, as
// a chip, to read its version.
package gobuild

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// Cleared is the environment that keeps the Mac's Go settings from a run of
// go: GOFLAGS emptied, and no go.work, so the module builds alone.
func Cleared() []string { return []string{"GOFLAGS=", "GOWORK=off"} }

// setting is one of Go's settings a release builds without: its name, the
// values go env gives it where nothing sets it, and those go stamps into a
// build where nothing does.
type setting struct {
	name             string
	defaults, stamps []string
}

// releaseSettings are the settings a release builds without, which a build
// empties and press refuses where go env -w set them. GOTOOLCHAIN isn't
// among them: pinned to local, it would break a project whose go.mod names
// a newer toolchain.
func releaseSettings() []setting {
	return []setting{
		{name: "GOFLAGS", defaults: []string{""}},
		{name: "GOEXPERIMENT", defaults: []string{""}},
		{name: "GOAMD64", defaults: []string{"", "v1"}, stamps: []string{"v1"}},
		{name: "GOARM64", defaults: []string{"", "v8.0"}, stamps: []string{"v8.0"}},
		{name: "GOFIPS140", defaults: []string{"", "off"}},
	}
}

// emptied is the environment emptying each release setting, with no go.work.
func emptied() []string {
	env := []string{"GOWORK=off"}
	for _, s := range releaseSettings() {
		env = append(env, s.name+"=")
	}
	return env
}

// Env is the environment a go build of b for t runs with: no go.work, each
// setting a release builds without emptied, cgo as b asks, and t's system
// and chip. An empty variable doesn't clear what go env -w set, which
// CheckGoEnv refuses.
func Env(b config.Binary, t config.Target) []string {
	return append(emptied(), "CGO_ENABLED="+CGO(b), "GOOS="+t.OS, "GOARCH="+t.Arch)
}

// CGO is the CGO_ENABLED b builds with: "1" where it asks for cgo, else "0".
func CGO(b config.Binary) string {
	if b.CGO {
		return "1"
	}
	return "0"
}

// CheckGoEnv refuses the settings a release builds without where go env -w
// set them: go reads an empty variable as unset, and falls back to its own
// file, so the build's emptying doesn't clear them.
func CheckGoEnv(ctx context.Context, r runner.Runner) error {
	settings := releaseSettings()
	args := []string{"env"}
	for _, s := range settings {
		args = append(args, s.name)
	}
	res, err := runner.Must(ctx, r, runner.Command{Name: "go", Args: args, Env: emptied()}, "go env can't say how Go is set")
	if err != nil {
		return err
	}
	values := strings.Split(strings.TrimSuffix(res.Stdout, "\n"), "\n")
	if len(values) != len(settings) {
		return failure.Failf("go env gave %d values for %d settings: %q", len(values), len(settings), res.Stdout)
	}
	var set []setTo
	for i, s := range settings {
		if v := values[i]; !slices.Contains(s.defaults, v) {
			set = append(set, setTo{name: s.name, value: v})
		}
	}
	return refuseSet(set)
}

// setTo is a setting go env -w set, and its value.
type setTo struct{ name, value string }

// refuseSet refuses the settings go env -w set, saying the go env -u that
// clears them. A toolchain built with an experiment of its own sets
// GOEXPERIMENT itself, which go env -u can't clear.
func refuseSet(set []setTo) error {
	var said, names []string
	for _, s := range set {
		said = append(said, s.name+" to "+s.value)
		names = append(names, s.name)
	}
	experiment := slices.Contains(names, "GOEXPERIMENT")
	switch {
	case len(set) == 0:
		return nil
	case len(set) == 1 && experiment:
		return failure.Fail("go env -w has set "+said[0]+", which would reach a release's build", "go env -u GOEXPERIMENT clears it, unless the Go toolchain sets it itself")
	case len(set) == 1:
		return failure.Fail("go env -w has set "+said[0]+", which would reach a release's build", "go env -u "+names[0]+" clears it")
	}
	fix := "go env -u " + strings.Join(names, " ") + " clears them"
	if experiment {
		fix += ", unless the Go toolchain sets GOEXPERIMENT itself"
	}
	return failure.Fail(
		fmt.Sprintf("go env -w has set %s and %s, which would reach a release's build", strings.Join(said[:len(said)-1], ", "), said[len(said)-1]),
		fix,
	)
}
