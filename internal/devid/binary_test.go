package devid_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

var (
	darwinARM = config.Target{OS: "darwin", Arch: "arm64"}
	darwinAMD = config.Target{OS: "darwin", Arch: "amd64"}
	linuxAMD  = config.Target{OS: "linux", Arch: "amd64"}
)

// stamping is a Mac whose go builds print what kit prints.
func stamping(t *testing.T) *fakemac.Mac {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Prints = "kit version {stamp}"
	return m
}

func TestBuild_EachTargetInACleanWorktreeWithGosSettings(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	j, said := buildable(t, m, kit)

	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	builds := commands(m, "sh")
	if len(builds) != 3 {
		t.Fatalf("Build ran %d builds, want one for each of 3 targets: %v", len(builds), builds)
	}
	for i, target := range []config.Target{darwinARM, darwinAMD, linuxAMD} {
		c, out := builds[i], j.Work.Binary(target, "kit")
		wantScript := `go build -trimpath -ldflags "-s -w -X main.version=1.2.3" -o ` + shell.Quote(out) + " ./cmd/kit"
		wantEnv := []string{"GOWORK=off", "GOFLAGS=", "GOEXPERIMENT=", "GOAMD64=", "GOARM64=", "GOFIPS140=", "CGO_ENABLED=0", "GOOS=" + target.OS, "GOARCH=" + target.Arch}
		if c.Args[1] != wantScript || c.Dir != j.Work.Tree || !slices.Equal(c.Env, wantEnv) || !c.Stream {
			t.Errorf("the build for %s = %q in %s with %q, streamed %v\nwant %q in the worktree %s with %q, streamed", target, c.Args[1], c.Dir, c.Env, c.Stream, wantScript, j.Work.Tree, wantEnv)
		}
		built, err := fakemac.ReadBuilt(out)
		if err != nil {
			t.Fatal(err)
		}
		if built.Go["GOOS"] != target.OS || built.Go["GOARCH"] != target.Arch || built.Go["vcs.revision"] != fakemac.Commit {
			t.Errorf("%s holds %v, want a build for %s of %s", out, built.Go, target, fakemac.Commit)
		}
	}
	want := "Building kit 1.2.3 from " + fakemac.Commit + "\nBuilt kit for darwin/arm64\nBuilt kit for darwin/amd64\nBuilt kit for linux/amd64\n"
	if said.String() != want {
		t.Errorf("Build said %q, want %q", said.String(), want)
	}
}

func TestBuild_TheStampIsCheckedAgainstTheCommitBuiltNotHead(t *testing.T) {
	t.Parallel()
	const tagged = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	m := stamping(t)
	m.Repo.Child(fakemac.Commit, tagged, map[string]string{".press.toml": kit, "cmd/kit/main.go": "package main\n"})
	m.Repo.Tags["v1.2.3"] = tagged
	j, _ := buildableAt(t, m, kit, tagged)
	j.Ref = "v1.2.3"

	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Fatalf("Build() of v1.2.3 error = %v", err)
	}

	built, err := fakemac.ReadBuilt(j.Work.Binary(darwinARM, "kit"))
	if err != nil {
		t.Fatal(err)
	}
	if built.Go["vcs.revision"] != tagged || built.Go["vcs.modified"] != "false" {
		t.Errorf("v1.2.3's build was stamped %v, want its commit, %s, unmodified, HEAD aside", built.Go, tagged)
	}
}

func TestBuild_ChecksEachBinarysVersionByItsChip(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	j, _ := buildable(t, m, strings.Replace(kit, `version = "kit version {version}"`, "version = \"kit version {version}\"\nversion_flags = \"version --plain\"", 1))

	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	want := [][]string{
		{"arch", "-arm64", j.Work.Binary(darwinARM, "kit"), "version", "--plain"},
		{"arch", "-x86_64", j.Work.Binary(darwinAMD, "kit"), "version", "--plain"},
	}
	if got := m.Argvs("arch"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Build ran %q, want each Mac binary run as its chip with its version flags, the linux one not run: %q", got, want)
	}
}

