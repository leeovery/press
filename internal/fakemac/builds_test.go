package fakemac_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

// worktree is a worktree of m's HEAD, holding main.go, as press builds in.
func worktree(t *testing.T, m *fakemac.Mac) string {
	t.Helper()
	m.Repo.Track("main.go", "package main\n")
	tree := filepath.Join(t.TempDir(), "tree")
	if res := run(t, m, "git", "worktree", "add", "--quiet", "--detach", tree, fakemac.Commit); !res.OK() {
		t.Fatalf("git worktree add = %+v", res)
	}
	return tree
}

// goBuild runs the build c on m, and reads what it built at out.
func goBuild(t *testing.T, m *fakemac.Mac, c runner.Command, out string) fakemac.Built {
	t.Helper()
	if res := m.Run(t.Context(), c); !res.OK() {
		t.Fatalf("%s = %+v", c, res)
	}
	built, err := fakemac.ReadBuilt(out)
	if err != nil {
		t.Fatal(err)
	}
	return built
}

func TestShell_GoBuildStampsWhatGoWould(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Prints = "kit version {stamp}"
	tree := worktree(t, m)
	out := filepath.Join(t.TempDir(), "kit")
	c := runner.Command{
		Name: "sh", Dir: tree,
		Args: []string{"-c", `CGO_ENABLED=0 go build -trimpath -tags "a b" -ldflags "-s -w -X main.version=1.2.3" -o ` + out + " ."},
		Env:  []string{"GOOS=darwin", "GOARCH=amd64"},
	}

	built := goBuild(t, m, c, out)

	want := fakemac.Built{
		Go: map[string]string{
			"GOOS": "darwin", "GOARCH": "amd64", "CGO_ENABLED": "0", "-tags": "a,b", "-trimpath": "true",
			"GOAMD64": "v1", "vcs": "git", "vcs.revision": fakemac.Commit, "vcs.modified": "false",
		},
		Package: "example.com",
		Archs:   []string{"x86_64"},
		Version: "kit version 1.2.3",
	}
	if !maps.Equal(built.Go, want.Go) || built.Package != want.Package || !slices.Equal(built.Archs, want.Archs) || built.Version != want.Version {
		t.Errorf("go build wrote %+v, want %+v", built, want)
	}
}

func TestShell_GoBuildStampsLdflagsOnlyWithoutTrimpathAndNamesItsPackage(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	tree := worktree(t, m)
	out := filepath.Join(t.TempDir(), "kit")
	c := runner.Command{Name: "sh", Dir: tree, Args: []string{"-c", `go build -ldflags "-X main.version=1.2.3" -o ` + out + " ./cmd/kit"}}

	built := goBuild(t, m, c, out)

	if built.Go["-ldflags"] != "-X main.version=1.2.3" || built.Package != "example.com/cmd/kit" {
		t.Errorf("go build without -trimpath of ./cmd/kit wrote %+v, want -ldflags stamped, built from example.com/cmd/kit", built)
	}
}

func TestShell_GoBuildReadsWhatGoEnvWSetWhereTheVariableIsEmpty(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	maps.Copy(m.Builds.GoEnv, map[string]string{"GOFLAGS": "-tags=demo", "GOEXPERIMENT": "jsonv2", "GOAMD64": "v3", "GOFIPS140": "latest"})
	out := filepath.Join(t.TempDir(), "kit")
	emptied := []string{"GOFLAGS=", "GOEXPERIMENT=", "GOAMD64=", "GOARM64=", "GOFIPS140=", "GOARCH=amd64"}

	built := goBuild(t, m, runner.Command{Name: "sh", Args: []string{"-c", "go build -o " + out + " ."}, Env: emptied}, out)

	for name, want := range map[string]string{"-tags": "demo", "GOEXPERIMENT": "jsonv2", "GOAMD64": "v3", "GOFIPS140": "latest"} {
		if built.Go[name] != want {
			t.Errorf("go build with %s emptied stamped %s=%q, want go env -w's, %q", name, name, built.Go[name], want)
		}
	}
	res := m.Run(t.Context(), runner.Command{Name: "go", Args: []string{"env", "GOFLAGS", "GOEXPERIMENT", "GOAMD64", "GOARM64", "GOFIPS140"}, Env: emptied})
	if want := "-tags=demo\njsonv2\nv3\nv8.0\nlatest\n"; res.Stdout != want {
		t.Errorf("go env = %q, want go env -w's, else go's defaults: %q", res.Stdout, want)
	}
}

