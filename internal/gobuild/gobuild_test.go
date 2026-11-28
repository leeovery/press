package gobuild_test

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gobuild"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
)

// versionM is what go version -m printed of a release binary, its
// dependencies left out.
const versionM = `/opt/homebrew/bin/kit: go1.27.2
	path	example.com/kit/cmd/kit
	mod	example.com/kit	v1.2.3
	build	-buildmode=exe
	build	-compiler=gc
	build	-ldflags="-s -w -X main.version=1.2.3"
	build	-tags=notifyapp,demo
	build	-trimpath=true
	build	DefaultGODEBUG=tracebacklabels=0
	build	CGO_ENABLED=0
	build	GOARCH=amd64
	build	GOOS=darwin
	build	GOAMD64=v1
	build	vcs=git
	build	vcs.revision=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
	build	vcs.time=2026-11-20T10:00:00Z
	build	vcs.modified=false
`

func TestEnv_ClearsGosSettingsAndSetsTheTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		cgo    bool
		target config.Target
		want   []string
	}{
		{
			name: "without cgo", target: config.Target{OS: "darwin", Arch: "amd64"},
			want: []string{"GOWORK=off", "GOFLAGS=", "GOEXPERIMENT=", "GOAMD64=", "GOARM64=", "GOFIPS140=", "CGO_ENABLED=0", "GOOS=darwin", "GOARCH=amd64"},
		},
		{
			name: "with cgo", cgo: true, target: config.Target{OS: "linux", Arch: "arm64"},
			want: []string{"GOWORK=off", "GOFLAGS=", "GOEXPERIMENT=", "GOAMD64=", "GOARM64=", "GOFIPS140=", "CGO_ENABLED=1", "GOOS=linux", "GOARCH=arm64"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := gobuild.Env(config.Binary{CGO: tt.cgo}, tt.target); !slices.Equal(got, tt.want) {
				t.Errorf("Env(cgo %v, %s) = %q, want %q", tt.cgo, tt.target, got, tt.want)
			}
		})
	}
}

func TestReadInfo_ReadsGoVersionM(t *testing.T) {
	t.Parallel()
	r := runnertest.New(t, runnertest.Answer{Argv: []string{"go", "version", "-m", "/opt/homebrew/bin/kit"}, Result: runner.Result{Stdout: versionM}})

	got, err := gobuild.ReadInfo(t.Context(), r, "/opt/homebrew/bin/kit")

	want := gobuild.Info{
		Package:   "example.com/kit/cmd/kit",
		Toolchain: "go1.27.2",
		Target:    config.Target{OS: "darwin", Arch: "amd64"},
		Tags:      []string{"demo", "notifyapp"},
		CGO:       "0",
		Alike: map[string]string{
			"-buildmode": "exe", "-compiler": "gc", "-tags": "notifyapp,demo", "-trimpath": "true", "DefaultGODEBUG": "tracebacklabels=0",
		},
		Stamped:  map[string]string{"GOAMD64": "v1"},
		Revision: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ReadInfo() = %+v, %v, want %+v", got, err, want)
	}
	if env := r.Ran()[0].Env; !slices.Equal(env, []string{"GOFLAGS=", "GOWORK=off"}) {
		t.Errorf("go version -m ran with %q, want Go's settings cleared", env)
	}
}

func TestReadInfo_ABinaryGoDidntBuildSaysSo(t *testing.T) {
	t.Parallel()
	r := runnertest.New(t, runnertest.Answer{
		Argv:   []string{"go", "version", "-m", "/usr/bin/true"},
		Result: runner.Result{Code: 1, Stderr: "/usr/bin/true: not executable file"},
	})

	_, err := gobuild.ReadInfo(t.Context(), r, "/usr/bin/true")

	if err == nil || err.Error() != "go version -m can't read /usr/bin/true's build settings: /usr/bin/true: not executable file" {
		t.Errorf("ReadInfo() error = %v, want go version -m's failure in press's words", err)
	}
}

