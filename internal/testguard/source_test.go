package testguard_test

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// These tests read the module's source, so a package can't leave the guard
// out, nor a test or the code under it slip around the seams, without failing
// here.

const (
	module      = "github.com/leeovery/press"
	guardImport = module + "/internal/testguard"
	// guardDir is testguard's folder, the one place allowed to change the
	// environment, and, but for main, to read the process.
	guardDir = "internal/testguard"
	// runnerDir is the one package that starts a process.
	runnerDir = "internal/runner"
	// mainDir reads the process once and hands it down.
	mainDir = "cmd/press"
	// smokeDir is the real-tools smoke test, which runs outside the guard,
	// but only in files built under the smoke tag.
	smokeDir = "internal/smoke"
)

// testOnly are the packages only tests import: the fakes and stand-ins, and
// the smoke test's harness.
var testOnly = []string{
	module + "/internal/fakemac",
	module + "/internal/runner/runnertest",
	module + "/internal/asc/asctest",
	module + "/internal/smoke",
}

// grabBags name no job, so any code fits under them.
var grabBags = []string{"util", "utils", "common", "helpers", "misc", "shared", "types", "models"}

// The fix each problem found gives.
const (
	testMainFix    = "func TestMain(m *testing.M) { testguard.Main(m) }"
	environmentFix = "set a variable with t.Setenv in a test, or give the command its own (runner.Command's Env)"
	processFix     = "run it as a runner.Command through the runner.Runner you were handed"
	readFix        = "take it from what cmd/press/main.go hands down (cli.Process)"
	earlyReadFix   = "read it when it's needed, from what main hands down"
	testOnlyFix    = "import it from a _test.go file alone"
	transportFix   = "clone http.DefaultTransport, whose dials testguard guards, and change the clone"
	userFix        = "take the home folder main hands down, which follows HOME"
	nameFix        = "name it for its one job, or move each function to the package it serves"
	rowFix         = "run each as t.Run(tt.name, …)"
)

// target is some of a package's functions or variables: its import path and
// their names.
type target struct {
	importPath string
	names      []string
}

var (
	environmentChangers = []target{
		{importPath: "os", names: []string{"Setenv", "Unsetenv", "Clearenv"}},
		{importPath: "syscall", names: []string{"Setenv", "Unsetenv", "Clearenv"}},
	}
	processStarting = []target{
		{importPath: "os", names: []string{"StartProcess"}},
		{importPath: "syscall", names: []string{"Exec", "ForkExec", "StartProcess"}},
		{importPath: "golang.org/x/sys/unix", names: []string{"Exec"}},
	}
	environmentReaders = []target{
		{importPath: "os", names: []string{"Getenv", "LookupEnv", "Environ", "ExpandEnv", "UserHomeDir", "UserConfigDir", "UserCacheDir"}},
		{importPath: "syscall", names: []string{"Getenv", "Environ"}},
	}
	// processReaders are what main reads of the process and hands down: its
	// environment, home, temporary and working folders, arguments, streams
	// and pid.
	processReaders = []target{
		{importPath: "os", names: []string{
			"Getenv", "LookupEnv", "Environ", "ExpandEnv", "UserHomeDir", "UserConfigDir", "UserCacheDir",
			"TempDir", "Getwd", "Getpid", "Args", "Stdin", "Stdout", "Stderr",
		}},
		{importPath: "syscall", names: []string{"Getenv", "Environ", "Getpid", "Getwd"}},
	}

	// transports is the type of a transport: one made from scratch dials past
	// testguard's guard.
	transports = []target{{importPath: "net/http", names: []string{"Transport"}}}
)

func TestSource_EveryPackageWithTestsHasTheGuard(t *testing.T) {
	t.Parallel()
	reportEach(t, unguardedPackages(parseModule(t, moduleRoot(t))))
}

func TestSource_OnlyRunnerImportsOsExec(t *testing.T) {
	t.Parallel()
	reportEach(t, processStarts(parseModule(t, moduleRoot(t))))
}

func TestSource_OnlyMainReadsTheProcess(t *testing.T) {
	t.Parallel()
	reportEach(t, processReads(parseModule(t, moduleRoot(t))))
}

func TestSource_OnlyTheGuardChangesTheEnvironment(t *testing.T) {
	t.Parallel()
	reportEach(t, environmentChanges(parseModule(t, moduleRoot(t))))
}

func TestSource_NothingReadsTheEnvironmentAsItsPackageInitialises(t *testing.T) {
	t.Parallel()
	reportEach(t, earlyEnvironmentReads(parseModule(t, moduleRoot(t))))
}

