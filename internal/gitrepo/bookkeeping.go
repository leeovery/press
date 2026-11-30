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
// with all it holds; a path with a line pattern only on the lines it
// matches, and only to r's version.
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
// tag, changes beyond its version line, or "" where it changes only that,
// and to r's version.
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
	case !line.Holds(after, r.Version):
		return fmt.Sprintf("changes %s, but its version line doesn't read %s", b.Path, line.Fill(r.Version)), nil
	case line.Blank(before) != line.Blank(after):
		return "changes " + b.Path + " beyond its version line", nil
	}
	return "", nil
}

// versionLineAloneInCheckout reports whether b's file in the checkout is
// HEAD's but for the version on the lines b's pattern matches: both there,
// and the same with the version blanked, or neither there.
func (g *Repo) versionLineAloneInCheckout(ctx context.Context, b config.Bookkeeping) (bool, error) {
	committed, inHead, err := g.Show(ctx, "HEAD", b.Path)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(filepath.Join(g.Root, filepath.FromSlash(b.Path)))
	if errors.Is(err, fs.ErrNotExist) {
		return !inHead, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the checkout: %w", err)
	}
	line := version.Line(b.Line)
	return inHead && line.Blank(committed) == line.Blank(string(data)), nil
}
