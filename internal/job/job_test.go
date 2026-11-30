package job_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/process"
)

func TestTagRelease_TheTagsOwnBookkeeping(t *testing.T) {
	t.Parallel()
	listed := []config.Bookkeeping{{Path: "CHANGELOG.md"}}
	tests := []struct {
		name string
		// commit is the job's: the tag's, whose config it has, or "" where it
		// has the checkout's, as the tag holds no .press.toml.
		commit string
		want   []config.Bookkeeping
	}{
		{name: "the tag's config", commit: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", want: listed},
		{name: "the checkout's config, the tag holding none", commit: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			j := &job.Job{Project: config.Project{Bookkeeping: listed}, Version: "1.2.3", Tag: "v1.2.3", Commit: tt.commit}

			r := j.TagRelease()

			if r.Tag != "v1.2.3" || r.Version != "1.2.3" || !slices.Equal(r.Bookkeeping, tt.want) {
				t.Errorf("TagRelease() with %s = %+v, want v1.2.3, 1.2.3 and the bookkeeping %+v", tt.name, r, tt.want)
			}
		})
	}
}

func TestSaid_IsTheCommandRunGivenItsArguments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		command string
		args    []string
		want    string
	}{
		{command: "run publish", args: []string{"1.2.3"}, want: "press run publish 1.2.3"},
		{command: "tap", args: []string{"1.2.3"}, want: "press tap 1.2.3"},
		{command: "build", args: []string{"1.2.3", "v1.2.3"}, want: "press build 1.2.3 v1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			j := &job.Job{Command: tt.command}

			if got := j.Said(tt.args...); got != tt.want {
				t.Errorf("Said(%q) of press %s = %q, want %q", tt.args, tt.command, got, tt.want)
			}
		})
	}
}