func TestShell_GoBuildStampsEachChipsBaselineByDefault(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	out := filepath.Join(t.TempDir(), "kit")

	built := goBuild(t, m, runner.Command{Name: "sh", Args: []string{"-c", "go build -o " + out + " ."}}, out)

	if built.Go["GOARM64"] != "v8.0" || built.Go["GOEXPERIMENT"] != "" || built.Go["GOFIPS140"] != "" {
		t.Errorf("go build for darwin/arm64 stamped %v, want GOARM64=v8.0, no experiment and no FIPS 140 mode", built.Go)
	}
}

func TestShell_GoBuildIsModifiedAsGitStatusWouldSay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		set  func(t *testing.T, tree string)
		want string
	}{
		{name: "as committed", set: func(*testing.T, string) {}, want: "false"},
		{name: "a file git ignores", set: func(t *testing.T, tree string) { write(t, filepath.Join(tree, "local", "settings"), "x") }, want: "false"},
		{name: "an untracked file", set: func(t *testing.T, tree string) { write(t, filepath.Join(tree, "gen.go"), "x") }, want: "true"},
		{name: "a tracked file changed", set: func(t *testing.T, tree string) { write(t, filepath.Join(tree, "main.go"), "x") }, want: "true"},
		{
			name: "a tracked file gone",
			set: func(t *testing.T, tree string) {
				if err := os.Remove(filepath.Join(tree, "main.go")); err != nil {
					t.Fatal(err)
				}
			},
			want: "true",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Repo.Ignore("local")
			tree := worktree(t, m)
			tt.set(t, tree)
			out := filepath.Join(t.TempDir(), "kit")

			built := goBuild(t, m, runner.Command{Name: "sh", Dir: tree, Args: []string{"-c", "go build -o " + out + " ."}}, out)

			if got := built.Go["vcs.modified"]; got != tt.want {
				t.Errorf("go build stamped vcs.modified=%s, want %s", got, tt.want)
			}
		})
	}
}

func TestShell_GoBuildOutsideTheRepositoryStampsNoCommit(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	out := filepath.Join(t.TempDir(), "kit")

	built := goBuild(t, m, runner.Command{Name: "sh", Dir: t.TempDir(), Args: []string{"-c", "go build -o " + out + " ."}}, out)

	if _, stamped := built.Go["vcs.revision"]; stamped {
		t.Errorf("go build outside the repository stamped %v, want no commit", built.Go)
	}
}

func TestShell_RunsTheBuilderRegisteredForTheProgram(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	var got runner.Command
	var words []string
	m.Builds.Register("app/bundle", func(c runner.Command, w []string) error {
		got, words = c, w
		return errors.New("no Xcode")
	})

	res := m.Run(t.Context(), runner.Command{Name: "sh", Args: []string{"-c", "VERSION=1.2.3 app/bundle '/a dir' 1.2.3"}, Dir: "/tree"})

	if res.Code != 1 || res.Stderr != "no Xcode" {
		t.Errorf("sh -c app/bundle = %+v, want the builder's failure", res)
	}
	if !slices.Equal(words, []string{"app/bundle", "/a dir", "1.2.3"}) || got.Dir != "/tree" || !slices.Equal(got.Env, []string{"VERSION=1.2.3"}) {
		t.Errorf("the builder was given %q, run in %s with %q, want the command's words, its folder and the variables it set", words, got.Dir, got.Env)
	}
}

