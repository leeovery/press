// Package devid is the Developer ID steps: building each app and binary,
// signing, notarising, stapling and verifying them, packaging, summing and
// keeping the release.
package devid

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/runner"
)

// EmbedFunc signs the app built at built, which ships inside the binaries,
// and zips it into the tree.
type EmbedFunc func(ctx context.Context, j *job.Job, app config.App, built string) error

// Build builds each app, then each binary, in the worktree, of j.Commit,
// handing each embedded app to embed, so it's in the tree before the
// binaries build. Each is checked as it's built: an app's version and
// identifier, a binary's build; then the binaries' version, as checkBuilt
// checks it.
func Build(ctx context.Context, j *job.Job, embed EmbedFunc) error {
	p := j.Project
	j.Log.Sayf("Building %s %s from %s", p.Name, j.Version, j.Commit)
	for _, app := range p.Apps {
		if err := buildApp(ctx, j, app, embed); err != nil {
			return err
		}
	}
	if p.Binary == nil {
		return nil
	}
	var builds []built
	for _, t := range p.Binary.Targets {
		b, err := buildBinary(ctx, j, t)
		if err != nil {
			return err
		}
		builds = append(builds, b)
	}
	return checkBuilt(ctx, j, builds)
}

// templates are the values a build command writing out fills its templates
// with.
func templates(j *job.Job, out string) map[string]string {
	return map[string]string{
		"version": j.Version,
		"out":     out,
		"dir":     filepath.Dir(out),
		"temp":    j.Work.Temp,
		"team":    j.Account.Team,
	}
}

// runBuild runs the build command, its templates filled, in the worktree
// with env, its output streamed to the log, failing with why.
func runBuild(ctx context.Context, j *job.Job, command string, env []string, why string) error {
	c := runner.Command{Name: "sh", Args: []string{"-c", command}, Dir: j.Work.Tree, Env: env, Stream: true}
	_, err := runner.Must(ctx, j.Runner, c, why)
	return err
}

// emptyTemp empties the work folder's {temp}, which each build has to
// itself.
func emptyTemp(j *job.Job) error {
	if err := os.RemoveAll(j.Work.Temp); err != nil {
		return fmt.Errorf("empty the build's temporary folder: %w", err)
	}
	if err := os.MkdirAll(j.Work.Temp, 0o700); err != nil {
		return fmt.Errorf("empty the build's temporary folder: %w", err)
	}
	return nil
}