func TestInfo_UnlikeComparesWhatEveryTargetBuildsWithAlike(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, old, new string
		want           gobuild.Unlike
	}{
		{name: "another package", old: "\tpath\texample.com/kit/cmd/kit", new: "\tpath\texample.com/kit/cmd/other", want: gobuild.Unlike{Got: "package example.com/kit/cmd/other", Want: "package example.com/kit/cmd/kit"}},
		{name: "another toolchain", old: ": go1.27.2", new: ": go1.26.4", want: gobuild.Unlike{Got: "go1.26.4", Want: "go1.27.2"}},
		{name: "other gcflags", old: "\tbuild\t-tags", new: "\tbuild\t-gcflags=\"all=-N -l\"\n\tbuild\t-tags", want: gobuild.Unlike{Got: `-gcflags="all=-N -l"`, Want: "no -gcflags"}},
		{name: "the race detector", old: "\tbuild\t-tags", new: "\tbuild\t-race=true\n\tbuild\t-tags", want: gobuild.Unlike{Got: "-race=true", Want: "no -race"}},
		{name: "another build mode", old: "-buildmode=exe", new: "-buildmode=pie", want: gobuild.Unlike{Got: "-buildmode=pie", Want: "-buildmode=exe"}},
		{name: "other tags", old: "-tags=notifyapp,demo", new: "-tags=demo", want: gobuild.Unlike{Got: "-tags=demo", Want: "-tags=notifyapp,demo"}},
		{name: "without -trimpath", old: "\tbuild\t-trimpath=true\n", new: "", want: gobuild.Unlike{Got: "no -trimpath", Want: "-trimpath=true"}},
		{name: "another GODEBUG", old: "tracebacklabels=0", new: "tracebacklabels=1", want: gobuild.Unlike{Got: "DefaultGODEBUG=tracebacklabels=1", Want: "DefaultGODEBUG=tracebacklabels=0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !strings.Contains(versionM, tt.old) {
				t.Fatalf("versionM holds no %q", tt.old)
			}
			got, differs := gobuild.ParseInfo(strings.Replace(versionM, tt.old, tt.new, 1)).Unlike(gobuild.ParseInfo(versionM))
			if !differs || got != tt.want {
				t.Errorf("Unlike() = %+v, %v, want %+v", got, differs, tt.want)
			}
		})
	}
}

func TestInfo_UnlikePassesWhatATargetMaySetItsOwn(t *testing.T) {
	t.Parallel()
	other := strings.NewReplacer(
		"GOARCH=amd64", "GOARCH=arm64", "GOAMD64=v1", "GOARM64=v8.0", "GOOS=darwin", "GOOS=linux",
		"-ldflags=\"-s -w -X main.version=1.2.3\"", "-ldflags=\"-s -w -extldflags -static\"",
		"CGO_ENABLED=0", "CGO_ENABLED=1\n\tbuild\tCC=clang\n\tbuild\tCXX=clang++\n\tbuild\tCGO_CFLAGS=-O2\n\tbuild\tCGO_LDFLAGS=-static",
		"vcs.time=2026-11-20T10:00:00Z", "vcs.time=2026-11-21T10:00:00Z",
	).Replace(versionM)

	if got, differs := gobuild.ParseInfo(other).Unlike(gobuild.ParseInfo(versionM)); differs {
		t.Errorf("Unlike() of another target's build = %+v, want none: its target, level, -ldflags, CC, CXX and CGO_ flags are its own", got)
	}
}

func FuzzParseInfo(f *testing.F) {
	f.Add(versionM)
	f.Add("\tbuild\t-tags=,a,,b\n\tbuild\tGOOS\n\tbuild\t=x\n")
	f.Fuzz(func(t *testing.T, text string) {
		info := gobuild.ParseInfo(text)
		if !slices.IsSorted(info.Tags) || slices.Contains(info.Tags, "") {
			t.Errorf("ParseInfo(%q) tags = %q, want them sorted, none empty", text, info.Tags)
		}
	})
}

func TestRunVersion_RunsTheBinaryAsItsChip(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	path := filepath.Join(t.TempDir(), "kit")
	if err := fakemac.WriteBuilt(path, fakemac.Built{Archs: []string{"arm64", "x86_64"}, Version: "kit version 1.2.3"}); err != nil {
		t.Fatal(err)
	}

	got, err := gobuild.RunVersion(t.Context(), m, gobuild.VersionRun{Path: path, Target: config.Target{OS: "darwin", Arch: "arm64"}, Flags: []string{"--version"}, Home: "/tmp/scratch"})

	if err != nil || got != "kit version 1.2.3" {
		t.Errorf("RunVersion() = %q, %v, want %q", got, err, "kit version 1.2.3")
	}
	c := m.Commands()[0]
	if want := []string{"arch", "-arm64", path, "--version"}; !slices.Equal(m.Argvs("arch")[0], want) || !c.CleanEnv || !slices.Equal(c.Env, []string{"HOME=/tmp/scratch", "PATH=/usr/bin:/bin"}) {
		t.Errorf("RunVersion ran %s with %q, clean %v, want %q with HOME and a plain PATH alone", c, c.Env, c.CleanEnv, want)
	}
}