func TestSource_FakemacOnlyInTests(t *testing.T) {
	t.Parallel()
	reportEach(t, testOnlyImports(parseModule(t, moduleRoot(t))))
}

func TestSource_TransportsCloneTheDefault(t *testing.T) {
	t.Parallel()
	reportEach(t, transportsMade(parseModule(t, moduleRoot(t))))
}

func TestSource_NoOsUser(t *testing.T) {
	t.Parallel()
	reportEach(t, userImports(parseModule(t, moduleRoot(t))))
}

func TestSource_PackagesAreNamedForTheirJob(t *testing.T) {
	t.Parallel()
	reportEach(t, grabBagNames(parseModule(t, moduleRoot(t))))
}

func TestSource_TableRowsRunAsSubtests(t *testing.T) {
	t.Parallel()
	reportEach(t, rowsOutsideRun(parseModule(t, moduleRoot(t))))
}

func TestSource_TheGuardsFindWhatTheyGuardAgainst(t *testing.T) {
	t.Parallel()
	files := parseModule(t, writeModule(t, fixture))
	const testMainDoesMore = "TestMain must do nothing but call testguard.Main, as anything else runs outside the guard; make it "
	tests := []struct {
		name string
		got  []string
		want []string
	}{
		{
			name: "unguardedPackages",
			got:  unguardedPackages(files),
			want: []string{
				"exited/main_test.go:10: " + testMainDoesMore + testMainFix,
				"exits/main_test.go:10: " + testMainDoesMore + testMainFix,
				"internal/runner/exec_test.go:1: the package has tests but no TestMain to guard them; add main_test.go holding " + testMainFix,
				"internal/smoke/plain_test.go:1: the package has tests but no TestMain to guard them; add main_test.go holding " + testMainFix,
				"prepared/main_test.go:9: " + testMainDoesMore + testMainFix,
				"unguarded/unguarded_test.go:1: the package has tests but no TestMain to guard them; add main_test.go holding " + testMainFix,
				"unwatched/main_test.go:8: " + testMainDoesMore + testMainFix,
			},
		},
		{
			name: "processStarts",
			got:  processStarts(files),
			want: []string{
				"internal/runner/runnertest/fake.go:3: imports os/exec, which only internal/runner may; " + processFix,
				"starter/starter.go:6: imports os/exec, which only internal/runner may; " + processFix,
				"starter/starter.go:15: os.StartProcess starts a process, which only internal/runner may; " + processFix,
				"starter/starter.go:16: syscall.Exec starts a process, which only internal/runner may; " + processFix,
				"starter/starter_test.go:5: imports os/exec, which only internal/runner may; " + processFix,
			},
		},
		{
			name: "processReads",
			got:  processReads(files),
			want: []string{
				"early/early.go:9: os.Getenv reads the process, which only cmd/press may; " + readFix,
				"early/early.go:12: os.LookupEnv reads the process, which only cmd/press may; " + readFix,
				"early/early.go:15: os.UserHomeDir reads the process, which only cmd/press may; " + readFix,
				"early/early.go:18: os.Getenv reads the process, which only cmd/press may; " + readFix,
				"early/early.go:19: os.Getenv reads the process, which only cmd/press may; " + readFix,
				"early/early.go:22: os.Getenv reads the process, which only cmd/press may; " + readFix,
				"reader/reader.go:6: os.Getenv reads the process, which only cmd/press may; " + readFix,
				"reader/reader.go:7: os.UserHomeDir reads the process, which only cmd/press may; " + readFix,
				"reader/reader.go:8: os.Stdout reads the process, which only cmd/press may; " + readFix,
				"reader/reader.go:9: os.Args reads the process, which only cmd/press may; " + readFix,
				"reader/reader.go:10: os.TempDir reads the process, which only cmd/press may; " + readFix,
			},
		},
		{
			name: "environmentChanges",
			got:  environmentChanges(files),
			want: []string{
				"internal/testguard/guard_test.go:11: os.Setenv changes the process's environment, which only testguard may; " + environmentFix,
				"setenv/setenv.go:5: os.Setenv changes the process's environment, which only testguard may; " + environmentFix,
				"setenv/setenv_test.go:14: os.Setenv changes the process's environment, which only testguard may; " + environmentFix,
				"setenv/setenv_test.go:15: os.Unsetenv changes the process's environment, which only testguard may; " + environmentFix,
				"setenv/setenv_test.go:16: syscall.Clearenv changes the process's environment, which only testguard may; " + environmentFix,
			},
		},
		{
			name: "earlyEnvironmentReads",
			got:  earlyEnvironmentReads(files),
			want: []string{
				"early/early.go:9: os.Getenv reads the environment as the package initialises, before testguard has isolated it; " + earlyReadFix,
				"early/early.go:12: os.LookupEnv reads the environment as the package initialises, before testguard has isolated it; " + earlyReadFix,
				"early/early.go:15: os.UserHomeDir reads the environment as the package initialises, before testguard has isolated it; " + earlyReadFix,
				"early/early_test.go:10: os.Getenv reads the environment as the package initialises, before testguard has isolated it; " + earlyReadFix,
			},
		},
		{
			name: "testOnlyImports",
			got:  testOnlyImports(files),
			want: []string{
				"pipeline/pipeline.go:3: imports " + module + "/internal/fakemac, which only tests may; " + testOnlyFix,
				"pipeline/run.go:3: imports " + module + "/internal/runner/runnertest, which only tests may; " + testOnlyFix,
			},
		},
		{
			name: "transportsMade",
			got:  transportsMade(files),
			want: []string{
				"transport/transport.go:5: http.Transport made from scratch dials past testguard's guard; " + transportFix,
				"transport/transport.go:8: http.Transport made from scratch dials past testguard's guard; " + transportFix,
				"transport/transport.go:9: http.Transport made from scratch dials past testguard's guard; " + transportFix,
				"transport/transport_test.go:13: http.Transport made from scratch dials past testguard's guard; " + transportFix,
			},
		},
		{
			name: "userImports",
			got:  userImports(files),
			want: []string{
				"user/user.go:3: os/user finds the home folder past HOME, where testguard can't move it; " + userFix,
				"user/user_test.go:5: os/user finds the home folder past HOME, where testguard can't move it; " + userFix,
			},
		},
		{
			name: "grabBagNames",
			got:  grabBagNames(files),
			want: []string{"util: package util: " + nameFix},
		},
		{
			name: "rowsOutsideRun",
			got:  rowsOutsideRun(files),
			want: []string{
				"rows/rows_test.go:14: a table's rows run outside t.Run: " + rowFix,
				"rows/rows_test.go:37: a table's rows run outside t.Run: " + rowFix,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !slices.Equal(tt.got, tt.want) {
				t.Errorf("%s found\n%s\nwant\n%s", tt.name, strings.Join(tt.got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// fixture is a module with a package for each problem the guards look for,
// and some they must let be, by path from its root.
var fixture = map[string]string{
	"go.mod":             "module example.com/fixture\n",
	"plain/plain.go":     "package plain\n",
	"testdata/x_test.go": "package x\n",
	"vendor/x_test.go":   "package x\n",
	".hidden/x_test.go":  "package x\n",
	"_ignored/x_test.go": "package x\n",
	"guarded/main_test.go": `package guarded_test

import (
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }
`,
	"aliased/main_test.go": `package aliased

import (
	"testing"

	guard "github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { guard.Main(m) }
`,
	"exited/main_test.go": `package exited

import (
	"os"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { os.Exit(testguard.Main(m)) }
`,
	"unguarded/unguarded_test.go": `package unguarded

import "testing"

func TestSomething(t *testing.T) {}
`,
	"exits/main_test.go": `package exits_test

import (
	"os"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) {
	testguard.Main(m)
	os.Exit(0)
}
`,
	"unwatched/main_test.go": `package unwatched

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(m.Run()) }
`,
	"prepared/main_test.go": `package prepared

import (
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) {
	prepare()
	testguard.Main(m)
}

func prepare() {}
`,
	"internal/smoke/smoke_test.go": `//go:build smoke

package smoke_test

import "testing"

func TestSmoke_CheckPasses(t *testing.T) {}
`,
	"internal/smoke/plain_test.go": `package smoke_test

import "testing"

func TestSomething(t *testing.T) {}
`,
	"setenv/setenv.go": `package setenv

import "os"

func configure() { _ = os.Setenv("TZ", "UTC") }
`,
	"setenv/setenv_test.go": `package setenv

import (
	"os"
	"syscall"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestSomething(t *testing.T) {
	os.Setenv("PRESS_CONFIG_DIR", "/nonexistent")
	defer os.Unsetenv("PRESS_CONFIG_DIR")
	_ = syscall.Clearenv
	t.Setenv("MINT_NEW_VERSION", "1.2.3")
}
`,
	"internal/testguard/env.go": `package testguard

import "os"

func isolate() { _ = os.Setenv("HOME", "/nonexistent") }
`,
	"internal/testguard/guard_test.go": `package testguard_test

import (
	"os"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }
func TestSomething(t *testing.T) { _ = os.Setenv("HOME", "/nonexistent") }
`,
	"internal/testguard/child_test.go": `package testguard_test

import (
	"os"
	"os/exec"
	osuser "os/user"
	"net/http"
)

var realHome = os.Getenv("HOME")

var realUser, _ = osuser.Current()

var bare = &http.Transport{}

func child() { _ = exec.Command(os.Args[0]).Run() }
`,
	"internal/runner/exec.go": `package runner

import (
	"os"
	"os/exec"
)

func start(name string) error {
	_, _ = os.StartProcess(name, nil, &os.ProcAttr{})
	return exec.Command(name).Run()
}
`,
	"internal/runner/exec_test.go": `package runner

import "os/exec"

var run = exec.Command
`,
	"internal/runner/runnertest/fake.go": `package runnertest

import "os/exec"

var run = exec.Command
`,
	"starter/starter.go": `package starter

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

func runCommand(ctx context.Context, name string) error {
	return exec.CommandContext(ctx, name).Run()
}

func unlisted() {
	_, _ = os.StartProcess("/usr/bin/codesign", nil, &os.ProcAttr{})
	_ = syscall.Exec("/usr/bin/security", nil, nil)
}
`,
	"starter/starter_test.go": `package starter

import (
	"os"
	"os/exec"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestSomething(t *testing.T) { _ = exec.Command("true").Run() }
`,
	"cmd/press/main.go": `package main

import (
	"fmt"
	"os"
)

func main() { fmt.Fprintln(os.Stdout, os.Getenv("HOME"), os.Args) }
`,
	"reader/reader.go": `package reader

import "os"

func read() {
	_ = os.Getenv("PRESS_CONFIG_DIR")
	_, _ = os.UserHomeDir()
	_ = os.Stdout
	_ = os.Args
	_ = os.TempDir()
}

func given(getenv func(string) string) string { return getenv("HOME") }
`,
	"reader/reader_test.go": `package reader

import (
	"os"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestSomething(t *testing.T) { _ = os.Getenv("HOME") }
`,
	"early/early.go": `package early

import (
	"os"
	"strings"
	"sync"
)

var home = os.Getenv("HOME")

var (
	config, _ = os.LookupEnv("PRESS_CONFIG_DIR")
)

var fallback = func() string { dir, _ := os.UserHomeDir(); return dir }()

var (
	lazy   = sync.OnceValue(func() string { return os.Getenv("MINT_NEW_VERSION") })
	getenv = os.Getenv
)

func later() string { return strings.TrimSpace(os.Getenv("HOME")) }
`,
	"early/early_test.go": `package early

import (
	"os"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

var token = os.Getenv("GH_TOKEN")

func TestMain(m *testing.M) { testguard.Main(m) }
`,
	"pipeline/pipeline.go": `package pipeline

import "github.com/leeovery/press/internal/fakemac"

var mac = fakemac.New
`,
	"pipeline/run.go": `package pipeline

import "github.com/leeovery/press/internal/runner/runnertest"

var fake = runnertest.New
`,
	"pipeline/pipeline_test.go": `package pipeline

import (
	"os"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

var mac2 = fakemac.New
`,
	"internal/fakemac/git.go": `package fakemac

import "github.com/leeovery/press/internal/runner/runnertest"

var fake = runnertest.New
`,
	"transport/transport.go": `package transport

import "net/http"

var fresh = &http.Transport{}

func made() {
	_ = new(http.Transport)
	var zero http.Transport
	_ = &zero
}

func cloned() *http.Transport {
	return http.DefaultTransport.(*http.Transport).Clone()
}

func takes(*http.Transport) {}
`,
	"transport/transport_test.go": `package transport

import (
	"net/http"
	"os"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestSomething(t *testing.T) { _ = &http.Client{Transport: &http.Transport{DisableCompression: true}} }
`,
	"user/user.go": `package user

import osuser "os/user"

func home() string {
	u, err := osuser.Current()
	if err != nil {
		return ""
	}
	return u.HomeDir
}
`,
	"user/user_test.go": `package user

import (
	"os"
	osuser "os/user"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestHome(t *testing.T) { _, _ = osuser.Current() }
`,
	"util/util.go": "package util\n",
	"util/more.go": "package util\n",
	"rows/rows_test.go": `package rows

import (
	"os"
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestTotal(t *testing.T) {
	tests := []struct{ in, want int }{{1, 1}}
	for _, tt := range tests {
		if tt.in != tt.want {
			t.Errorf("Total(%d) = %d, want %d", tt.in, tt.in, tt.want)
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct{ name string }{{"empty"}}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {})
	}
}

func TestLoad(t *testing.T) {
	tests := []struct{ name string }{{"empty"}}
	for _, tt := range tests {
		inEach(t, tt.name, func(t *testing.T) {})
	}
}

func TestFake(t *testing.T) {
	tests := []struct{ name string }{{"git"}}
	for _, tt := range tests {
		f := &fake{}
		f.Run(tt.name)
	}
}

func inEach(t *testing.T, name string, row func(t *testing.T)) { t.Run(name, row) }

type fake struct{ ran []string }

func (f *fake) Run(name string) { f.ran = append(f.ran, name) }
`,
}

// unguardedPackages finds each package with tests whose TestMain is anything
// but testguard.Main(m), or that has none. The smoke test's files
// built only under the smoke tag run outside the guard, by design.
func unguardedPackages(files []sourceFile) []string {
	tests := make(map[string][]sourceFile)
	for _, f := range files {
		if f.isTest() && !f.smokeOnly() {
			tests[f.dir()] = append(tests[f.dir()], f)
		}
	}
	var problems []string
	for _, dir := range slices.Sorted(maps.Keys(tests)) {
		if problem := testMainProblem(tests[dir]); problem != "" {
			problems = append(problems, problem)
		}
	}
	return problems
}

// testMainProblem says what's wrong with the TestMain among a package's test
// files, or "" when nothing is.
func testMainProblem(files []sourceFile) string {
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != "TestMain" {
				continue
			}
			if isGuardedMain(f, fn) {
				return ""
			}
			return fmt.Sprintf("%s: TestMain must do nothing but call testguard.Main, as anything else runs outside the guard; make it %s", f.at(fn.Pos()), testMainFix)
		}
	}
	first := files[0]
	return fmt.Sprintf("%s: the package has tests but no TestMain to guard them; add main_test.go holding %s", first.at(first.ast.Package), testMainFix)
}

// isGuardedMain reports whether fn's body is testguard.Main(m), m being its
// parameter, and nothing else.
func isGuardedMain(f sourceFile, fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	if fn.Body == nil || len(fn.Body.List) != 1 || len(params) != 1 || len(params[0].Names) != 1 {
		return false
	}
	want := fmt.Sprintf("%s.Main(%s)", f.importName(guardImport), params[0].Names[0].Name)
	return f.render(fn.Body.List[0]) == want
}

// processStarts finds each file, tests included, outside internal/runner
// that imports os/exec, and each use there of another way to start a process.
// testguard's own tests are let be: they run the test binary again, to prove
// the guard holds.
func processStarts(files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.dir() == runnerDir || f.testsTheGuard() {
			continue
		}
		for _, spec := range f.ast.Imports {
			if importPathOf(spec) == "os/exec" {
				problems = append(problems, fmt.Sprintf("%s: imports os/exec, which only internal/runner may; %s", f.at(spec.Pos()), processFix))
			}
		}
		for _, u := range uses(f, f.ast, processStarting) {
			problems = append(problems, fmt.Sprintf("%s: %s starts a process, which only internal/runner may; %s", f.at(u.pos), u.what, processFix))
		}
	}
	return problems
}

// processReads finds each read of the process, its environment, folders,
// arguments, streams or pid, in production code outside cmd/press and
// testguard: main reads them once and hands them down.
func processReads(files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.isTest() || f.dir() == mainDir || f.dir() == guardDir {
			continue
		}
		for _, u := range uses(f, f.ast, processReaders) {
			problems = append(problems, fmt.Sprintf("%s: %s reads the process, which only cmd/press may; %s", f.at(u.pos), u.what, readFix))
		}
	}
	return problems
}

// environmentChanges finds each reference, anywhere but testguard's own code,
// to a function that changes the process's environment.
func environmentChanges(files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.dir() == guardDir && !f.isTest() {
			continue
		}
		for _, u := range uses(f, f.ast, environmentChangers) {
			problems = append(problems, fmt.Sprintf("%s: %s changes the process's environment, which only testguard may; %s", f.at(u.pos), u.what, environmentFix))
		}
	}
	return problems
}

// earlyEnvironmentReads finds each read of the environment, tests included,
// but testguard's own, made as its package initialises, in a package-level
// variable's value or an init function: before TestMain runs, so before
// testguard has isolated it.
func earlyEnvironmentReads(files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.testsTheGuard() {
			continue
		}
		for _, decl := range f.ast.Decls {
			node := initialising(decl)
			if node == nil {
				continue
			}
			for _, u := range callsMadeBy(f, node, environmentReaders) {
				problems = append(problems, fmt.Sprintf("%s: %s reads the environment as the package initialises, before testguard has isolated it; %s", f.at(u.pos), u.what, earlyReadFix))
			}
		}
	}
	return problems
}

// testOnlyImports finds each production file that imports a package only
// tests may, fakemac's among them, but those packages' own files.
func testOnlyImports(files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.isTest() || f.inTestOnlyPackage() {
			continue
		}
		for _, spec := range f.ast.Imports {
			if p := importPathOf(spec); slices.Contains(testOnly, p) {
				problems = append(problems, fmt.Sprintf("%s: imports %s, which only tests may; %s", f.at(spec.Pos()), p, testOnlyFix))
			}
		}
	}
	return problems
}

