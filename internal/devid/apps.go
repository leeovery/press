package devid

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/bundle"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gobuild"
	"github.com/leeovery/press/internal/job"
)

// buildApp runs app's build commands, writing it among the apps, or the
// embedded apps, which it then hands to embed.
func buildApp(ctx context.Context, j *job.Job, app config.App, embed EmbedFunc) error {
	dir := j.Work.Apps
	if app.Embed != "" {
		dir = j.Work.Embedded
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("make the folder %s is built in: %w", app.Path, err)
	}
	out := filepath.Join(dir, app.Path)
	values := templates(j, out)
	for _, command := range app.Build {
		why := fmt.Sprintf("%s's build failed, at `%s`", app.Path, command)
		if err := runBuild(ctx, j, config.FillShell(command, values), gobuild.Cleared(), why); err != nil {
			return err
		}
	}
	if err := emptyTemp(j); err != nil {
		return err
	}
	if err := checkApp(ctx, j, app, out); err != nil {
		return err
	}
	if app.Embed == "" {
		j.Log.Sayf("Built %s", app.Path)
		return nil
	}
	if err := embed(ctx, j, app, out); err != nil {
		return err
	}
	j.Log.Sayf("Built %s, signed, into %s", app.Path, app.Embed)
	return nil
}

// checkApp refuses the app built at out where its build left none, or it
// isn't app at the version built.
func checkApp(ctx context.Context, j *job.Job, app config.App, out string) error {
	if !bundle.IsBundle(out) {
		return failure.Fail(
			fmt.Sprintf("%s's build left no app at %s", app.Path, out),
			"the build writes the app at {out}, or as "+app.Path+" in {dir}",
		)
	}
	if err := bundle.CheckVersion(ctx, j.Runner, out, j.Version); err != nil {
		return err
	}
	return bundle.CheckIdentifier(ctx, j.Runner, out, app.Identifier)
}
