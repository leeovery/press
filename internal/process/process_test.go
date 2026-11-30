package process_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/process"
)

// The paths the builders' projects and processes are read from.
const (
	source        = "/Users/someone/tool/.press.toml"
	processesToml = "/Users/someone/.config/press/processes.toml"
)

// The blocks a Developer ID project builds and keeps with, and publishes
// with to a tap.
var (
	prepare = []string{"build", "sign", "notarise", "staple", "verify", "package", "sum", "keep"}
	publish = []string{"github-release", "tap"}
)

func TestResolve_ANamedProcess(t *testing.T) {
	t.Parallel()
	testdata := filepath.Join("..", "config", "testdata")
	ps, err := config.LoadProcesses(testdata)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kit", "mint", "sitrep", "spaceman", "stitch", "switchboard", "ferry", "press"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := loadProject(t, filepath.Join(testdata, "v2", name+".toml"))
			named, _ := ps.Find(p.Process)

			got, err := process.Resolve(p, ps)

			if err != nil {
				t.Fatalf("Resolve(%s) error = %v", name, err)
			}
			if want := workflowsOf(named.Workflows); !reflect.DeepEqual(got.Workflows, want) {
				t.Errorf("Resolve(%s) workflows = %+v, want %s's, %+v", name, got.Workflows, p.Process, want)
			}
		})
	}
}

func TestResolve_TheProjectsOwnWorkflows(t *testing.T) {
	t.Parallel()
	p := tool()
	p.Workflows = []config.Workflow{workflow("prepare", prepare...), workflow("publish", publish...)}

	got, err := process.Resolve(p, config.Processes{})

	want := []process.Workflow{flow("prepare", prepare...), flow("publish", publish...)}
	if err != nil || !reflect.DeepEqual(got.Workflows, want) {
		t.Errorf("Resolve() = %+v, %v, want workflows %+v", got, err, want)
	}
}

func TestResolve_SaysWhereItCameFrom(t *testing.T) {
	t.Parallel()
	named := tool()
	named.Process = "go-tool"
	own := tool()
	own.Workflows = []config.Workflow{workflow("prepare", prepare...), workflow("publish", publish...)}
	tests := []struct {
		name       string
		project    config.Project
		wantName   string
		wantSource string
	}{
		{name: "a named process, from processes.toml", project: named, wantName: "go-tool", wantSource: processesToml},
		{name: "the project's own, from its .press.toml", project: own, wantName: "", wantSource: source},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := process.Resolve(tt.project, processes(goTool()))

			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			if got.Name != tt.wantName || got.Source != tt.wantSource {
				t.Errorf("Resolve() = name %q from %q, want %q from %q", got.Name, got.Source, tt.wantName, tt.wantSource)
			}
		})
	}
}

func TestResolve_TheWorkflowsAreItsOwn(t *testing.T) {
	t.Parallel()
	p := tool()
	p.Process = "go-tool"
	ps := processes(goTool())

	got, err := process.Resolve(p, ps)
	if err != nil {
		t.Fatal(err)
	}
	got.Workflows[0].Blocks[0] = config.BlockArchive

	if b := ps.Named[0].Workflows[0].Blocks[0]; b != config.BlockBuild {
		t.Errorf("changing the resolved process changed processes.toml's: its first block is %s, want build", b)
	}
}

func TestResolve_AProjectWithNeitherHasNoProcess(t *testing.T) {
	t.Parallel()

	got, err := process.Resolve(tool(), config.Processes{Path: processesToml})

	if err != nil || !got.IsZero() || got.Schema != 2 {
		t.Errorf("Resolve() of a project with no process or workflows = %+v, %v, want no process, of its schema, 2, and no error", got, err)
	}
}

func TestResolve_ANamedProcessTheFileLacks(t *testing.T) {
	t.Parallel()
	p := tool()
	p.Process = "go-tool"
	tests := []struct {
		name      string
		processes config.Processes
		wantFix   string
	}{
		{name: "naming the ones it has", processes: processes(named("mac-app", workflow("prepare", prepare...)), named("ios-app", workflow("prepare", "archive", "keep"))), wantFix: "it has mac-app, ios-app: name one of them, or add [go-tool] to it"},
		{name: "where it has none", processes: processes(), wantFix: "add [go-tool] to it, with its workflows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := process.Resolve(p, tt.processes)

			refused(t, err, processesToml+" has no process go-tool, which "+source+" names", tt.wantFix)
		})
	}
}

