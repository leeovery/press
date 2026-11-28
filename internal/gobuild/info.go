package gobuild

import (
	"context"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/runner"
)

// Info is the build settings go stamped into a binary, as go version -m
// shows them.
type Info struct {
	// Package is the import path of the main package it was built from;
	// Toolchain the Go that built it, as go1.27.2.
	Package, Toolchain string
	// Target is the system and chip it was built for.
	Target config.Target
	// Tags are the build tags it was built with, sorted.
	Tags []string
	// CGO is its CGO_ENABLED.
	CGO string
	// Alike are the settings go stamped that every target of a release
	// builds with alike, by name, as alikeSettings names them.
	Alike map[string]string
	// Stamped are the settings a release builds without that go stamped,
	// by name: GOEXPERIMENT and GOFIPS140 where they're set, and the chip's
	// level, GOAMD64 or GOARM64.
	Stamped map[string]string
	// Revision is the commit it was built from, "" where go stamped none;
	// Modified that the checkout it was built in had changes.
	Revision string
	Modified bool
}

// ReadInfo is the build settings go stamped into the binary at path.
func ReadInfo(ctx context.Context, r runner.Runner, path string) (Info, error) {
	res, err := runner.Must(ctx, r, runner.Command{Name: "go", Args: []string{"version", "-m", path}, Env: Cleared()}, "go version -m can't read "+path+"'s build settings")
	if err != nil {
		return Info{}, err
	}
	return parseInfo(res.Stdout), nil
}

// alikeSettings are the build settings every target of a release builds
// with alike. GOOS, GOARCH, a chip's level, -ldflags, and CC, CXX and the
// CGO_ flags aren't among them: a build may set them for a target alone.
func alikeSettings() []string {
	return []string{"-buildmode", "-compiler", "-gcflags", "-asmflags", "-pgo", "-race", "-msan", "-asan", "-tags", "-trimpath", "DefaultGODEBUG"}
}

// parseInfo reads go version -m's first line, "<path>: <toolchain>", its
// path line, "\tpath\t<package>", and its build lines, each
// "\tbuild\t<key>=<value>": any other line, or a build line without a
// value, says nothing press reads.
func parseInfo(text string) Info {
	settings := map[string]string{}
	pkg, toolchain := "", ""
	for i, line := range slices.Collect(strings.Lines(text)) {
		line = strings.TrimRight(line, "\r\n")
		if at := strings.LastIndex(line, ": "); i == 0 && at >= 0 {
			toolchain = line[at+2:]
		}
		if path, isPath := strings.CutPrefix(line, "\tpath\t"); isPath {
			pkg = path
		}
		setting, isBuild := strings.CutPrefix(line, "\tbuild\t")
		if key, value, found := strings.Cut(setting, "="); isBuild && found {
			settings[key] = value
		}
	}
	var tags []string
	for tag := range strings.SplitSeq(settings["-tags"], ",") {
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	stamped := map[string]string{}
	for _, s := range releaseSettings() {
		if value, found := settings[s.name]; found {
			stamped[s.name] = value
		}
	}
	alike := map[string]string{}
	for _, name := range alikeSettings() {
		if value, found := settings[name]; found {
			alike[name] = value
		}
	}
	return Info{
		Package:   pkg,
		Toolchain: toolchain,
		Target:    config.Target{OS: settings["GOOS"], Arch: settings["GOARCH"]},
		Tags:      tags,
		CGO:       settings["CGO_ENABLED"],
		Alike:     alike,
		Stamped:   stamped,
		Revision:  settings["vcs.revision"],
		Modified:  settings["vcs.modified"] == "true",
	}
}

// Unlike is the first way a binary's build differs from another's that it
// should be built as, each side as go version -m words it.
type Unlike struct{ Got, Want string }

// Unlike says the first way i wasn't built as o was, among its package,
// its toolchain and the settings alikeSettings names, and whether it
// differs at all.
func (i Info) Unlike(o Info) (Unlike, bool) {
	switch {
	case i.Package != o.Package:
		return Unlike{Got: "package " + i.Package, Want: "package " + o.Package}, true
	case i.Toolchain != o.Toolchain:
		return Unlike{Got: i.Toolchain, Want: o.Toolchain}, true
	}
	for _, name := range alikeSettings() {
		if got, want := worded(i.Alike, name), worded(o.Alike, name); got != want {
			return Unlike{Got: got, Want: want}, true
		}
	}
	return Unlike{}, false
}

// worded is the setting name in settings, as go version -m words it, or
// "no <name>" where go stamped none.
func worded(settings map[string]string, name string) string {
	value, found := settings[name]
	if !found {
		return "no " + name
	}
	return name + "=" + value
}

// Unasked are the settings go stamped into a release that it builds
// without, each "<name>=<value>", in the order releaseSettings has them: an
// experiment or a FIPS 140 mode at all, or a chip's level other than its
// baseline, GOAMD64=v1 or GOARM64=v8.0.
func (i Info) Unasked() []string {
	var unasked []string
	for _, s := range releaseSettings() {
		value, stamped := i.Stamped[s.name]
		if stamped && !slices.Contains(s.stamps, value) {
			unasked = append(unasked, s.name+"="+value)
		}
	}
	return unasked
}