func TestInfo_UnaskedAreTheSettingsAReleaseBuildsWithout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, lines string
		want        []string
	}{
		{name: "each chip's baseline", lines: "\tbuild\tGOAMD64=v1\n\tbuild\tGOARM64=v8.0\n"},
		{name: "an amd64 level above v1", lines: "\tbuild\tGOAMD64=v3\n", want: []string{"GOAMD64=v3"}},
		{name: "an arm64 level above v8.0", lines: "\tbuild\tGOARM64=v9.0\n", want: []string{"GOARM64=v9.0"}},
		{name: "an experiment", lines: "\tbuild\tGOEXPERIMENT=jsonv2\n", want: []string{"GOEXPERIMENT=jsonv2"}},
		{name: "an experiment's line, empty", lines: "\tbuild\tGOEXPERIMENT=\n", want: []string{"GOEXPERIMENT="}},
		{name: "a FIPS 140 mode", lines: "\tbuild\tGOFIPS140=latest\n", want: []string{"GOFIPS140=latest"}},
		{
			name:  "several, in go env's order",
			lines: "\tbuild\tGOFIPS140=latest\n\tbuild\tGOEXPERIMENT=jsonv2\n\tbuild\tGOAMD64=v2\n",
			want:  []string{"GOEXPERIMENT=jsonv2", "GOAMD64=v2", "GOFIPS140=latest"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := gobuild.ParseInfo(tt.lines).Unasked(); !slices.Equal(got, tt.want) {
				t.Errorf("Unasked() of %q = %q, want %q", tt.lines, got, tt.want)
			}
		})
	}
}

// versionRun runs a binary for darwin/arch, built for chip, on m for its
// version, giving the binary's path and RunVersion's error.
func versionRun(t *testing.T, m *fakemac.Mac, arch, chip string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kit")
	if err := fakemac.WriteBuilt(path, fakemac.Built{Archs: []string{chip}, Version: "1.2.3"}); err != nil {
		t.Fatal(err)
	}
	_, err := gobuild.RunVersion(t.Context(), m, gobuild.VersionRun{Path: path, Target: config.Target{OS: "darwin", Arch: arch}, Flags: []string{"--version"}, Home: t.TempDir()})
	return path, err
}

func TestRunVersion_ABinaryTheMacCantRunSaysArchsReasonAlone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		intel       bool
		arch, chip  string
		ranAs, said string
	}{
		{name: "an arm64 target's binary built for Intel, on Apple silicon without Rosetta", arch: "arm64", chip: "x86_64", ranAs: "-arm64"},
		{name: "an amd64 target's binary built for arm64, on an Intel Mac", intel: true, arch: "amd64", chip: "arm64", ranAs: "-x86_64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Builds.Intel = tt.intel

			path, err := versionRun(t, m, tt.arch, tt.chip)

			e, isFailure := errors.AsType[*failure.Error](err)
			want := fmt.Sprintf("%s didn't print its version, run as arch %s %[1]s --version: arch: posix_spawnp: %[1]s: Bad CPU type in executable", path, tt.ranAs)
			if !isFailure || e.What != want || e.Fix != "binary.version_flags are the flags that make it print its version" {
				t.Errorf("RunVersion() error = %v, want %q", err, want)
			}
			if ran := m.Commands(); len(ran) != 1 {
				t.Errorf("RunVersion ran %v, want the binary alone, no probe of the Mac after", ran)
			}
		})
	}
}

func TestAppleSilicon_ReadsSysctl(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		answer  runner.Result
		silicon bool
		err     string
	}{
		{name: "Apple silicon", answer: runner.Result{Stdout: "1\n"}, silicon: true},
		{name: "an Intel Mac, which has no such key", answer: runner.Result{}},
		{name: "a sysctl that fails", answer: runner.Result{Code: 1, Stderr: "sysctl: unknown option"}, err: "sysctl can't say whether this Mac is Apple silicon: sysctl: unknown option"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := runnertest.New(t, runnertest.Answer{Argv: []string{"sysctl", "-in", "hw.optional.arm64"}, Result: tt.answer})

			silicon, err := gobuild.AppleSilicon(t.Context(), r)

			if gotErr := fmt.Sprint(err); silicon != tt.silicon || (tt.err == "" && err != nil) || (tt.err != "" && gotErr != tt.err) {
				t.Errorf("AppleSilicon() = %v, %v, want %v, %q", silicon, err, tt.silicon, tt.err)
			}
		})
	}
}

