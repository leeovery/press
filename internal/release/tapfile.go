package release

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/github"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/tap"
)

// standInVersion is the version press check renders a template with where
// it's given none.
const standInVersion = "0.0.0"

// standInSum is the sum press check fills each sum's placeholder with, as
// nothing is built to sum.
const standInSum = "0000000000000000000000000000000000000000000000000000000000000000"

// CheckTap is the check item that the tap can be told, and that its file
// can be made: the template, read from the commit to build, fills; or, for
// schema 1, the tap's own file is of the shape press patches.
func CheckTap(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	out := j.Project.Outputs.Tap()
	if out == nil {
		return nil, nil
	}
	to, err := j.Account.TapFor(*out)
	if err != nil {
		return nil, err
	}
	f := tapFile{out: *out, repo: to.Repo, commit: cmp.Or(j.Commit, "HEAD")}
	values, err := valuesOf(j.Project, cmp.Or(j.Version, standInVersion), func(string) (string, error) { return standInSum, nil })
	if err != nil {
		return nil, err
	}
	if _, err := f.make(ctx, j, values); err != nil {
		return nil, err
	}
	return []job.Finding{{Label: "tap", Text: to.Repo + ", " + f.does()}}, nil
}

// tapFile is the file a tap is to hold for a project's output: its
// template, read from commit, rendered; or, where it has none, as schema 1
// has none, the file repo holds now, patched.
type tapFile struct {
	out    config.TapOutput
	repo   string
	commit string
}

// path is the tap's file the output writes.
func (f tapFile) path() string { return tap.File(f.out.Kind, f.out.Token) }

// does says how the file is made, as press check says it.
func (f tapFile) does() string {
	if f.out.Template == "" {
		return "patches " + f.path()
	}
	return f.out.Template + " fills"
}

// make is the file, filled with values. A token the tap's workflow takes no
// file for is refused before anything is read.
func (f tapFile) make(ctx context.Context, j *job.Job, values tap.Values) (string, error) {
	if err := tap.CheckToken(f.out); err != nil {
		return "", err
	}
	if f.out.Template == "" {
		return f.patch(ctx, j, values)
	}
	return f.render(ctx, j, values)
}

func (f tapFile) render(ctx context.Context, j *job.Job, values tap.Values) (string, error) {
	text, found, err := j.Repo.Show(ctx, f.commit, f.out.Template)
	if err != nil {
		return "", err
	}
	if !found {
		return "", failure.Fail(
			fmt.Sprintf("%s has no %s, the template of the %s press sends the tap", gitrepo.Short(f.commit), f.out.Template, f.out.Kind),
			fmt.Sprintf("commit the tap's %s there, with placeholders (docs/phase-2-plan.md §2.6)", f.path()),
		)
	}
	rendered, err := tap.Render(f.out, text, values)
	if err != nil {
		return "", prefixed(f.out.Template+" doesn't fill", err)
	}
	return rendered, nil
}

func (f tapFile) patch(ctx context.Context, j *job.Job, values tap.Values) (string, error) {
	gh := githubOf(j)
	current, found, err := gh.Contents(ctx, f.repo, f.path())
	if err != nil {
		return "", err
	}
	if !found {
		return "", f.notFound(ctx, gh, j.Project.Name)
	}
	patched, err := tap.Patch(f.out, current, values)
	if err != nil {
		return "", prefixed(f.repo+"'s "+f.path()+" doesn't patch", err)
	}
	return patched, nil
}

// notFound says why the tap's file wasn't found: the tap is there and the
// file isn't, or gh can't read the tap at all, which GitHub says alike; or,
// failing to ask, what gh said.
func (f tapFile) notFound(ctx context.Context, gh github.Client, name string) error {
	readable, err := gh.Readable(ctx, f.repo)
	if err != nil {
		return err
	}
	if !readable {
		return failure.Fail(
			fmt.Sprintf("gh can't read %s, so press can't patch its %s: GitHub answers 404, as it does for a repository gh's token can't see", f.repo, f.path()),
			fmt.Sprintf("give gh a token that can read %s: gh auth status says whose it has", f.repo),
		)
	}
	return failure.Fail(
		fmt.Sprintf("%s has no %s for press to patch", f.repo, f.path()),
		fmt.Sprintf("move %s to schema 2, with the tap's file as its template (docs/phase-2-plan.md §2.4, §2.6)", name),
	)
}

// valuesOf are the values p's release of version fills its tap file with,
// each archive's sum as sum gives it by the archive's name.
func valuesOf(p config.Project, version string, sum func(name string) (string, error)) (tap.Values, error) {
	sums := map[string]string{}
	for _, a := range p.Archives(version) {
		s, err := sum(a.Name)
		if err != nil {
			return tap.Values{}, err
		}
		sums[tap.SumName(a)] = s
	}
	return tap.Values{Version: version, Sums: sums}, nil
}

// keptSum is a sum function of the archives kept in kept.
func keptSum(kept string) func(name string) (string, error) {
	return func(name string) (string, error) { return archive.SHA256(filepath.Join(kept, name)) }
}

// missingSum is what a dry run fills a missing archive's sum with, as the
// Python press did.
const missingSum = "<sha256>"

// orMissing is sum, but giving missingSum for an archive that isn't there.
func orMissing(sum func(name string) (string, error)) func(name string) (string, error) {
	return func(name string) (string, error) {
		s, err := sum(name)
		if errors.Is(err, fs.ErrNotExist) {
			return missingSum, nil
		}
		return s, err
	}
}

// githubOf is gh in j's repository.
func githubOf(j *job.Job) github.Client { return github.Client{R: j.Runner, Dir: j.Repo.Root} }

// prefixed is err said after where, its fix kept: a tap file's refusal, said
// of the file.
func prefixed(where string, err error) error {
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		return fmt.Errorf("%s: %w", where, err)
	}
	return &failure.Error{Kind: e.Kind, What: where + ": " + e.What, Fix: e.Fix, Err: err}
}
