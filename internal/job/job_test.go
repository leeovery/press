package job_test

import (
	"errors"
	"slices"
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

func TestBuilds_IsTheBuildWorkflowElseTheRoutesBlocksAlone(t *testing.T) {
	t.Parallel()
	app := config.Project{Schema: 2, Xcode: &config.Xcode{Project: "Ferry.xcodeproj", Scheme: "Ferry"}}
	tool := config.Project{Schema: 2, Binary: &config.Binary{Kind: config.BinaryKindGo}}
	prepare := process.Workflow{Name: "release", Blocks: []config.Block{config.BlockBuild, config.BlockSign, config.BlockKeep}}
	tests := []struct {
		name    string
		project config.Project
		process process.Process
		want    string
	}{
		{name: "a process", project: tool, process: process.Process{Workflows: []process.Workflow{prepare}}, want: "press run release 1.2.3 v1.2.3"},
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

func TestBuildWorkflow_IsTheProcesssElseRefusedSayingHowToBuildByHand(t *testing.T) {
	t.Parallel()
	tool := config.Project{Name: "kit", Schema: 2, Binary: &config.Binary{Kind: config.BinaryKindGo}}
	prepare := process.Workflow{Name: "prepare", Blocks: []config.Block{config.BlockBuild, config.BlockSign, config.BlockKeep}}
	publish := process.Workflow{Name: "publish", Blocks: []config.Block{config.BlockGitHubRelease}}

	j := &job.Job{Project: tool, Process: process.Process{Workflows: []process.Workflow{prepare, publish}}, Version: "1.2.3", Tag: "v1.2.3", Command: "github-release"}
	if w, err := j.BuildWorkflow(); err != nil || w.Name != "prepare" {
		t.Errorf("BuildWorkflow() of a process = %+v, %v, want its prepare workflow", w, err)
	}

	j.Process = process.Process{}
	_, err := j.BuildWorkflow()

	e, ok := errors.AsType[*failure.Error](err)
	wantWhat := "kit's .press.toml at HEAD has no process with a workflow that builds and keeps, so press can't build v1.2.3 again"
	wantFix := "press build 1.2.3 v1.2.3, then each block on to press keep, builds the tag; then press github-release 1.2.3 publishes it"
	if !ok || e.What != wantWhat || e.Fix != wantFix {
		t.Errorf("BuildWorkflow() with no process = %v, want %q, fix %q", err, wantWhat, wantFix)
	}
}