func TestResolve_NoProcessesFile(t *testing.T) {
	t.Parallel()
	p := tool()
	p.Process = "go-tool"

	_, err := process.Resolve(p, config.Processes{Path: processesToml})

	refused(t, err,
		source+" names process go-tool, and /Users/someone/.config/press has no processes.toml",
		"write "+processesToml+", with [go-tool] and its workflows (https://github.com/leeovery/press/blob/main/docs/reference/processes-toml.md)",
	)
}

func TestResolve_OrderRules(t *testing.T) {
	t.Parallel()
	const devid = "build, sign, notarise, staple, verify, package, sum, keep, github-release, tap"
	tests := []struct {
		name      string
		project   config.Project
		processes config.Processes
		wantWhat  string
		wantFix   string
	}{
		{
			name:     "an App Store block on a Developer ID project",
			project:  own(tool(), workflow("prepare", "build", "archive")),
			wantWhat: source + ": workflows.prepare holds archive, an App Store block, and tool is a Developer ID project, whose blocks are " + devid,
			wantFix:  "take archive out of workflows.prepare",
		},
		{
			name:      "a Developer ID block on an App Store project, in a named process",
			project:   picks(mobile(), "go-tool"),
			processes: processes(goTool(), named("ios-app", workflow("prepare", "archive", "keep"))),
			wantWhat:  processesToml + ": go-tool.prepare holds build, a Developer ID block, and mobile is an App Store project, whose blocks are archive, keep, testflight",
			wantFix:   "name another process in " + source + ", as ios-app; or take build out of go-tool.prepare, though other projects may take go-tool too",
		},
		{
			name:     "a block twice",
			project:  own(tool(), workflow("prepare", "build", "sign", "sign")),
			wantWhat: source + ": workflows.prepare holds sign twice",
			wantFix:  "take one sign out of workflows.prepare: each block runs once in a workflow",
		},
		{
			name:     "notarise before sign",
			project:  own(tool(), workflow("prepare", "build", "notarise", "sign", "staple", "verify", "package", "sum", "keep")),
			wantWhat: source + ": workflows.prepare runs notarise before sign",
			wantFix:  "run a Developer ID project's blocks in their order, any left out: " + devid,
		},
		{
			name:     "tap before github-release",
			project:  own(tool(), workflow("prepare", prepare...), workflow("publish", "tap", "github-release")),
			wantWhat: source + ": workflows.publish runs tap before github-release",
			wantFix:  "run a Developer ID project's blocks in their order, any left out: " + devid,
		},
		{
			name:     "a workflow that builds without sum before keep",
			project:  own(tool(), workflow("prepare", "build", "sign", "notarise", "staple", "verify", "package", "keep")),
			wantWhat: source + ": workflows.prepare builds, so keep needs sum before it",
			wantFix:  "add sum to workflows.prepare, before keep",
		},
		{
			name:     "a workflow that builds without notarise, where something's notarised",
			project:  own(tool(), workflow("prepare", "build", "sign", "verify", "package", "sum", "keep")),
			wantWhat: source + ": workflows.prepare builds, so keep needs notarise before it, as tool has what Apple notarises",
			wantFix:  "add notarise to workflows.prepare, before keep",
		},
		{
			name:     "a workflow that builds without staple before package, where an app ships",
			project:  own(viewer(), workflow("prepare", "build", "sign", "notarise", "package", "sum", "keep")),
			wantWhat: source + ": workflows.prepare builds, so package needs staple before it, as viewer ships an app",
			wantFix:  "add staple to workflows.prepare, before package",
		},
		{
			name:     "a workflow that builds without staple before verify, where an app ships",
			project:  own(viewer(), workflow("prepare", "build", "sign", "notarise", "verify", "package", "sum", "keep")),
			wantWhat: source + ": workflows.prepare builds, so verify needs staple before it, as viewer ships an app",
			wantFix:  "add staple to workflows.prepare, before verify",
		},
		{
			name:      "a named process without staple, where the project ships an app and no other process is there",
			project:   picks(viewer(), "lean"),
			processes: processes(named("lean", workflow("prepare", "build", "sign", "notarise", "verify", "package", "sum", "keep"), workflow("publish", publish...))),
			wantWhat:  processesToml + ": lean.prepare builds, so verify needs staple before it, as viewer ships an app",
			wantFix:   "add a process for viewer to processes.toml, and name it in " + source + "; or add staple to lean.prepare, before verify, though other projects may take lean too",
		},
		{
			name:     "a workflow that builds and publishes",
			project:  own(tool(), workflow("release", append(slices.Clone(prepare), publish...)...)),
			wantWhat: source + ": workflows.release builds and publishes, but a workflow that builds runs before the tag, and publishing after it",
			wantFix:  "move github-release, tap out of workflows.release, into a workflow of their own, run after the tag",
		},
		{
			name:      "a named process's App Store workflow that builds and publishes",
			project:   picks(mobile(), "ios-app"),
			processes: processes(named("ios-app", workflow("release", "archive", "keep", "testflight"))),
			wantWhat:  processesToml + ": ios-app.release builds and publishes, but a workflow that builds runs before the tag, and publishing after it",
			wantFix:   "add a process for mobile to processes.toml, and name it in " + source + "; or move testflight out of ios-app.release, into a workflow of their own, run after the tag, though other projects may take ios-app too",
		},
		{
			name:     "a publishing process with no workflow that builds and keeps",
			project:  own(tool(), workflow("prepare", "build", "sign", "notarise", "staple", "verify", "package", "sum"), workflow("publish", publish...)),
			wantWhat: source + ": [workflows] publishes, and no workflow builds and keeps",
			wantFix:  "build and keep in exactly one workflow: press runs it again to build a tag its kept release doesn't fit",
		},
		{
			name:     "a publishing process with two workflows that build and keep",
			project:  own(tool(), workflow("prepare", prepare...), workflow("again", prepare...), workflow("publish", publish...)),
			wantWhat: source + ": [workflows] publishes, and workflows.prepare, workflows.again each build and keep",
			wantFix:  "build and keep in exactly one workflow: press runs it again to build a tag its kept release doesn't fit",
		},
		{
			name:     "tap without a formula or cask output",
			project:  withoutTap(own(tool(), workflow("prepare", prepare...), workflow("publish", publish...))),
			wantWhat: source + ": workflows.publish holds tap, and tool has no formula or cask for it to push",
			wantFix:  "give tool an [output.formula] or [output.cask], or take tap out of workflows.publish",
		},
		{
			name:      "tap in a named process without a formula or cask output",
			project:   picks(withoutTap(tool()), "go-tool"),
			processes: processes(goTool(), named("mac-app", workflow("prepare", prepare...), workflow("publish", publish...))),
			wantWhat:  processesToml + ": go-tool.publish holds tap, and tool has no formula or cask for it to push",
			wantFix:   "name another process in " + source + ", as mac-app; or take tap out of go-tool.publish, though other projects may take go-tool too; or give tool an [output.formula] or [output.cask]",
		},
		{
			name:     "a formula output no workflow taps",
			project:  own(tool(), workflow("prepare", prepare...), workflow("publish", "github-release")),
			wantWhat: source + " ships a formula, and no workflow of its own [workflows] holds tap to push it",
			wantFix:  "add tap to the workflow that publishes, after github-release, or take [output.formula] out",
		},
		{
			name:      "a cask output no workflow of a named process taps",
			project:   picks(viewer(), "app-only"),
			processes: processes(named("app-only", workflow("prepare", prepare...), workflow("publish", "github-release")), goTool(), named("mac-app", workflow("prepare", prepare...), workflow("publish", publish...))),
			wantWhat:  source + " ships a cask, and no workflow of process app-only in " + processesToml + " holds tap to push it",
			wantFix:   "name another process in " + source + ", as go-tool or mac-app; or add tap to the workflow that publishes, after github-release, though other projects may take app-only too; or take [output.cask] out",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := process.Resolve(tt.project, tt.processes)

			if err == nil {
				t.Fatalf("Resolve() = %+v, want it refused", got)
			}
			refused(t, err, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestResolve_AWorkflowThatDoesntBuildIsCheckedForOrderAlone(t *testing.T) {
	t.Parallel()
	t.Run("what its blocks need isn't asked", func(t *testing.T) {
		t.Parallel()
		// Neither resign nor publish builds, so neither holds what its blocks
		// need: each works on what's built or kept, as a block run alone does.
		p := own(viewer(),
			workflow("prepare", prepare...),
			workflow("resign", "sign", "verify"),
			workflow("publish", "keep", "github-release", "tap"),
		)

		got, err := process.Resolve(p, config.Processes{})

		if err != nil || len(got.Workflows) != 3 {
			t.Errorf("Resolve() = %+v, %v, want its three workflows", got, err)
		}
	})
	t.Run("its order is", func(t *testing.T) {
		t.Parallel()
		p := own(viewer(), workflow("prepare", prepare...), workflow("resign", "verify", "sign"))

		_, err := process.Resolve(p, config.Processes{})

		refused(t, err, source+": workflows.resign runs verify before sign",
			"run a Developer ID project's blocks in their order, any left out: build, sign, notarise, staple, verify, package, sum, keep, github-release, tap")
	})
}

func TestBuildWorkflow_IsTheOneThatBuildsAndKeeps(t *testing.T) {
	t.Parallel()
	p := own(tool(),
		workflow("check", "build", "sign", "verify"),
		workflow("release", prepare...),
		workflow("publish", publish...),
	)
	proc, err := process.Resolve(p, config.Processes{})
	if err != nil {
		t.Fatal(err)
	}

	got, ok := proc.BuildWorkflow()

	if want := flow("release", prepare...); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("BuildWorkflow() = %+v, %v, want %+v", got, ok, want)
	}
}

func TestBuilding_AreTheWorkflowsThatBuildAndKeepInTurn(t *testing.T) {
	t.Parallel()
	ship := []string{"notarise", "staple", "verify", "package", "sum", "keep"}
	tests := []struct {
		name      string
		workflows []config.Workflow
		want      []process.Workflow
	}{
		{
			name:      "the one that builds and keeps",
			workflows: []config.Workflow{workflow("check", "build", "sign", "verify"), workflow("prepare", prepare...)},
			want:      []process.Workflow{flow("prepare", prepare...)},
		},
		{
			name:      "one that builds, then one that keeps",
			workflows: []config.Workflow{workflow("make", "build", "sign"), workflow("ship", ship...)},
			want:      []process.Workflow{flow("make", "build", "sign"), flow("ship", ship...)},
		},
		{
			name:      "a run past a workflow that builds and stops",
			workflows: []config.Workflow{workflow("check", "build", "sign", "verify"), workflow("make", "build", "sign"), workflow("ship", ship...)},
			want:      []process.Workflow{flow("make", "build", "sign"), flow("ship", ship...)},
		},
		{
			name:      "none where nothing keeps",
			workflows: []config.Workflow{workflow("check", "build", "sign", "verify")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			proc, err := process.Resolve(withoutTap(own(tool(), tt.workflows...)), config.Processes{})
			if err != nil {
				t.Fatal(err)
			}

			if got := proc.Building(config.RouteDeveloperID); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Building() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCheck_HoldsAWorkflowToTheOrderRulesOfAnotherConfig(t *testing.T) {
	t.Parallel()
	lean := []string{"build", "sign", "notarise", "verify", "package", "sum", "keep"}
	proc, err := process.Resolve(own(tool(), workflow("prepare", lean...), workflow("publish", publish...)), config.Processes{})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := proc.BuildWorkflow()

	if err := proc.Check(w, tool()); err != nil {
		t.Errorf("Check() of the build workflow against the config it was resolved for = %v, want it passed", err)
	}
	err = proc.Check(w, viewer())

	refused(t, err, source+": workflows.prepare builds, so verify needs staple before it, as viewer ships an app", "add staple to workflows.prepare, before verify")
}

func TestCheck_HoldsAPublishingWorkflowToTheOutputsOfAnotherConfig(t *testing.T) {
	t.Parallel()
	proc, err := process.Resolve(own(tool(), workflow("prepare", prepare...), workflow("publish", publish...)), config.Processes{})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := proc.Find("publish")

	if err := proc.Check(w, tool()); err != nil {
		t.Errorf("Check() of publish against the config it was resolved for = %v, want it passed", err)
	}
	err = proc.Check(w, withoutTap(tool()))

	refused(t, err, source+": workflows.publish holds tap, and tool has no formula or cask for it to push",
		"give tool an [output.formula] or [output.cask], or take tap out of workflows.publish")
}

func TestBuildWorkflow_NoneWhereNoWorkflowBuildsAndKeeps(t *testing.T) {
	t.Parallel()
	proc, err := process.Resolve(withoutTap(own(tool(), workflow("check", "build", "sign", "verify"))), config.Processes{})
	if err != nil {
		t.Fatal(err)
	}

	got, ok := proc.BuildWorkflow()

	if ok {
		t.Errorf("BuildWorkflow() = %+v, true, want none", got)
	}
}

// refused checks err is a config error saying what, then fix.
func refused(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok || failure.ExitCode(err) != 3 {
		t.Fatalf("Resolve() error = %v, want a config error, exit 3", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("Resolve() refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}

func loadProject(t *testing.T, path string) config.Project {
	t.Helper()
	p, err := config.LoadProject(path, readFile(t, path))
	if err != nil {
		t.Fatalf("LoadProject(%s) error = %v", path, err)
	}
	return p
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// tool is a go binary for both Macs, shipped as a formula.
func tool() config.Project {
	return config.Project{
		Schema: 2, Source: source, Name: "tool", Tag: "v{version}",
		Binary:  &config.Binary{Kind: config.BinaryKindGo, Targets: []config.Target{{OS: "darwin", Arch: "arm64"}, {OS: "darwin", Arch: "amd64"}}},
		Package: &config.Package{Name: "tool_{version}_{os}_{arch}.tar.gz"},
		Outputs: config.Outputs{Formula: &config.TapOutput{Kind: config.TapKindFormula, Token: "tool"}},
	}
}

// viewer is a Mac app, shipped as a cask.
func viewer() config.Project {
	return config.Project{
		Schema: 2, Source: source, Name: "viewer", Tag: "v{version}",
		Apps:    []config.App{{Path: "Viewer.app", Identifier: "com.example.viewer"}},
		Package: &config.Package{Name: "Viewer-{version}.zip"},
		Outputs: config.Outputs{Cask: &config.TapOutput{Kind: config.TapKindCask, Token: "viewer"}},
	}
}

// mobile is an iOS app, sent to TestFlight.
func mobile() config.Project {
	return config.Project{
		Schema: 2, Source: source, Name: "mobile", Tag: "v{version}",
		Xcode:   &config.Xcode{Project: "Mobile.xcodeproj", Scheme: "Mobile", Platform: config.PlatformIOS},
		Outputs: config.Outputs{TestFlight: &config.TestFlight{}},
	}
}

// own is p writing workflows of its own.
func own(p config.Project, workflows ...config.Workflow) config.Project {
	p.Workflows = workflows
	return p
}

// picks is p naming the process name.
func picks(p config.Project, name string) config.Project {
	p.Process = name
	return p
}

// withoutTap is p shipping no formula or cask.
func withoutTap(p config.Project) config.Project {
	p.Outputs.Formula, p.Outputs.Cask = nil, nil
	return p
}

// goTool is processes.toml's go-tool: built and kept before the tag,
// released and tapped after it.
func goTool() config.Process {
	return named("go-tool", workflow("prepare", prepare...), workflow("publish", publish...))
}

func named(name string, workflows ...config.Workflow) config.Process {
	return config.Process{Name: name, Workflows: workflows}
}

// processes is processes.toml holding named.
func processes(named ...config.Process) config.Processes {
	return config.Processes{Path: processesToml, Found: true, Named: named}
}

func workflow(name string, blocks ...string) config.Workflow {
	w := config.Workflow{Name: name}
	for _, b := range blocks {
		w.Blocks = append(w.Blocks, config.Block(b))
	}
	return w
}

// flow is the resolved workflow of workflow's.
func flow(name string, blocks ...string) process.Workflow {
	return process.Workflow(workflow(name, blocks...))
}

func workflowsOf(workflows []config.Workflow) []process.Workflow {
	out := make([]process.Workflow, len(workflows))
	for i, w := range workflows {
		out[i] = process.Workflow(w)
	}
	return out
}