// transportsMade finds each http.Transport made from scratch, anywhere but
// testguard's own tests: one whose dials testguard's guard doesn't see, as it
// sees those of http.DefaultTransport and every transport cloned from it.
func transportsMade(files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.testsTheGuard() {
			continue
		}
		for _, u := range valuesMade(f, f.ast, transports) {
			problems = append(problems, fmt.Sprintf("%s: %s made from scratch dials past testguard's guard; %s", f.at(u.pos), u.what, transportFix))
		}
	}
	return problems
}

// userImports finds each file, tests included, but testguard's own, that
// imports os/user, which finds the home folder from the system rather than
// HOME, and so past testguard.
func userImports(files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.testsTheGuard() {
			continue
		}
		for _, spec := range f.ast.Imports {
			if importPathOf(spec) == "os/user" {
				problems = append(problems, fmt.Sprintf("%s: os/user finds the home folder past HOME, where testguard can't move it; %s", f.at(spec.Pos()), userFix))
			}
		}
	}
	return problems
}

// grabBagNames finds each package named for no job, once.
func grabBagNames(files []sourceFile) []string {
	seen := make(map[string]bool)
	var problems []string
	for _, f := range files {
		name := strings.TrimSuffix(f.ast.Name.Name, "_test")
		if !seen[f.dir()] && slices.Contains(grabBags, name) {
			seen[f.dir()] = true
			problems = append(problems, fmt.Sprintf("%s: package %s: %s", f.dir(), name, nameFix))
		}
	}
	return problems
}

