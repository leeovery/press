package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/version"
)

// Release is a release as Beyond reads its tag: the tag, the release's
// version, and the bookkeeping the tag's config lets it change since the
// build.
type Release struct {
	Tag         string
	Version     string
	Bookkeeping []config.Bookkeeping
}

// Beyond says what r's tag changes since commit, the commit built, beyond
// r's bookkeeping, or "" where it changes nothing more: then what was built
// from commit is r's release. A path listed whole may change whole, a folder
// with all it holds. A path with a line pattern fits where commit's file
// has a line it matches, and the tag's is commit's with the version on each
// such line set to r's, byte for byte.
func (g *Repo) Beyond(ctx context.Context, commit string, r Release) (why string, err error) {
	var whole []string
	for _, b := range r.Bookkeeping {
		if b.Line == "" {
			whole = append(whole, b.Path)
		}
	}
	changed, err := g.ChangedBeyond(ctx, commit, r.Tag, whole)
	if err != nil {
		return "", err
	}
	var others []string
	var versioned []config.Bookkeeping
	for _, path := range changed {
		if b, listed := lineOf(r.Bookkeeping, path); listed {
			versioned = append(versioned, b)
		} else {
			others = append(others, path)
		}
	}
	if len(others) > 0 {
		return "changes more than its bookkeeping:\n" + strings.Join(others, "\n"), nil
	}
	for _, b := range versioned {
		if why, err := g.versionLineAlone(ctx, commit, r, b); why != "" || err != nil {
			return why, err
		}
	}
	return "", nil
}

// lineOf is the entry of bookkeeping that lists path with a line pattern,
// and whether there's one.
func lineOf(bookkeeping []config.Bookkeeping, path string) (config.Bookkeeping, bool) {
	i := slices.IndexFunc(bookkeeping, func(b config.Bookkeeping) bool { return b.Line != "" && b.Path == path })
	if i < 0 {
		return config.Bookkeeping{}, false
	}
	return bookkeeping[i], true
}

// versionLineAlone says how b's file, which differs between commit and r's
// tag, changes beyond setting its version lines to r's version, or "" where
// it changes only that.
func (g *Repo) versionLineAlone(ctx context.Context, commit string, r Release, b config.Bookkeeping) (string, error) {
	before, inCommit, err := g.Show(ctx, commit, b.Path)
	if err != nil {
		return "", err
	}
	after, inTag, err := g.Show(ctx, r.Tag, b.Path)
	if err != nil {
		return "", err
	}
	line := version.Line(b.Line)
	switch {
	case !inCommit:
		return "adds " + b.Path, nil
	case !inTag:
		return "removes " + b.Path, nil
	case line.Count(before) == 0:
		return fmt.Sprintf("changes %s, which at the commit built holds no version where its line matches %s (a version, as 1.2.3)", b.Path, b.Line), nil
	}
	if want := line.WithVersion(before, r.Version); want != after {
		return fmt.Sprintf("changes %s beyond setting its version lines to %s: %s", b.Path, r.Version, firstDifference(want, after)), nil
	}
	return "", nil
}

// firstDifference says where got first differs from want, line by line, each
// line shown whole, its ending too.
func firstDifference(want, got string) string {
	w, g := lines(want), lines(got)
	i := 0
	for i < len(w) && i < len(g) && w[i] == g[i] {
		i++
	}
	switch {
	case i == len(w):
		return fmt.Sprintf("its line %d reads %q, where press expected the file to end", i+1, g[i])
	case i == len(g):
		return fmt.Sprintf("it ends before line %d, where press expected %q", i+1, w[i])
	}
	return fmt.Sprintf("its line %d reads %q, where press expected %q", i+1, g[i], w[i])
}

// lines are text's lines, each with its ending.
func lines(text string) []string {
	split := strings.SplitAfter(text, "\n")
	if split[len(split)-1] == "" {
		split = split[:len(split)-1]
	}
	return split
}

// Change is how a file the bookkeeping lists with a line pattern keeps the
// checkout from being clean: why, and what undoes it.
type Change struct {
	Why  string
	Undo string
}

// versionLineAloneInCheckout says how b's file in the checkout differs from
// HEAD's beyond the version on the lines b's pattern matches, none where it
// doesn't: both there and the same with the version blanked, neither there,
// or there alone and ignored. A tag holds an ignored file only where it's
// added by force, which Beyond reads as added.
func (g *Repo) versionLineAloneInCheckout(ctx context.Context, b config.Bookkeeping) (Change, error) {
	committed, inHead, err := g.Show(ctx, "HEAD", b.Path)
	if err != nil {
		return Change{}, err
	}
	text, inCheckout, err := g.readCheckout(b)
	if err != nil {
		return Change{}, err
	}
	const undo = "undo or commit that change"
	line := version.Line(b.Line)
	switch {
	case inHead && inCheckout && line.Blank(committed) == line.Blank(text):
		return Change{}, nil
	case inHead && inCheckout && line.Count(text) < line.Count(committed):
		return Change{Why: lineAlone(b, "it holds fewer versions than HEAD's"), Undo: undo}, nil
	case inHead && inCheckout:
		return Change{Why: lineAlone(b, "more of it changed"), Undo: undo}, nil
	case inHead:
		return Change{Why: lineAlone(b, "it's gone"), Undo: undo}, nil
	case !inCheckout:
		return Change{}, nil
	}
	ignored, err := g.Ignored(ctx, b.Path)
	if err != nil || ignored {
		return Change{}, err
	}
	return Change{Why: lineAlone(b, "it's new"), Undo: "remove or commit it, or have git ignore it"}, nil
}

// lineAlone says b's file may change on its version line alone, and how it
// changed otherwise.
func lineAlone(b config.Bookkeeping, how string) string {
	return fmt.Sprintf("bookkeeping lets %s change on its version line alone, and %s", b.Path, how)
}

// readCheckout is the text of b's file in the checkout, and whether it's
// there. A folder there is refused: a line is a file's.
func (g *Repo) readCheckout(b config.Bookkeeping) (string, bool, error) {
	path := filepath.Join(g.Root, filepath.FromSlash(b.Path))
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, nil
	case err == nil:
		return string(data), true, nil
	}
	if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
		return "", false, &failure.Error{
			Kind: failure.KindConfig,
			What: "bookkeeping's entry for " + b.Path + " names a folder in the checkout, and a line is a file's",
			Fix:  "name the file the line is in, or list the folder whole",
		}
	}
	return "", false, fmt.Errorf("read the checkout: %w", err)
}
