package pipeline

import (
	"context"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/job"
)

// Tables are the verbs over a test's step and check tables.
type Tables struct{ t tables }

// WithTables is the verbs over plan and checks.
func WithTables(plan func(config.Project) []Step, checks func(config.Project) []CheckItem) Tables {
	return Tables{tables{plan: plan, checks: checks}}
}

func (t Tables) Check(ctx context.Context, j *job.Job) error   { return t.t.check(ctx, j) }
func (t Tables) Prepare(ctx context.Context, j *job.Job) error { return t.t.prepare(ctx, j) }

func (t Tables) Alone(ctx context.Context, j *job.Job, verb Verb) error {
	return t.t.alone(ctx, j, verb)
}

// Rebuild is rebuild, which upload hands the upload step to build the tag
// again.
func (t Tables) Rebuild(ctx context.Context, j *job.Job) error { return t.t.rebuild(ctx, j) }

// Uploadable is uploadable, which readies a job to upload.
var Uploadable = uploadable

// InTree is inTree, for the worktree a build runs in.
var InTree = inTree

// Include is include, which copies the worktree's includes into it.
var Include = include
