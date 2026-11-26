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
	// Target is the system and chip it was built for.
	Target config.Target
	// Tags are the build tags it was built with, sorted.
	Tags []string
	// CGO is its CGO_ENABLED.
	CGO string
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

// parseInfo reads go version -m's build lines, each "\tbuild\t<key>=<value>":
// any other line, or a build line without a value, says nothing press reads.
func parseInfo(text string) Info {
	settings := map[string]string{}
	for line := range strings.Lines(text) {
		setting, isBuild := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "\tbuild\t")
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
	return Info{
		Target:   config.Target{OS: settings["GOOS"], Arch: settings["GOARCH"]},
		Tags:     tags,
		CGO:      settings["CGO_ENABLED"],
		Stamped:  stamped,
		Revision: settings["vcs.revision"],
		Modified: settings["vcs.modified"] == "true",
	}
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