func TestBuild_TheVersionRunsWithAScratchHomeAndAPlainPath(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	j, _ := buildable(t, m, kit)
	var homes []string
	m.On(fakemac.Argv("arch"), func(c runner.Command) runner.Result {
		home := strings.TrimPrefix(c.Env[0], "HOME=")
		if info, err := os.Stat(home); err != nil || !info.IsDir() {
			t.Errorf("%s ran with HOME %s, which isn't a folder", c, home)
		}
		homes = append(homes, home)
		return m.Simulate(c)
	})

	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	for i, c := range commands(m, "arch") {
		want := []string{"HOME=" + homes[i], "PATH=/usr/bin:/bin"}
		if !c.CleanEnv || !slices.Equal(c.Env, want) {
			t.Errorf("%s ran with %q, clean %v, want %q alone", c, c.Env, c.CleanEnv, want)
		}
		if filepath.Dir(homes[i]) != j.Temp || exists(homes[i]) {
			t.Errorf("%s's HOME was %s, want a scratch folder in %s, gone after", c, homes[i], j.Temp)
		}
	}
}

func TestBuild_AWrongVersionFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Prints = "kit {stamp}"
	j, _ := buildable(t, m, kit)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err,
		j.Work.Binary(darwinARM, "kit")+` reports "kit 1.2.3", not "kit version 1.2.3"`,
		"binary.version says what the binary prints, run with binary.version_flags",
	)
}

func TestBuild_BuildInfoMustHoldExactlyTheTagsAskedFor(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, asked, built, want string
	}{
		{name: "a tag not asked for", asked: "[]", built: "-tags notifyapp ", want: "notifyapp, not none"},
		{name: "a tag asked for left out", asked: `["notifyapp"]`, built: "", want: "none, not notifyapp"},
		{name: "one of two", asked: `["a", "b"]`, built: "-tags a ", want: "a, not a,b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := stamping(t)
			text := strings.Replace(kit, "go build -trimpath", "go build "+tt.built+"-trimpath", 1)
			text = strings.Replace(text, `kind = "go"`, "kind = \"go\"\ntags = "+tt.asked, 1)
			j, _ := buildable(t, m, text)

			err := devid.Build(t.Context(), j, noEmbed(t))

			refused(t, err,
				j.Work.Binary(darwinARM, "kit")+" was built with tags "+tt.want+", as binary.tags says",
				"binary.tags lists exactly the tags the build passes to go build",
			)
		})
	}
}

func TestBuild_TheTagsAskedForInAnyOrderPass(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	text := strings.Replace(kit, "go build -trimpath", "go build -tags b,a -trimpath", 1)
	text = strings.Replace(text, `kind = "go"`, "kind = \"go\"\ntags = [\"a\", \"b\"]", 1)
	j, _ := buildable(t, m, text)

	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Errorf("Build() of tags b,a, asked for as a and b, error = %v", err)
	}
}

func TestBuild_BuildInfoMustHoldNoSettingAReleaseBuildsWithout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, setting, value string
		target               config.Target
		fix                  string
	}{
		{
			name: "an amd64 level go env -w set", setting: "GOAMD64", value: "v3", target: darwinAMD,
			fix: "go env -u GOAMD64 clears what go env -w set, and the build command sets none of its own",
		},
		{
			name: "an arm64 level go env -w set", setting: "GOARM64", value: "v9.0", target: darwinARM,
			fix: "go env -u GOARM64 clears what go env -w set, and the build command sets none of its own",
		},
		{
			name: "an experiment go env -w set", setting: "GOEXPERIMENT", value: "jsonv2", target: darwinARM,
			fix: "go env -u GOEXPERIMENT clears what go env -w set, unless the Go toolchain sets GOEXPERIMENT itself, and the build command sets none of its own",
		},
		{
			name: "a FIPS 140 mode go env -w set", setting: "GOFIPS140", value: "latest", target: darwinARM,
			fix: "go env -u GOFIPS140 clears what go env -w set, and the build command sets none of its own",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := stamping(t)
			m.Builds.GoEnv[tt.setting] = tt.value
			j, _ := buildable(t, m, kit)

			err := devid.Build(t.Context(), j, noEmbed(t))

			refused(t, err,
				j.Work.Binary(tt.target, "kit")+" was built with "+tt.setting+"="+tt.value+", which a release builds without",
				tt.fix,
			)
		})
	}
}

func TestBuild_BuildInfoMustHoldTheCgoAskedFor(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	j, _ := buildable(t, m, strings.Replace(kit, "go build", "CGO_ENABLED=1 go build", 1))

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, j.Work.Binary(darwinARM, "kit")+" was built with CGO_ENABLED=1, not 0, as binary.cgo says", "build it with the CGO_ENABLED press sets")
}