// rowsOutsideRun finds each loop in a test file over a table, a variable
// named tests or cases, whose body neither calls Run on one of its function's
// *testing.T or *testing.B parameters nor calls one of its package's runners:
// a function of its test files that takes one and calls Run on it.
func rowsOutsideRun(files []sourceFile) []string {
	var testFiles []sourceFile
	for _, f := range files {
		if f.isTest() {
			testFiles = append(testFiles, f)
		}
	}
	runs := runners(testFiles)
	var problems []string
	for _, f := range testFiles {
		for _, d := range f.ast.Decls {
			for _, fn := range functionsIn(d) {
				tees := testingParamsIn(fn)
				ast.Inspect(fn.body, func(n ast.Node) bool {
					loop, ok := n.(*ast.RangeStmt)
					if ok && isTable(loop.X) && !runsSubtests(loop.Body, tees, runs[packageOf(f)]) {
						problems = append(problems, fmt.Sprintf("%s: a table's rows run outside t.Run: %s", f.at(loop.Pos()), rowFix))
					}
					return true
				})
			}
		}
	}
	return problems
}

// function is a function's type and body, a FuncDecl's or a literal's.
type function struct {
	typ  *ast.FuncType
	body *ast.BlockStmt
}

// functionsIn are d's functions: a FuncDecl with a body, else each outermost
// function literal in d, whose own literals are read inside it.
func functionsIn(d ast.Decl) []function {
	if fn, ok := d.(*ast.FuncDecl); ok {
		if fn.Body == nil {
			return nil
		}
		return []function{{fn.Type, fn.Body}}
	}
	var fns []function
	ast.Inspect(d, func(n ast.Node) bool {
		lit, ok := n.(*ast.FuncLit)
		if ok {
			fns = append(fns, function{lit.Type, lit.Body})
		}
		return !ok
	})
	return fns
}