func TestRunVersion_ABinaryThatRanWithoutItsVersionSaysItsReason(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		answer runner.Result
		reason string
	}{
		{name: "its flags unknown", answer: runner.Result{Code: 2, Stderr: "kit: unknown flag --version\nusage: kit <verb>\n"}, reason: ": kit: unknown flag --version"},
		{
			name:   "a panic",
			answer: runner.Result{Code: 2, Stderr: "\npanic: no config\n\ngoroutine 1 [running]:\nmain.main()\n\t/src/kit/main.go:12 +0x1c\n"},
			reason: ": panic: no config",
		},
		{name: "on its stdout alone", answer: runner.Result{Code: 1, Stdout: "\nunknown verb --version\nverbs: run\n"}, reason: ": unknown verb --version"},
		{name: "past the wait", answer: runner.Result{Code: runner.CodeTimedOut, Stderr: "arch didn't finish within 60 seconds"}, reason: ": arch didn't finish within 60 seconds"},
		{name: "saying nothing", answer: runner.Result{Code: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.On(fakemac.Argv("arch", "-arm64"), fakemac.Gives(tt.answer))

			path, err := versionRun(t, m, "arm64", "arm64")

			e, isFailure := errors.AsType[*failure.Error](err)
			want := path + " didn't print its version, run as arch -arm64 " + path + " --version" + tt.reason
			if !isFailure || e.What != want || e.Fix != "binary.version_flags are the flags that make it print its version" {
				t.Errorf("RunVersion() error = %v, want %q", err, want)
			}
		})
	}
}

func TestCheckGoEnv_RefusesEachSettingGoEnvWSet(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		set       map[string]string
		what, fix string
	}{
		{
			name: "GOFLAGS", set: map[string]string{"GOFLAGS": "-mod=mod"},
			what: "go env -w has set GOFLAGS to -mod=mod, which would reach a release's build", fix: "go env -u GOFLAGS clears it",
		},
		{
			name: "a chip's level", set: map[string]string{"GOAMD64": "v3"},
			what: "go env -w has set GOAMD64 to v3, which would reach a release's build", fix: "go env -u GOAMD64 clears it",
		},
		{
			name: "several", set: map[string]string{"GOEXPERIMENT": "jsonv2", "GOARM64": "v9.0", "GOFIPS140": "latest"},
			what: "go env -w has set GOEXPERIMENT to jsonv2, GOARM64 to v9.0 and GOFIPS140 to latest, which would reach a release's build",
			fix:  "go env -u GOEXPERIMENT GOARM64 GOFIPS140 clears them, unless the Go toolchain sets GOEXPERIMENT itself",
		},
		{
			name: "an experiment", set: map[string]string{"GOEXPERIMENT": "jsonv2"},
			what: "go env -w has set GOEXPERIMENT to jsonv2, which would reach a release's build",
			fix:  "go env -u GOEXPERIMENT clears it, unless the Go toolchain sets it itself",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			maps.Copy(m.Builds.GoEnv, tt.set)

			err := gobuild.CheckGoEnv(t.Context(), m)

			e, isFailure := errors.AsType[*failure.Error](err)
			if !isFailure || e.What != tt.what || e.Fix != tt.fix {
				t.Errorf("CheckGoEnv() error = %v, want %q, fix %q", err, tt.what, tt.fix)
			}
		})
	}
}

func TestCheckGoEnv_TakesGosDefaultsAsUnset(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, said string
	}{
		{name: "on Apple silicon", said: "\n\n\nv8.0\noff\n"},
		{name: "on an Intel Mac", said: "\n\nv1\n\noff\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := runnertest.New(t, runnertest.Answer{
				Argv:   []string{"go", "env", "GOFLAGS", "GOEXPERIMENT", "GOAMD64", "GOARM64", "GOFIPS140"},
				Result: runner.Result{Stdout: tt.said},
			})

			if err := gobuild.CheckGoEnv(t.Context(), r); err != nil {
				t.Errorf("CheckGoEnv() of go's defaults %q error = %v, want none", tt.said, err)
			}
			want := []string{"GOWORK=off", "GOFLAGS=", "GOEXPERIMENT=", "GOAMD64=", "GOARM64=", "GOFIPS140="}
			if env := r.Ran()[0].Env; !slices.Equal(env, want) {
				t.Errorf("go env ran with %q, want each setting emptied, %q", env, want)
			}
		})
	}
}

func TestCheckGoEnv_PassesAnIntelMacWithNothingSet(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Intel = true

	if err := gobuild.CheckGoEnv(t.Context(), m); err != nil {
		t.Errorf("CheckGoEnv() on an Intel Mac with nothing set error = %v, want none", err)
	}
}
