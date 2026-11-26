package devid_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/work"
)

// The projects these tests sign, as their .press.toml files say them.
const (
	// sitrepProject ships an app holding a CLI and a helper app, each with
	// entitlements of its own, as a zip.
	sitrepProject = `schema = 2
name = "sitrep"

[[app]]
path = "SitRep.app"
identifier = "com.example.sitrep"
entitlements = "app/SitRep.entitlements"
build = ["app/bundle {dir} {version}"]

[[app.inside]]
path = "Contents/Resources/Plugin/bin/sitrep"
identifier = "com.example.sitrep.cli"
entitlements = "app/CLI.entitlements"

[[app.inside]]
path = "Contents/Helpers/SitRepNotices.app"
identifier = "com.example.sitrep.notices"

[package]
name = "SitRep-{version}.zip"

[output.cask]
`
	// kitProject ships an app beside a binary for each Mac chip.
	kitProject = `schema = 2
name = "kit"

[[app]]
path = "kit.app"
identifier = "com.example.kit"
build = ["go run ./cmd/kitapp {out} {version} {team}"]

[binary]
kind = "go"
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -o {out} ./cmd/kit"
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"

[output.formula]
`
	// switchboardProject ships an app only inside its binaries.
	switchboardProject = `schema = 2
name = "switchboard"

[[app]]
path = "Switchboard.app"
identifier = "com.example.switchboard.notify"
build = ["scripts/notify-app {dir} {version}"]
embed = "internal/notify/app/Switchboard.app.zip"

[binary]
kind = "go"
identifier = "com.example.switchboard"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -tags notifyapp -o {out} ./cmd/switchboard"
tags = ["notifyapp"]
version = "switchboard version {version}"

[package]
name = "switchboard_{version}_{os}_{arch}.tar.gz"

[output.formula]
`
	// mintProject ships a binary for Macs and for Linux.
	mintProject = `schema = 2
name = "mint"

[binary]
kind = "go"
identifier = "com.example.mint"
targets = ["darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"]
build = "go build -o {out} ./cmd/mint"
version = "{version}"

[package]
name = "mint_{version}_{os}_{arch}.tar.gz"

[output.formula]
`
)

// entitlementsFile is an entitlements file, as a project's repository
// holds one.
const entitlementsFile = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>com.apple.security.cs.allow-jit</key>
    <true/>