func isTable(x ast.Expr) bool {
	id, ok := x.(*ast.Ident)
	return ok && (id.Name == "tests" || id.Name == "cases")
}

// runsSubtests reports whether body calls Run on one of the testing
// parameters named, or calls one of the runners named.
func runsSubtests(body *ast.BlockStmt, tees, runners []string) bool {
	return slices.ContainsFunc(tees, func(name string) bool { return callsRunOn(body, name) }) ||
		callsRunner(body, runners)
}

// packageOf is f's package, by its folder and its name, so a package and its
// _test package in one folder don't lend each other runners.
func packageOf(f sourceFile) string {
	return f.dir() + ":" + f.ast.Name.Name
}

// runners are, by package, the functions of the test files that take a
// *testing.T or *testing.B and call Run on it. A Test, Benchmark or Fuzz
// function is none.
func runners(testFiles []sourceFile) map[string][]string {
	found := map[string][]string{}
	for _, f := range testFiles {
		for _, d := range f.ast.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil || isTestFunc(fn.Name.Name) {
				continue
			}
			if slices.ContainsFunc(testingParams(fn.Type), func(name string) bool { return callsRunOn(fn.Body, name) }) {
				found[packageOf(f)] = append(found[packageOf(f)], fn.Name.Name)
			}
		}
	}
	return found
}