func TestBuild_BuildInfoMustBeTheTargets(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	j, _ := buildable(t, m, strings.Replace(kit, "go build", "GOARCH=amd64 go build", 1))

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err,
		j.Work.Binary(darwinARM, "kit")+" was built for darwin/amd64, not darwin/arm64",
		"build it with the GOOS and GOARCH press sets for each target",
	)
}

func TestBuild_BuildInfoMustNameTheCommitUnmodified(t *testing.T) {
	t.Parallel()
	const other = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	tests := []struct {
		name  string
		set   func(t *testing.T, m *fakemac.Mac, tree string)
		build string
		want  func(path string) (what, fix string)
	}{
		{
			name: "an untracked file git doesn't ignore",
			set: func(t *testing.T, _ *fakemac.Mac, tree string) {
				if err := os.WriteFile(filepath.Join(tree, "generated.go"), []byte("package main\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			build: "go build",
			want: func(path string) (string, string) {
				return path + " was built with changes beside " + fakemac.Commit + ": go stamped it vcs.modified=true",
					"the build writes nothing into the worktree that git doesn't ignore: write it to {temp} or {out}, or have git ignore it"
			},
		},
		{
			name: "another commit",
			set: func(_ *testing.T, m *fakemac.Mac, _ string) {
				m.On(fakemac.Argv("go", "version", "-m"), func(c runner.Command) runner.Result {
					res := m.Simulate(c)
					res.Stdout = strings.ReplaceAll(res.Stdout, fakemac.Commit, other)
					return res
				})
			},
			build: "go build",
			want: func(path string) (string, string) {
				return path + " was built from " + other + ", not " + fakemac.Commit + ", the commit this release builds",
					"build it in the worktree press made, not another checkout"
			},
		},
		{
			name:  "no commit stamped",
			set:   func(*testing.T, *fakemac.Mac, string) {},
			build: "go build -buildvcs=false",
			want: func(path string) (string, string) {
				return path + " names no commit go stamped, so it can't be told built from " + fakemac.Commit,
					"build it in the worktree press made, without -buildvcs=false"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := stamping(t)
			j, _ := buildable(t, m, strings.Replace(kit, "go build", tt.build, 1))
			tt.set(t, m, j.Work.Tree)

			err := devid.Build(t.Context(), j, noEmbed(t))

			what, fix := tt.want(j.Work.Binary(darwinARM, "kit"))
			refused(t, err, what, fix)
		})
	}
}

func TestBuild_ABinaryFromAnotherCommitIsRefusedBeforeItRuns(t *testing.T) {
	t.Parallel()
	const other = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	m := stamping(t)
	m.On(fakemac.Argv("go", "version", "-m"), func(c runner.Command) runner.Result {
		res := m.Simulate(c)
		res.Stdout = strings.ReplaceAll(res.Stdout, fakemac.Commit, other)
		return res
	})
	j, _ := buildable(t, m, kit)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err,
		j.Work.Binary(darwinARM, "kit")+" was built from "+other+", not "+fakemac.Commit+", the commit this release builds",
		"build it in the worktree press made, not another checkout",
	)
	if ran := m.Argvs("arch"); len(ran) != 0 {
		t.Errorf("Build ran %q, want a binary of another commit never run", ran)
	}
}

func TestBuild_AnIgnoredFileInTheWorktreeLeavesItUnmodified(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	m.Repo.Ignore("Config/Local.xcconfig")
	j, _ := buildable(t, m, kit)
	if err := os.MkdirAll(filepath.Join(j.Work.Tree, "Config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(j.Work.Tree, "Config", "Local.xcconfig"), []byte("TEAM = ABCDE12345\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Errorf("Build() beside an included file git ignores error = %v", err)
	}
}

func TestBuild_AnOtherBinaryIsCheckedByItsArchitectures(t *testing.T) {
	t.Parallel()
	const tool = `schema = 2
name = "tool"

[binary]
kind = "other"
identifier = "com.example.tool"
targets = ["darwin/arm64", "darwin/amd64"]
build = "scripts/build {arch} {out}"
version = "{version}"

[package]
name = "tool_{version}_{os}_{arch}.tar.gz"
`
	m := fakemac.New(t, t.TempDir())
	m.Builds.Register("scripts/build", func(_ runner.Command, words []string) error {
		return fakemac.WriteBuilt(words[2], fakemac.Built{Archs: []string{"arm64"}, Version: "1.2.3"})
	})
	j, _ := buildable(t, m, tool)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, j.Work.Binary(darwinAMD, "tool")+" is built for arm64, not x86_64", "build it for darwin/amd64, as {os} and {arch} name it")
	want := [][]string{{"lipo", "-archs", j.Work.Binary(darwinARM, "tool")}, {"lipo", "-archs", j.Work.Binary(darwinAMD, "tool")}}
	if got := m.Argvs("lipo"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Build ran %q, want lipo on each binary: %q", got, want)
	}
	if env := commands(m, "sh")[0].Env; !slices.Equal(env, []string{"GOFLAGS=", "GOWORK=off"}) {
		t.Errorf("the build ran with %q, want Go's settings cleared and no target's", env)
	}
}

func TestBuild_ABuildThatLeavesNoBinaryFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Register("go", func(runner.Command, []string) error { return nil })
	j, _ := buildable(t, m, kit)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, "the build for darwin/arm64 left no binary at "+j.Work.Binary(darwinARM, "kit"), "the build writes the binary at {out}")
}

