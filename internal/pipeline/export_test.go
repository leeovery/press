package pipeline

import (
	"context"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/job"
)

// Tables are the commands over a test's block and check tables.
type Tables struct{ t tables }

// WithTables is the commands over steps and checks.
func WithTables(steps func(rebuild job.StepFunc) []Step, checks func(Scope) []CheckItem) Tables {
	return Tables{tables{steps: steps, checks: checks}}
}

func (t Tables) Check(ctx context.Context, j *job.Job) error { return t.t.check(ctx, j) }

func (t Tables) Run(ctx context.Context, j *job.Job, name string) error { return t.t.run(ctx, j, name) }

func (t Tables) Alone(ctx context.Context, j *job.Job, b config.Block) error {
	return t.t.alone(ctx, j, b)
}

// Rebuild is rebuild, which a publishing block is handed to build the tag
// again.
func (t Tables) Rebuild(ctx context.Context, j *job.Job) error { return t.t.rebuild(ctx, j) }

// Publishable is publishable, which readies a job to run a publishing block
// alone.
var Publishable = publishable

// InTree is inTree, for the worktree a build runs in.
var InTree = inTree

// Include is include, which copies the worktree's includes into it.
var Include = include
