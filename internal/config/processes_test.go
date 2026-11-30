package config_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

func TestLoadProcesses_ReadsEachProcess(t *testing.T) {
	t.Parallel()
	developerID := []config.Block{
		config.BlockBuild, config.BlockSign, config.BlockNotarise, config.BlockStaple,
		config.BlockVerify, config.BlockPackage, config.BlockSum, config.BlockKeep,
	}
	publish := []config.Block{config.BlockGitHubRelease, config.BlockTap}

	got, err := config.LoadProcesses("testdata")

	if err != nil {
		t.Fatalf("LoadProcesses(testdata) error = %v", err)
	}
	want := config.Processes{
		Path:  filepath.Join("testdata", "processes.toml"),
		Found: true,
		Named: []config.Process{
			{Name: "go-tool", Workflows: []config.Workflow{{Name: "prepare", Blocks: developerID}, {Name: "publish", Blocks: publish}}},
			{Name: "mac-app", Workflows: []config.Workflow{{Name: "prepare", Blocks: developerID}, {Name: "publish", Blocks: publish}}},
			{Name: "ios-app", Workflows: []config.Workflow{
				{Name: "prepare", Blocks: []config.Block{config.BlockArchive, config.BlockKeep}},
				{Name: "publish", Blocks: []config.Block{config.BlockTestFlight}},
			}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("LoadProcesses(testdata) =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadProcesses_KeepsTheFilesOrder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "processes.toml"), "schema = 2\n[zeta]\nship = [\"keep\"]\nbuild = [\"build\"]\n[alpha]\nrun = [\"sign\"]\n")

	got, err := config.LoadProcesses(dir)

	if err != nil {
		t.Fatalf("LoadProcesses() error = %v", err)
	}
	if names := got.Names(); !reflect.DeepEqual(names, []string{"zeta", "alpha"}) {
		t.Errorf("LoadProcesses() names = %q, want zeta, alpha", names)
	}
	zeta, _ := got.Find("zeta")
	if len(zeta.Workflows) != 2 || zeta.Workflows[0].Name != "ship" || zeta.Workflows[1].Name != "build" {
		t.Errorf("LoadProcesses() zeta = %+v, want ship then build", zeta)
	}
}

func TestLoadProcesses_KeepsTheFilesOrderOfDottedKeys(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "processes.toml"), "schema = 2\nzeta.ship = [\"keep\"]\nalpha.run = [\"sign\"]\nzeta.build = [\"build\"]\n")

	got, err := config.LoadProcesses(dir)

	if err != nil {
		t.Fatalf("LoadProcesses() error = %v", err)
	}
	if names := got.Names(); !reflect.DeepEqual(names, []string{"zeta", "alpha"}) {
		t.Errorf("LoadProcesses() names = %q, want zeta, alpha", names)
	}
	zeta, _ := got.Find("zeta")
	if len(zeta.Workflows) != 2 || zeta.Workflows[0].Name != "ship" || zeta.Workflows[1].Name != "build" {
		t.Errorf("LoadProcesses() zeta = %+v, want ship then build", zeta)
	}
}

func TestLoadProcesses_NoFileIsNoProcesses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	got, err := config.LoadProcesses(dir)

	want := config.Processes{Path: filepath.Join(dir, "processes.toml")}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadProcesses() with no file = %+v, %v, want %+v, nil", got, err, want)
	}
}

func TestProcesses_FindsAProcessByName(t *testing.T) {
	t.Parallel()
	ps, err := config.LoadProcesses("testdata")
	if err != nil {
		t.Fatal(err)
	}

	found, ok := ps.Find("ios-app")
	_, missing := ps.Find("rust-tool")

	if !ok || found.Name != "ios-app" || missing {
		t.Errorf("Find(ios-app) = %+v, %v; Find(rust-tool) found %v; want ios-app found, rust-tool not", found, ok, missing)
	}
}

func TestLoadProcesses_Refusals(t *testing.T) {
	t.Parallel()
	const blocks = "build, sign, notarise, staple, verify, package, sum, keep, archive, github-release, tap, testflight"
	tests := []struct {
		name     string
		text     string
		wantWhat string
		wantFix  string
	}{
		{name: "no schema", text: "[go-tool]\nprepare = [\"build\"]\n", wantWhat: "schema is required", wantFix: "add schema = 2 at the top of processes.toml"},
		{name: "schema 1", text: "schema = 1\n[go-tool]\nprepare = [\"build\"]\n", wantWhat: "schema must be 2"},
		{name: "a key that isn't a process", text: "schema = 2\nkind = \"go\"\n", wantWhat: "unknown key kind"},
		{name: "a process name in capitals", text: "schema = 2\n[Go-Tool]\nprepare = [\"build\"]\n", wantWhat: "Go-Tool names a process, and must be lower-case letters, digits and -, as go-tool"},
		{name: "a process name with _", text: "schema = 2\n[go_tool]\nprepare = [\"build\"]\n", wantWhat: "go_tool names a process, and must be lower-case letters, digits and -, as go-tool"},
		{name: "a workflow outside a process", text: "schema = 2\nprepare = [\"build\"]\n", wantWhat: "prepare is a workflow outside a process: a process is a table of workflows", wantFix: "put it under its process's name, as [go-tool]"},
		{name: "a process with no workflow", text: "schema = 2\n[go-tool]\n", wantWhat: "go-tool holds no workflow", wantFix: `give it one, as prepare = ["build", "sign"]`},
		{name: "a workflow name press can't take", text: "schema = 2\n[go-tool]\n-prepare = [\"build\"]\n", wantWhat: "go-tool.-prepare names a workflow, and must be lower-case letters, digits and -, as prepare"},
		{name: "a workflow not a list", text: "schema = 2\n[go-tool]\nprepare = \"build\"\n", wantWhat: "go-tool.prepare must be a list of strings"},
		{name: "a workflow of numbers", text: "schema = 2\n[go-tool]\nprepare = [1, 2]\n", wantWhat: "go-tool.prepare must be a list of strings"},
		{name: "a workflow a table", text: "schema = 2\n[go-tool.prepare]\nfirst = \"build\"\n", wantWhat: "go-tool.prepare must be a list of strings"},
		{name: "an empty block", text: "schema = 2\n[go-tool]\nprepare = [\"build\", \"\"]\n", wantWhat: "go-tool.prepare holds an empty block", wantFix: "name each block as press does, as build"},
		{name: "an empty workflow", text: "schema = 2\n[go-tool]\nprepare = []\n", wantWhat: "go-tool.prepare holds no block: give at least one"},
		{name: "an unknown block", text: "schema = 2\n[go-tool]\nprepare = [\"build\", \"deploy\"]\n", wantWhat: "go-tool.prepare holds deploy, which isn't one of press's blocks: " + blocks},
		{name: "a block in another's case", text: "schema = 2\n[go-tool]\nprepare = [\"Build\"]\n", wantWhat: "go-tool.prepare holds Build, which isn't one of press's blocks: " + blocks},
		{name: "a block twice", text: "schema = 2\n[go-tool]\nprepare = [\"build\", \"sign\", \"build\"]\n", wantWhat: "go-tool.prepare holds build twice: each block runs once in a workflow"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "processes.toml")
			write(t, path, tt.text)

			_, err := config.LoadProcesses(dir)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || failure.ExitCode(err) != 3 {
				t.Fatalf("LoadProcesses() error = %v, want a config error, exit 3", err)
			}
			if want := path + ": " + tt.wantWhat; e.What != want || e.Fix != tt.wantFix {
				t.Errorf("LoadProcesses() refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, want, tt.wantFix)
			}
		})
	}
}