func TestBuilds_IsTheWorkflowsThatBuildElseTheRoutesBlocksAlone(t *testing.T) {
	t.Parallel()
	app := config.Project{Schema: 2, Xcode: &config.Xcode{Project: "Ferry.xcodeproj", Scheme: "Ferry"}}
	tool := config.Project{Schema: 2, Binary: &config.Binary{Kind: config.BinaryKindGo}}
	release := flow("release", config.BlockBuild, config.BlockSign, config.BlockKeep)
	building := flow("make", config.BlockBuild, config.BlockSign)
	ship := flow("ship", config.BlockNotarise, config.BlockVerify, config.BlockPackage, config.BlockSum, config.BlockKeep)
	tests := []struct {
		name    string
		project config.Project
		process process.Process
		want    string
	}{
		{name: "a process", project: tool, process: process.Process{Workflows: []process.Workflow{release}}, want: "press run release 1.2.3 v1.2.3"},
		{
			name: "a process that builds in two workflows", project: tool, process: process.Process{Workflows: []process.Workflow{building, ship}},
			want: "press run make 1.2.3 v1.2.3, then press run ship 1.2.3,",
		},
		{
			name: "a process whose workflows don't keep", project: tool, process: process.Process{Workflows: []process.Workflow{building}},
			want: "press build 1.2.3 v1.2.3, then each block on to press keep,",
		},
		{name: "an App Store project with none", project: app, want: "press archive 1.2.3 v1.2.3, then press keep,"},
		{name: "a Developer ID project with none", project: tool, want: "press build 1.2.3 v1.2.3, then each block on to press keep,"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			j := &job.Job{Project: tt.project, Process: tt.process}

			if got := j.Builds("1.2.3", "v1.2.3"); got != tt.want {
				t.Errorf("Builds(1.2.3, v1.2.3) of %s = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

// flow is the workflow name of blocks.
func flow(name string, blocks ...config.Block) process.Workflow {
	return process.Workflow{Name: name, Blocks: blocks}
}

func TestBuildWorkflow_IsTheProcesssWhereTheTagsConfigTakesIt(t *testing.T) {
	t.Parallel()
	tool := config.Project{Name: "kit", Schema: 2, Binary: &config.Binary{Kind: config.BinaryKindGo}}
	prepare := flow("prepare", config.BlockBuild, config.BlockSign, config.BlockNotarise, config.BlockVerify, config.BlockPackage, config.BlockSum, config.BlockKeep)
	proc := process.Process{Source: "/Users/someone/.config/press/processes.toml", Name: "go-tool", Workflows: []process.Workflow{prepare, flow("publish", config.BlockGitHubRelease)}}
	j := &job.Job{Project: tool, Process: proc, Version: "1.2.3", Tag: "v1.2.3", Command: "github-release"}

	if w, err := j.BuildWorkflow(); err != nil || w.Name != "prepare" {
		t.Errorf("BuildWorkflow() of a process = %+v, %v, want its prepare workflow", w, err)
	}
}

func TestBuildWorkflow_RefusedSayingHowToBuildByHand(t *testing.T) {
	t.Parallel()
	tool := config.Project{Name: "kit", Schema: 2, Binary: &config.Binary{Kind: config.BinaryKindGo}}
	app := tool
	app.Apps = []config.App{{Path: "Kit.app"}}
	// HEAD's process ships no app, so its prepare staples nothing.
	prepare := flow("prepare", config.BlockBuild, config.BlockSign, config.BlockNotarise, config.BlockVerify, config.BlockPackage, config.BlockSum, config.BlockKeep)
	goTool := process.Process{Source: "/Users/someone/.config/press/processes.toml", Name: "go-tool", Workflows: []process.Workflow{prepare, flow("publish", config.BlockGitHubRelease)}}
	byHand := "press build 1.2.3 v1.2.3, then each block on to press keep, builds the tag; then press github-release 1.2.3 publishes it"
	tests := []struct {
		name     string
		project  config.Project
		process  process.Process
		wantWhat string
	}{
		{
			name: "no process", project: tool,
			wantWhat: "kit's .press.toml at HEAD has no process with a workflow that builds and keeps, so press can't build v1.2.3 again",
		},
		{
			name: "a schema 1 checkout", project: tool, process: process.Process{Schema: 1},
			wantWhat: "kit's .press.toml at HEAD is schema 1, which has no process, so press can't build v1.2.3 again",
		},
		{
			name: "a tag's config that asks more of the build workflow", project: app, process: goTool,
			wantWhat: "press can't build v1.2.3 again with HEAD's build workflow, prepare, as v1.2.3's .press.toml asks more of it: " +
				"/Users/someone/.config/press/processes.toml: go-tool.prepare builds, so verify needs staple before it, as kit ships an app",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			j := &job.Job{Project: tt.project, Process: tt.process, Version: "1.2.3", Tag: "v1.2.3", Command: "github-release"}

			_, err := j.BuildWorkflow()

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.What != tt.wantWhat || e.Fix != byHand {
				t.Errorf("BuildWorkflow() = %v, want %q, fix %q", err, tt.wantWhat, byHand)
			}
		})
	}
}

func TestFindingLines_PressChecksColumnsWrappedWithinTheWidth(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		finding job.Finding
		width   int
		want    []string
	}{
		{
			name: "one line, as press check says it", finding: job.Finding{Label: "signing keychain", Text: "opens, first on the search list"},
			want: []string{"  signing keychain  opens, first on the search list"},
		},
		{
			name: "unwrapped however long", finding: job.Finding{Label: "tag", Text: strings.Repeat("v1.2.3 ", 12)},
			want: []string{"  tag               " + strings.Repeat("v1.2.3 ", 12)},
		},
		{
			name: "wrapped under its text", finding: job.Finding{Label: "account.toml", Text: "schema 2: team A1B2C3D4E5, App Store Connect key ABC123DEFG, tap git@github.com:acme/homebrew-tap.git"},
			width: 80,
			want: []string{
				"  account.toml      schema 2: team A1B2C3D4E5, App Store Connect key ABC123DEFG,",
				"                    tap git@github.com:acme/homebrew-tap.git",
			},
		},
		{name: "a label alone", finding: job.Finding{Label: "  go-tool"}, width: 80, want: []string{"    go-tool"}},
		{name: "text alone, under the one before", finding: job.Finding{Text: "fix: commit it"}, width: 80, want: []string{"                    fix: commit it"}},
		{name: "a 16-rune label", finding: job.Finding{Label: "signing keychain", Text: "its text"}, want: []string{"  signing keychain  its text"}},
		{name: "a 17-rune label, a 15-rune workflow's", finding: job.Finding{Label: "  publish-release", Text: "its text"}, want: []string{"    publish-release its text"}},
		{name: "an 18-rune label", finding: job.Finding{Label: "an eighteen-rune-x", Text: "its text"}, want: []string{"  an eighteen-rune-x  its text"}},
		{name: "a label past the column", finding: job.Finding{Label: "a label over eighteen", Text: "its text"}, width: 80, want: []string{"  a label over eighteen  its text"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.finding.Lines(tt.width); !slices.Equal(got, tt.want) {
				t.Errorf("%+v.Lines(%d) = %q, want %q", tt.finding, tt.width, got, tt.want)
			}
		})
	}
}
