package gitrepo_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner/runnertest"
)

// Bookkeeping a project lists: files a release tool commits whole, a folder
// of its notes, and a version file on its version line alone.
var (
	changelog   = config.Bookkeeping{Path: "CHANGELOG.md"}
	mintToml    = config.Bookkeeping{Path: ".mint.toml"}
	notes       = config.Bookkeeping{Path: "docs/releases"}
	versionFile = config.Bookkeeping{Path: "VERSION", Line: "VERSION = {version}"}
)

// release is 1.2.3, tagged v1.2.3, its tag's config listing bookkeeping.
func release(bookkeeping ...config.Bookkeeping) gitrepo.Release {
	return gitrepo.Release{Tag: "v1.2.3", Version: "1.2.3", Bookkeeping: bookkeeping}
}

// changedBeyond is the diff Beyond runs of v1.2.3 since commit, leaving each
// of whole out, git listing listed: names, each ending in NUL.
func changedBeyond(listed string, whole ...string) runnertest.Answer {
	args := []string{"diff", "--name-only", "-z", "--ignore-submodules=none", commit, "v1.2.3", "--", "."}
	for _, path := range whole {
		args = append(args, ":(top,literal,exclude)"+path)
	}
	return runnertest.Answer{Argv: git(args...), Result: ok(listed)}
}

// versionFileSince is what Beyond runs where git lists VERSION changed
// since commit: VERSION read at commit, holding before, then at v1.2.3,
// holding after.
func versionFileSince(before, after string) []runnertest.Answer {
	return slices.Concat(
		[]runnertest.Answer{changedBeyond("VERSION\x00", "CHANGELOG.md")},
		shows(commit, commit, "VERSION", before),
		shows("v1.2.3", tagged, "VERSION", after),
	)
}

func TestBeyond_ATagChangingOnlyBookkeepingFits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		script []runnertest.Answer
	}{
		{name: "the version file on its version line", script: versionFileSince("x\nVERSION = 1.2.2\n", "x\nVERSION = 1.2.3\n")},
		{name: "the version file as it was", script: []runnertest.Answer{changedBeyond("", "CHANGELOG.md")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.script...)

			why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, versionFile))

			if err != nil || why != "" {
				t.Errorf("Beyond() = %q, %v, want nothing beyond the bookkeeping", why, err)
			}
		})
	}
}

func TestBeyond_AnythingElseNamesWhatChanged(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, changedBeyond("main.go\x00VERSION\x00go.mod\x00", "CHANGELOG.md", ".mint.toml"))

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, mintToml, versionFile))

	if want := "changes more than its bookkeeping:\nmain.go\ngo.mod"; err != nil || why != want {
		t.Errorf("Beyond() = %q, %v, want %q", why, err, want)
	}
}

func TestBeyond_NothingListedMeansAnyChange(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, changedBeyond("CHANGELOG.md\x00"))

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release())

	if want := "changes more than its bookkeeping:\nCHANGELOG.md"; err != nil || why != want {
		t.Errorf("Beyond() with no bookkeeping = %q, %v, want %q", why, err, want)
	}
}

func TestBeyond_AListedFolderCoversWhatItHolds(t *testing.T) {
	t.Parallel()
	// The folder goes to git as it's listed, a pathspec that takes away all
	// it holds, so git lists none of it.
	fake := runnertest.New(t, changedBeyond("", "docs/releases"))

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(notes))

	if err != nil || why != "" {
		t.Errorf("Beyond() with %s listed = %q, %v, want nothing beyond it", notes.Path, why, err)
	}
}

func TestBeyond_AWholePathMayChangeWhole(t *testing.T) {
	t.Parallel()
	// Listed whole, VERSION is never read, whatever its tag holds.
	fake := runnertest.New(t, changedBeyond("", "CHANGELOG.md", "VERSION"))

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, config.Bookkeeping{Path: "VERSION"}))

	if err != nil || why != "" {
		t.Errorf("Beyond() with VERSION listed whole = %q, %v, want nothing beyond it", why, err)
	}
}

func TestBeyond_ALinePatternAllowsTheVersionLineAlone(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, versionFileSince("x\nVERSION = 1.2.2\ny\n", "x\nVERSION = 1.2.3\ny\n")...)

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, versionFile))

	if err != nil || why != "" {
		t.Errorf("Beyond() with VERSION's version line changed = %q, %v, want nothing beyond it", why, err)
	}
}

