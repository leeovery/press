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
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/tap"
	"github.com/leeovery/press/internal/taprepo"
	"github.com/leeovery/press/internal/version"
)

// standInVersion is the version press check renders a template with where
// it's given none.
const standInVersion = "0.0.0"

// standInSum is the sum press check fills each sum's placeholder with, as
// nothing is built to sum.
const standInSum = "0000000000000000000000000000000000000000000000000000000000000000"

// CheckTap is the check item that the tap can be told: the template, read
// from the commit to build, fills, or, for schema 1, the tap's own file is
// patched; and the tap answers git, which reads and changes nothing, so no
// clone is made. A pre-release, which the tap isn't told of, asks none of
// it.
func CheckTap(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	out := j.Project.Outputs.Tap()
	if out == nil {
		return nil, nil
	}
	if version.Prerelease(j.Version) {
		return []job.Finding{{Label: "tap", Text: "not told of " + j.Version + ", a pre-release"}}, nil
	}
	to, err := accountTap(j, *out)
	if err != nil {
		return nil, err
	}
	if err := tap.CheckToken(*out); err != nil {
		return nil, err
	}
	f := tapFile{out: *out, path: to.File(out.Kind, out.Token), commit: cmp.Or(j.Commit, "HEAD")}
	if out.Template != "" {
		values, err := valuesOf(j.Project, cmp.Or(j.Version, standInVersion), func(string) (string, error) { return standInSum, nil })
		if err != nil {
			return nil, err
		}
		if _, err := f.render(ctx, j, values); err != nil {
			return nil, err
		}
	}
	if _, err := taprepo.Reach(ctx, j.Runner, to); err != nil {
		return nil, err
	}
	return []job.Finding{{Label: "tap", Text: to.Shown() + ", " + f.does()}}, nil
}

// accountTap is the account's tap, which a project shipping out needs.
func accountTap(j *job.Job, out config.TapOutput) (config.Tap, error) {
	if j.Account.Tap == nil {
		return config.Tap{}, &failure.Error{
			Kind: failure.KindConfig,
			What: j.Account.Path + " has no [tap] saying which Homebrew tap to push to, and .press.toml ships a " + string(out.Kind),
			Fix:  `add [tap] to it, with url = "git@github.com:owner/homebrew-tap.git"`,
		}
	}
	return *j.Account.Tap, nil
}

// tapFile is the file a tap is to hold for a project's output, at path in
// the tap: its template, read from commit, rendered; or, where it has none,
// as schema 1 has none, the file the tap holds, patched.
type tapFile struct {
	out    config.TapOutput
	path   string
	commit string
}

// does says how the file is made, as press check says it.
func (f tapFile) does() string {
	if f.out.Template == "" {
		return "patches " + f.path
	}
	return f.path + " from " + f.out.Template
}

// render is the template, read from the commit, filled with values.
func (f tapFile) render(ctx context.Context, j *job.Job, values tap.Values) (string, error) {
	text, found, err := j.Repo.Show(ctx, f.commit, f.out.Template)
	if err != nil {
		return "", err
	}
	if !found {
		return "", failure.Fail(
			fmt.Sprintf("%s has no %s, the template of the %s press pushes to the tap", gitrepo.Short(f.commit), f.out.Template, f.out.Kind),
			fmt.Sprintf("commit the tap's %s there, with placeholders (%s)", f.path, failure.Doc("homebrew.md")),
		)
	}
	rendered, err := tap.Render(f.out, text, values)
	if err != nil {
		return "", prefixed(f.out.Template+" doesn't fill", err)
	}
	return rendered, nil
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

// prefixed is err said after where, its fix kept: a tap file's refusal, said
// of the file.
func prefixed(where string, err error) error {
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		return fmt.Errorf("%s: %w", where, err)
	}
	return &failure.Error{Kind: e.Kind, What: where + ": " + e.What, Fix: e.Fix, Err: err}
}