func isTestFunc(name string) bool {
	return strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Benchmark") || strings.HasPrefix(name, "Fuzz")
}

// testingParamsIn are the names of the *testing.T and *testing.B parameters
// of fn and of every function literal in it.
func testingParamsIn(fn function) []string {
	names := testingParams(fn.typ)
	ast.Inspect(fn.body, func(n ast.Node) bool {
		if lit, ok := n.(*ast.FuncLit); ok {
			names = append(names, testingParams(lit.Type)...)
		}
		return true
	})
	return names
}

// testingParams are the names of a function's *testing.T and *testing.B
// parameters.
func testingParams(fn *ast.FuncType) []string {
	var names []string
	for _, field := range fn.Params.List {
		star, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "T" && sel.Sel.Name != "B") {
			continue
		}
		if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "testing" {
			continue
		}
		for _, n := range field.Names {
			names = append(names, n.Name)
		}
	}
	return names
}

// callsRunOn reports whether body calls Run on the variable named.
func callsRunOn(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == name {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// callsRunner reports whether body calls one of the runners named, a generic
// one instantiated explicitly among them.
func callsRunner(body *ast.BlockStmt, names []string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			fun := call.Fun
			switch x := fun.(type) {
			case *ast.IndexExpr:
				fun = x.X
			case *ast.IndexListExpr:
				fun = x.X
			}
			if id, ok := fun.(*ast.Ident); ok && slices.Contains(names, id.Name) {
				found = true
			}
		}
		return !found
	})
	return found
}