func TestBuild_AFailedBuildSaysWhatItSaid(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.On(fakemac.Argv("sh"), fakemac.Gives(runner.Result{Code: 1, Stderr: "cmd/kit/main.go:3:1: syntax error"}))
	j, _ := buildable(t, m, kit)

	err := devid.Build(t.Context(), j, noEmbed(t))

	refused(t, err, "kit's build for darwin/arm64 failed: cmd/kit/main.go:3:1: syntax error", "")
}

func TestCheckBinary_ChecksAMacBinaryByItsBuildAndVersionWhateverItsCommit(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	j, _ := buildable(t, m, kit)
	if err := devid.Build(t.Context(), j, noEmbed(t)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "kit")
	built, err := fakemac.ReadBuilt(j.Work.Binary(darwinAMD, "kit"))
	if err != nil {
		t.Fatal(err)
	}
	built.Go["vcs.revision"] = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := fakemac.WriteBuilt(path, built); err != nil {
		t.Fatal(err)
	}
	ran := len(m.Argvs("arch"))

	if err := devid.CheckBinary(t.Context(), j, path, darwinAMD); err != nil {
		t.Errorf("CheckBinary() of kit for darwin/amd64 error = %v", err)
	}
	if len(m.Argvs("arch")) != ran+1 {
		t.Errorf("CheckBinary ran %q, want the binary run for its version", m.Argvs("arch")[ran:])
	}
}

func TestCheckBinary_ALinuxBinaryByItsBuildAlone(t *testing.T) {
	t.Parallel()
	m := stamping(t)
	j, _ := buildable(t, m, kit)
	path := filepath.Join(t.TempDir(), "kit")
	if err := fakemac.WriteBuilt(path, fakemac.Built{Go: map[string]string{"GOOS": "linux", "GOARCH": "arm64"}}); err != nil {
		t.Fatal(err)
	}

	err := devid.CheckBinary(t.Context(), j, path, linuxAMD)

	refused(t, err, path+" was built for linux/arm64, not linux/amd64", "build it with the GOOS and GOARCH press sets for each target")
	if got := m.Argvs("arch"); len(got) != 0 {
		t.Errorf("CheckBinary ran %q, want a linux binary never run", got)
	}
}

func TestCheckGoflags_RefusesGoEnvW(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Builds.GoEnv["GOFLAGS"] = "-mod=mod"
	j, _ := buildable(t, m, kit)

	found, err := devid.CheckGoflags(t.Context(), j)

	refused(t, err, "go env -w has set GOFLAGS to -mod=mod, which would reach a release's build", "go env -u GOFLAGS clears it")
	if found != nil {
		t.Errorf("CheckGoflags() found %v, want nothing said", found)
	}
	if c := commands(m, "go")[0]; !slices.Equal(c.Env, []string{"GOWORK=off", "GOFLAGS=", "GOEXPERIMENT=", "GOAMD64=", "GOARM64=", "GOFIPS140="}) {
		t.Errorf("%s ran with %q, want each setting emptied, as a build has them", c, c.Env)
	}
}

func TestCheckGoflags_SaysNothingWhereNoneIsSet(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := buildable(t, m, kit)

	found, err := devid.CheckGoflags(t.Context(), j)

	if err != nil || found != nil {
		t.Errorf("CheckGoflags() = %v, %v, want nothing said and no error", found, err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