func TestShell_ABuilderOfTwoWordsTakesOnlyTheCommandsBeginningWithBoth(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	var ran [][]string
	m.Builds.Register("go run", func(_ runner.Command, w []string) error {
		ran = append(ran, w)
		return nil
	})
	out := filepath.Join(t.TempDir(), "kit")

	laid := m.Run(t.Context(), runner.Command{Name: "sh", Args: []string{"-c", "go run ./cmd/kitapp /out/kit.app 1.2.3"}, Dir: t.TempDir()})
	built := goBuild(t, m, runner.Command{Name: "sh", Dir: t.TempDir(), Args: []string{"-c", "go build -o " + out + " ."}}, out)

	if !laid.OK() || len(ran) != 1 || !slices.Equal(ran[0], []string{"go", "run", "./cmd/kitapp", "/out/kit.app", "1.2.3"}) {
		t.Errorf("sh -c go run = %+v, the builder given %q, want it given go run's words alone", laid, ran)
	}
	if built.Go["GOOS"] != "darwin" {
		t.Errorf("go build beside a go run builder built %v, want the Mac's own go build", built.Go)
	}
}

func TestGo_VersionMListsTheBuildAsGoDoes(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	path := filepath.Join(t.TempDir(), "kit")
	built := fakemac.Built{Go: map[string]string{"GOOS": "darwin", "GOARCH": "arm64", "-ldflags": "-X main.version=1.2.3", "vcs.modified": "false"}}
	if err := fakemac.WriteBuilt(path, built); err != nil {
		t.Fatal(err)
	}

	res := run(t, m, "go", "version", "-m", path)

	want := path + ": go1.27\n\tpath\texample.com\n\tbuild\t-buildmode=exe\n\tbuild\t-compiler=gc\n" +
		"\tbuild\t-ldflags=\"-X main.version=1.2.3\"\n\tbuild\tGOARCH=arm64\n\tbuild\tGOOS=darwin\n\tbuild\tvcs.modified=false\n"
	if res.Stdout != want {
		t.Errorf("go version -m = %q, want %q", res.Stdout, want)
	}
	script := filepath.Join(t.TempDir(), "kit.sh")
	write(t, script, "#!/bin/sh\n")
	if res := run(t, m, "go", "version", "-m", script); res.OK() {
		t.Errorf("go version -m of a binary go didn't build = %+v, want a failure", res)
	}
}

func TestGo_VersionMNamesThePackageItWasBuiltFrom(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	path := filepath.Join(t.TempDir(), "kit")
	if err := fakemac.WriteBuilt(path, fakemac.Built{Go: map[string]string{"GOOS": "darwin"}, Package: "example.com/kit/cmd/kit"}); err != nil {
		t.Fatal(err)
	}

	res := run(t, m, "go", "version", "-m", path)

	if want := path + ": go1.27\n\tpath\texample.com/kit/cmd/kit\n"; !strings.HasPrefix(res.Stdout, want) {
		t.Errorf("go version -m = %q, want it to begin %q", res.Stdout, want)
	}
}

// archCase is a binary built for archs, run as chip on a Mac that's Intel
// where intel says so, else Apple silicon.
type archCase struct {
	name  string
	intel bool
	archs []string
	chip  string
}

// runAs runs c's binary as c's chip on c's Mac, giving what it came to and
// the binary's path.
func runAs(t *testing.T, c archCase) (runner.Result, string) {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	m.Builds.Intel = c.intel
	path := filepath.Join(t.TempDir(), "kit")
	if err := fakemac.WriteBuilt(path, fakemac.Built{Archs: c.archs, Version: "kit version 1.2.3"}); err != nil {
		t.Fatal(err)
	}
	return run(t, m, "arch", "-"+c.chip, path, "--version"), path
}

func TestArch_RunsABinaryAsAChipTheMacRuns(t *testing.T) {
	t.Parallel()
	tests := []archCase{
		{name: "Apple silicon runs its own", archs: []string{"arm64"}, chip: "arm64"},
		{name: "Apple silicon runs a universal binary as its own chip", archs: []string{"arm64", "x86_64"}, chip: "arm64"},
		{name: "an Intel Mac runs its own", intel: true, archs: []string{"arm64", "x86_64"}, chip: "x86_64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if res, _ := runAs(t, tt); res != (runner.Result{Stdout: "kit version 1.2.3\n"}) {
				t.Errorf("arch -%s of a binary for %q = %+v, want what it prints", tt.chip, tt.archs, res)
			}
		})
	}
}