// initialising is the part of decl that runs as its package initialises: a
// variable declaration's values, or an init function's body. It's nil for
// anything else.
func initialising(decl ast.Decl) ast.Node {
	switch d := decl.(type) {
	case *ast.GenDecl:
		if d.Tok == token.VAR {
			return d
		}
	case *ast.FuncDecl:
		if d.Recv == nil && d.Name.Name == "init" && d.Body != nil {
			return d.Body
		}
	}
	return nil
}

// use is a reference to a target: where it is, and which, such as
// "os.Setenv".
type use struct {
	pos  token.Pos
	what string
}

// uses finds, in node of f, each reference to one of targets' names, in the
// order they come.
func uses(f sourceFile, node ast.Node, targets []target) []use {
	m := newMatcher(f, targets)
	var found []use
	ast.Inspect(node, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if what := m.match(sel); what != "" {
				found = append(found, use{pos: sel.Pos(), what: what})
			}
		}
		return true
	})
	return found
}

// valuesMade finds, in node of f, each place a value of one of targets' types
// is made: a composite literal, new, or a variable, field or element of the
// type itself. Each is a mention of the type but as what a pointer points to.
func valuesMade(f sourceFile, node ast.Node, targets []target) []use {
	m := newMatcher(f, targets)
	pointedTo := make(map[ast.Expr]bool)
	var found []use
	ast.Inspect(node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.StarExpr:
			pointedTo[n.X] = true
		case *ast.SelectorExpr:
			if what := m.match(n); what != "" && !pointedTo[n] {
				found = append(found, use{pos: n.Pos(), what: what})
			}
		}
		return true
	})
	slices.SortFunc(found, func(a, b use) int { return cmp.Compare(a.pos, b.pos) })
	return found
}

// callsMadeBy finds, in node of f, each call of one of targets' functions that
// running node makes. A call in a function literal waits for the literal to
// be called, so counts only when it's called there and then.
func callsMadeBy(f sourceFile, node ast.Node, targets []target) []use {
	m := newMatcher(f, targets)
	var found []use
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if lit, ok := n.Fun.(*ast.FuncLit); ok {
				ast.Inspect(lit.Body, visit)
			}
			if what := m.match(n.Fun); what != "" {
				found = append(found, use{pos: n.Pos(), what: what})
			}
		}
		return true
	}
	ast.Inspect(node, visit)
	return found
}