func TestBeyond_ALinePatternRefusesAnotherLineChanged(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, versionFileSince("x\nVERSION = 1.2.2\ny\n", "z\nVERSION = 1.2.3\ny\n")...)

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, versionFile))

	if want := "changes VERSION beyond its version line"; err != nil || why != want {
		t.Errorf("Beyond() with another line of VERSION changed = %q, %v, want %q", why, err, want)
	}
}

func TestBeyond_ALinePatternRefusesAnotherVersion(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, versionFileSince("x\nVERSION = 1.2.2\n", "x\nVERSION = 1.2.4\n")...)

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, versionFile))

	if want := "changes VERSION, but its version line doesn't read VERSION = 1.2.3"; err != nil || why != want {
		t.Errorf("Beyond() with VERSION at 1.2.4 = %q, %v, want %q", why, err, want)
	}
}

func TestBeyond_ALinePatternMatchingNoLineAtTheTagDoesntFit(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, atTag string }{
		{name: "another shape of line", atTag: "x\nversion: 1.2.3\n"},
		{name: "its version blank", atTag: "x\nVERSION = \n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, versionFileSince("x\nVERSION = 1.2.2\n", tt.atTag)...)

			why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, versionFile))

			if want := "changes VERSION, which holds no line matching VERSION = {version}"; err != nil || why != want {
				t.Errorf("Beyond() with %s at the tag = %q, %v, want %q", tt.name, why, err, want)
			}
		})
	}
}

func TestBeyond_EachLinePatternFileChangedMustFit(t *testing.T) {
	t.Parallel()
	plist := config.Bookkeeping{Path: "Info.plist", Line: "<string>{version}</string>"}
	fake := runnertest.New(t, slices.Concat(
		[]runnertest.Answer{changedBeyond("Info.plist\x00VERSION\x00")},
		shows(commit, commit, "Info.plist", "<key>v</key>\n<string>1.2.2</string>\n"),
		shows("v1.2.3", tagged, "Info.plist", "<key>v</key>\n<string>1.2.3</string>\n"),
		shows(commit, commit, "VERSION", "x\nVERSION = 1.2.2\n"),
		shows("v1.2.3", tagged, "VERSION", "y\nVERSION = 1.2.3\n"),
	)...)

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(plist, versionFile))

	if want := "changes VERSION beyond its version line"; err != nil || why != want {
		t.Errorf("Beyond() with Info.plist fitting and VERSION not = %q, %v, want %q", why, err, want)
	}
}

func TestBeyond_AFileAddedOrRemovedUnderALinePatternDoesntFit(t *testing.T) {
	t.Parallel()
	changed := changedBeyond("VERSION\x00")
	tests := []struct {
		name   string
		script []runnertest.Answer
		want   string
	}{
		{
			name:   "added",
			script: slices.Concat([]runnertest.Answer{changed}, lacks(commit, commit, "VERSION"), shows("v1.2.3", tagged, "VERSION", "VERSION = 1.2.3\n")),
			want:   "adds VERSION",
		},
		{
			name:   "removed",
			script: slices.Concat([]runnertest.Answer{changed}, shows(commit, commit, "VERSION", "VERSION = 1.2.2\n"), lacks("v1.2.3", tagged, "VERSION")),
			want:   "removes VERSION",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.script...)

			why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(versionFile))

			if err != nil || why != tt.want {
				t.Errorf("Beyond() with VERSION %s = %q, %v, want %q", tt.name, why, err, tt.want)
			}
		})
	}
}

func TestBeyond_GitFailingFails(t *testing.T) {
	t.Parallel()
	diff := changedBeyond("")
	tests := []struct {
		name   string
		script []runnertest.Answer
		want   string
	}{
		{
			name:   "to compare",
			script: []runnertest.Answer{{Argv: diff.Argv, Result: code(128, "fatal: bad revision 'v1.2.3'")}},
			want:   "git couldn't compare v1.2.3 with " + commit + ": fatal: bad revision 'v1.2.3'",
		},
		{
			name: "to show the version file",
			script: []runnertest.Answer{
				{Argv: diff.Argv, Result: ok("VERSION\x00")},
				{Argv: git("rev-parse", "-q", "--verify", commit+"^{commit}"), Result: code(128, "fatal: bad object")},
			},
			want: "git can't show VERSION at " + commit + ": fatal: bad object",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, tt.script...)

			why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(versionFile))

			if _, isFailure := errors.AsType[*failure.Error](err); why != "" || !isFailure || err.Error() != tt.want {
				t.Errorf("Beyond() with git failing %s = %q, %v, want the failure %q", tt.name, why, err, tt.want)
			}
		})
	}
}