func TestArch_RefusesABinaryTheMacCantRunAsThatChip(t *testing.T) {
	t.Parallel()
	tests := []archCase{
		{name: "Apple silicon, without Rosetta, runs no Intel binary", archs: []string{"x86_64"}, chip: "x86_64"},
		{name: "nor a universal binary as Intel's", archs: []string{"arm64", "x86_64"}, chip: "x86_64"},
		{name: "an Intel Mac runs no Apple-silicon binary", intel: true, archs: []string{"arm64", "x86_64"}, chip: "arm64"},
		{name: "not as a chip it isn't built for", intel: true, archs: []string{"arm64"}, chip: "x86_64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res, path := runAs(t, tt)
			if want := (runner.Result{Code: 1, Stderr: "arch: posix_spawnp: " + path + ": Bad CPU type in executable"}); res != want {
				t.Errorf("arch -%s of a binary for %q = %+v, want %+v", tt.chip, tt.archs, res, want)
			}
		})
	}
}

func TestSysctl_SaysWhetherTheMacIsAppleSilicon(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	intel := fakemac.New(t, t.TempDir())
	intel.Builds.Intel = true

	apple, other := run(t, m, "sysctl", "-in", "hw.optional.arm64"), run(t, intel, "sysctl", "-in", "hw.optional.arm64")

	if apple.Stdout != "1\n" || other.Stdout != "" {
		t.Errorf("sysctl -in hw.optional.arm64 = %q on Apple silicon, %q on Intel, want 1 and nothing", apple.Stdout, other.Stdout)
	}
}

func TestLipo_NamesTheChipsABinaryIsBuiltFor(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	universal, script := filepath.Join(t.TempDir(), "kit"), filepath.Join(t.TempDir(), "kit.sh")
	if err := fakemac.WriteBuilt(universal, fakemac.Built{Archs: []string{"x86_64", "arm64"}}); err != nil {
		t.Fatal(err)
	}
	write(t, script, "#!/bin/sh\n")

	chips, none := run(t, m, "lipo", "-archs", universal), run(t, m, "lipo", "-archs", script)

	if chips.Stdout != "x86_64 arm64\n" || none.OK() {
		t.Errorf("lipo -archs = %+v of a universal binary, %+v of a script, want x86_64 arm64, then a failure", chips, none)
	}
}

func TestShell_GoBuildReadsTagsAsGoDoes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, tags, want string
	}{
		{name: "split on commas", tags: "a,,b", want: "a,b"},
		{name: "split on spaces", tags: "'a  b'", want: "a,b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			out := filepath.Join(t.TempDir(), "kit")

			built := goBuild(t, m, runner.Command{Name: "sh", Args: []string{"-c", "go build -tags " + tt.tags + " -o " + out + " ."}}, out)

			if built.Go["-tags"] != tt.want {
				t.Errorf("go build -tags %s stamped -tags=%s, want %s", tt.tags, built.Go["-tags"], tt.want)
			}
		})
	}
}

func TestShell_GoBuildRefusesASpaceSeparatedListHoldingAComma(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())

	res := run(t, m, "sh", "-c", "go build -tags 'a, b' -o "+filepath.Join(t.TempDir(), "kit")+" .")

	if res.OK() || res.Stderr != "go: -tags space-separated list contains comma" {
		t.Errorf("go build -tags 'a, b' = %+v, want go's refusal", res)
	}
}

func TestGo_EnvGivesGosDefaultsForTheMacsChip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		intel bool
		want  string
	}{
		{name: "Apple silicon", want: "\n\n\nv8.0\noff\n"},
		{name: "an Intel Mac", intel: true, want: "\n\nv1\n\noff\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Builds.Intel = tt.intel

			res := run(t, m, "go", "env", "GOFLAGS", "GOEXPERIMENT", "GOAMD64", "GOARM64", "GOFIPS140")

			if res.Stdout != tt.want {
				t.Errorf("go env = %q, want what the real go says, %q", res.Stdout, tt.want)
			}
		})
	}
}