// matcher tells which of targets' names an expression of one file names.
type matcher struct {
	targets []target
	// pkgs are the names the file imports each target's package by.
	pkgs []string
}

func newMatcher(f sourceFile, targets []target) matcher {
	pkgs := make([]string, len(targets))
	for i, tg := range targets {
		pkgs[i] = f.importName(tg.importPath)
	}
	return matcher{targets: targets, pkgs: pkgs}
}

// match returns the target expr names, such as "os.Setenv", or "" when it
// names none.
func (m matcher) match(expr ast.Expr) string {
	for i, tg := range m.targets {
		if selects(expr, m.pkgs[i], tg.names...) {
			return path.Base(tg.importPath) + "." + expr.(*ast.SelectorExpr).Sel.Name
		}
	}
	return ""
}

// selects reports whether expr is one of names selected from pkg, the name a
// file imports a package by. No package is imported by "".
func selects(expr ast.Expr, pkg string, names ...string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || pkg == "" {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == pkg && slices.Contains(names, sel.Sel.Name)
}

func importPathOf(spec *ast.ImportSpec) string {
	p, _ := strconv.Unquote(spec.Path.Value)
	return p
}

// sourceFile is one of the module's Go files, parsed.
type sourceFile struct {
	// path is the file's path from the module's root, with slashes.
	path string
	fset *token.FileSet
	ast  *ast.File
}

func (f sourceFile) isTest() bool {
	return strings.HasSuffix(f.path, "_test.go")
}

// testsTheGuard reports whether f is one of testguard's own tests, which
// prove the guard holds by doing what it guards against.
func (f sourceFile) testsTheGuard() bool {
	return f.dir() == guardDir && f.isTest()
}

// inTestOnlyPackage reports whether f is a file of a package only tests may
// import.
func (f sourceFile) inTestOnlyPackage() bool {
	return slices.Contains(testOnly, module+"/"+f.dir())
}

// smokeOnly reports whether f is a file of the smoke test built only under
// the smoke tag: one its build constraint keeps out without the tag and lets
// in with it, every other tag set.
func (f sourceFile) smokeOnly() bool {
	if f.dir() != smokeDir {
		return false
	}
	for _, group := range f.ast.Comments {
		if group.Pos() >= f.ast.Package {
			break
		}
		for _, c := range group.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				return false
			}
			without := expr.Eval(func(tag string) bool { return tag != "smoke" })
			with := expr.Eval(func(string) bool { return true })
			return !without && with
		}
	}
	return false
}

func (f sourceFile) dir() string {
	return path.Dir(f.path)
}

// at is where pos is in the file: its path and line.
func (f sourceFile) at(pos token.Pos) string {
	return fmt.Sprintf("%s:%d", f.path, f.fset.Position(pos).Line)
}

// render is node of the file as gofmt prints it, or "" when it can't be.
func (f sourceFile) render(node ast.Node) string {
	var b strings.Builder
	if err := printer.Fprint(&b, f.fset, node); err != nil {
		return ""
	}
	return b.String()
}

// importName is the name the file refers to the package at importPath by, or
// "" when it doesn't import it by a name.
func (f sourceFile) importName(importPath string) string {
	for _, spec := range f.ast.Imports {
		if importPathOf(spec) != importPath {
			continue
		}
		if spec.Name == nil {
			return path.Base(importPath)
		}
		if name := spec.Name.Name; name != "_" && name != "." {
			return name
		}
	}
	return ""
}

// parseModule parses every Go file of the module at root, but those in
// folders ./... skips too: testdata and vendor, and those whose names start
// with a dot or an underscore. The root itself is never skipped so: a
// worktree sits inside .claude.
func parseModule(t *testing.T, root string) []sourceFile {
	t.Helper()
	fset := token.NewFileSet()
	var files []sourceFile
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && skipped(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution|parser.ParseComments)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, sourceFile{path: filepath.ToSlash(rel), fset: fset, ast: file})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(files, func(a, b sourceFile) int { return cmp.Compare(a.path, b.path) })
	return files
}

func skipped(dir string) bool {
	return dir == "testdata" || dir == "vendor" || strings.HasPrefix(dir, ".") || strings.HasPrefix(dir, "_")
}

// moduleRoot is the module's root: the folder above this package's, where go
// test runs its tests, that holds go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod in any folder above the package's")
		}
		dir = parent
	}
}

// writeModule writes files, by path from the root, into a new folder, and
// returns it.
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func reportEach(t *testing.T, problems []string) {
	t.Helper()
	for _, problem := range problems {
		t.Error(problem)
	}
}