</dict>
</plist>
`

// The fixes this Mac's machine.toml says.
const (
	signingFix = "kit status apple-signing says what's wrong"
	ascFix     = "kit secret sync writes it"
)

// signingNow is when each test's run is.
var signingNow = time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)

// newSigningJob is a step's job on the fake Mac m for the project its
// .press.toml, text, says, committed at HEAD: its work folder holding the
// state of version 1.2.3 built from HEAD, and an App Store Connect key to
// notarise with. What the run says goes to the buffer.
func newSigningJob(t *testing.T, m *fakemac.Mac, text string) (*job.Job, *bytes.Buffer) {
	t.Helper()
	m.Repo.Track(".press.toml", text)
	p, err := config.LoadProject(".press.toml", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	machine := config.Machine{
		Keychain:         m.Keychain.Path,
		PasswordVariable: "APPLE_SIGNING_PASSWORD",
		Cache:            filepath.Join(m.Home, "cache"),
		Logs:             filepath.Join(m.Home, "logs"),
		Fixes:            config.Fixes{Signing: signingFix, AppStoreConnect: ascFix},
	}
	key := filepath.Join(m.Home, ".appstoreconnect", "private_keys", "AuthKey_"+fakemac.KeyID+".p8")
	putText(t, key, "a made-up key\n")
	getenv := func(name string) string { return map[string]string{"APPLE_SIGNING_PASSWORD": fakemac.Password}[name] }
	said := &bytes.Buffer{}
	j := &job.Job{
		Project: p,
		Account: config.Account{
			Team: fakemac.Team, DeveloperID: "Developer ID Application", Development: "Apple Development",
			ASC: config.ASCKey{KeyID: fakemac.KeyID, Issuer: fakemac.Issuer, Path: key},
		},
		Machine:  machine,
		Repo:     gitrepo.New(m, m.Repo.Root),
		Work:     work.New(machine.Cache, p.Name),
		Runner:   m,
		Finder:   m,
		Log:      logs.New(said, time.UTC),
		Keychain: keychain.New(m, getenv, machine, ""),
		Getenv:   getenv,
		Args:     []string{"sign"},
		Zone:     time.UTC,
		Now:      func() time.Time { return signingNow },
		Home:     m.Home,
		Temp:     t.TempDir(),
		Dir:      m.Repo.Root,
		PID:      4242,
		Alive:    func(int) bool { return false },
		Holds:    &work.Holds{},
		Version:  "1.2.3",
	}
	t.Cleanup(func() { _ = j.Log.Close() })
	if err := os.MkdirAll(j.Work.Root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := j.Work.Save(work.State{Version: j.Version, Commit: fakemac.Commit, Ref: "HEAD", Head: true}); err != nil {
		t.Fatal(err)
	}
	return j, said
}

// layBuilt lays out, unsigned, what j's build would have built: each
// shipped app, each embedded app, each binary, and the entitlements files
// .press.toml names, in the worktree.
func layBuilt(t *testing.T, j *job.Job) {
	t.Helper()
	if err := os.MkdirAll(j.Work.Tree, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, app := range j.Project.Shipped() {
		layApp(t, filepath.Join(j.Work.Apps, app.Path), app, j.Version)
	}
	for _, app := range j.Project.Embedded() {
		layApp(t, filepath.Join(j.Work.Embedded, app.Path), app, j.Version)
	}
	if j.Project.Binary != nil {
		for _, target := range j.Project.Binary.Targets {
			layBinary(t, j.Work.Binary(target, j.Project.Name), target)
		}
	}
	layEntitlements(t, j, j.Work.Tree)
}

// layEntitlements writes each entitlements file j's project names, in
// base.
func layEntitlements(t *testing.T, j *job.Job, base string) {
	t.Helper()
	for _, app := range j.Project.Apps {
		for _, part := range append([]config.Part{app.Part}, app.Inside...) {
			if part.Entitlements != "" {
				putText(t, filepath.Join(base, part.Entitlements), entitlementsFile)
			}
		}
	}
}

// layApp lays out app at path, unsigned, at the version v: its Info.plist,
// its main executable, and each part .press.toml signs inside it, an app
// laid out as an app and anything else as a binary.
func layApp(t *testing.T, path string, app config.App, v string) {
	t.Helper()
	layBundle(t, path, app.Identifier, version.Plain(v))
	for _, part := range app.Inside {
		at := filepath.Join(path, part.Path)
		if strings.HasSuffix(part.Path, ".app") {
			layBundle(t, at, part.Identifier, version.Plain(v))
			continue
		}
		if err := fakemac.WriteBuilt(at, fakemac.Built{Archs: []string{"arm64", "x86_64"}}); err != nil {
			t.Fatal(err)
		}
	}
}

// layBundle lays out an app at path, unsigned: its Info.plist naming it
// identifier at the version short, and its main executable.
func layBundle(t *testing.T, path, identifier, short string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := map[string]any{"CFBundleIdentifier": identifier, "CFBundleShortVersionString": short}
	if err := fakemac.WritePlist(filepath.Join(path, "Contents", "Info.plist"), plist); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(path, "Contents", "MacOS", strings.TrimSuffix(filepath.Base(path), ".app"))
	if err := fakemac.WriteBuilt(exe, fakemac.Built{Archs: []string{"arm64", "x86_64"}}); err != nil {
		t.Fatal(err)
	}
}

// layBinary writes a binary built for target at path, unsigned.
func layBinary(t *testing.T, path string, target config.Target) {
	t.Helper()
	b := fakemac.Built{Go: map[string]string{"GOOS": target.OS, "GOARCH": target.Arch}, Archs: []string{target.Arch}, Version: "1.2.3"}
	if err := fakemac.WriteBuilt(path, b); err != nil {
		t.Fatal(err)
	}
}

// signArgvs are the argv of each codesign --sign m ran, in order, from the
// nth command on.
func signArgvs(m *fakemac.Mac, from int) [][]string {
	var argvs [][]string
	for _, c := range m.Commands()[from:] {
		if c.Name == "codesign" && slices.Contains(c.Args, "--sign") {
			argvs = append(argvs, append([]string{c.Name}, c.Args...))
		}
	}
	return argvs
}

// argvsOf are the argv of each command m ran whose argv begins with prefix.
func argvsOf(m *fakemac.Mac, prefix ...string) [][]string {
	match := fakemac.Argv(prefix...)
	var argvs [][]string
	for _, c := range m.Commands() {
		if match(c) {
			argvs = append(argvs, append([]string{c.Name}, c.Args...))
		}
	}
	return argvs
}

// saidLines are the lines a run said.
func saidLines(said *bytes.Buffer) []string {
	return strings.Split(strings.TrimRight(said.String(), "\n"), "\n")
}

// binaryChecks is a BinaryCheckFunc's fake, noting each binary it's asked
// of, as its path and target.
type binaryChecks struct {
	asked []string
}

func (c *binaryChecks) check(_ context.Context, _ *job.Job, path string, t config.Target) error {
	c.asked = append(c.asked, path+" "+t.String())
	return nil
}

func putText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func isThere(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func mustState(t *testing.T, j *job.Job) work.State {
	t.Helper()
	state, err := j.Work.Load()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// runCommand is the command argv runs.
func runCommand(argv ...string) runner.Command {
	return runner.Command{Name: argv[0], Args: argv[1:]}
}
