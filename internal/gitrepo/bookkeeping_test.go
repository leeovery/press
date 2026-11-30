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
	return lineFileSince("VERSION", before, after)
}

// lineFileSince is what Beyond runs where git lists path, which CHANGELOG.md
// and a line pattern list, changed since commit: path read at commit,
// holding before, then at v1.2.3, holding after.
func lineFileSince(path, before, after string) []runnertest.Answer {
	return slices.Concat(
		[]runnertest.Answer{changedBeyond(path+"\x00", "CHANGELOG.md")},
		shows(commit, commit, path, before),
		shows("v1.2.3", tagged, path, after),
	)
}

// Line patterns of the Beyond tests, beside versionFile's: those whose text
// after {version} closes the slot, as build settings, a package's manifest
// and an app's Info.plist; and those with none, the slot open.
var (
	settings   = config.Bookkeeping{Path: "project.pbxproj", Line: "MARKETING_VERSION = {version};"}
	manifest   = config.Bookkeeping{Path: "package.json", Line: `"version": "{version}"`}
	plist      = config.Bookkeeping{Path: "Info.plist", Line: "<string>{version}</string>"}
	shell      = config.Bookkeeping{Path: "env.sh", Line: "VERSION={version}"}
	dockerfile = config.Bookkeeping{Path: "Dockerfile", Line: "FROM press:{version}"}
	archive    = config.Bookkeeping{Path: "release.env", Line: "ARCHIVE=app-{version}"}
)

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

func TestBeyond_ALinePatternFitsItsVersionLinesSetToTheRelease(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		entry         config.Bookkeeping
		before, after string
	}{
		{name: "one line", entry: versionFile, before: "x\nVERSION = 1.2.2\ny\n", after: "x\nVERSION = 1.2.3\ny\n"},
		{name: "each line it matches", entry: settings, before: "Debug\n\tMARKETING_VERSION = 1.2.2;\nRelease\n\tMARKETING_VERSION = 1.2.2;\n", after: "Debug\n\tMARKETING_VERSION = 1.2.3;\nRelease\n\tMARKETING_VERSION = 1.2.3;\n"},
		{name: "a test target's 1.0 beside the app's version, kept", entry: settings, before: "Tests\n\tMARKETING_VERSION = 1.0;\nApp\n\tMARKETING_VERSION = 1.2.2;\n", after: "Tests\n\tMARKETING_VERSION = 1.0;\nApp\n\tMARKETING_VERSION = 1.2.3;\n"},
		{name: "a pre-release before, the slot closed", entry: manifest, before: "{\n  \"version\": \"1.2.3-rc.1\"\n}\n", after: "{\n  \"version\": \"1.2.3\"\n}\n"},
		{name: "lines ending in \\r\\n", entry: versionFile, before: "x\r\nVERSION = 1.2.2\r\n", after: "x\r\nVERSION = 1.2.3\r\n"},
		{name: "the slot open, a comment kept", entry: versionFile, before: "VERSION = 1.2.2 # set by the release\n", after: "VERSION = 1.2.3 # set by the release\n"},
		{name: "the slot open, an image's suffix kept", entry: dockerfile, before: "FROM press:1.2.2-alpine3.19\n", after: "FROM press:1.2.3-alpine3.19\n"},
		{name: "the slot open, an archive's name kept", entry: archive, before: "ARCHIVE=app-1.2.2-macos-arm64.zip\n", after: "ARCHIVE=app-1.2.3-macos-arm64.zip\n"},
		{name: "the slot open, a fourth number kept", entry: versionFile, before: "VERSION = 1.2.2.5\n", after: "VERSION = 1.2.3.5\n"},
		{name: "a slot holding other text, kept", entry: plist, before: "<string>1.2.2</string><string>YES</string>\n", after: "<string>1.2.3</string><string>YES</string>\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, lineFileSince(tt.entry.Path, tt.before, tt.after)...)

			why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, tt.entry))

			if err != nil || why != "" {
				t.Errorf("Beyond() with %s's version lines set to 1.2.3 = %q, %v, want nothing beyond them", tt.entry.Path, why, err)
			}
		})
	}
}

func TestBeyond_ALinePatternRefusesAnythingButItsVersionLinesSet(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		entry         config.Bookkeeping
		before, after string
		// differs is where the tag's file first differs from the commit's
		// with its versions set to 1.2.3.
		differs string
	}{
		{
			name: "another line changed", entry: versionFile, before: "x\nVERSION = 1.2.2\ny\n", after: "z\nVERSION = 1.2.3\ny\n",
			differs: `its line 1 reads "z\n", where press expected "x\n"`,
		},
		{
			name: "another version", entry: versionFile, before: "x\nVERSION = 1.2.2\n", after: "x\nVERSION = 1.2.4\n",
			differs: `its line 2 reads "VERSION = 1.2.4\n", where press expected "VERSION = 1.2.3\n"`,
		},
		{
			name: "a version the release's is the start of", entry: manifest, before: "{\n  \"version\": \"1.2.2\"\n}\n", after: "{\n  \"version\": \"1.2.30\"\n}\n",
			differs: `its line 2 reads "  \"version\": \"1.2.30\"\n", where press expected "  \"version\": \"1.2.3\"\n"`,
		},
		{
			name: "the slot open, the text after dropped", entry: shell, before: "VERSION=1.2.2; export FEATURE=on\n", after: "VERSION=1.2.3\n",
			differs: `its line 1 reads "VERSION=1.2.3\n", where press expected "VERSION=1.2.3; export FEATURE=on\n"`,
		},
		{
			name: "the slot open, a comment changed", entry: versionFile, before: "VERSION = 1.2.2 # set by the release\n", after: "VERSION = 1.2.3 # changed\n",
			differs: `its line 1 reads "VERSION = 1.2.3 # changed\n", where press expected "VERSION = 1.2.3 # set by the release\n"`,
		},
		{
			name: "the slot open, an image's suffix dropped", entry: dockerfile, before: "FROM press:1.2.2-alpine3.19\n", after: "FROM press:1.2.3\n",
			differs: `its line 1 reads "FROM press:1.2.3\n", where press expected "FROM press:1.2.3-alpine3.19\n"`,
		},
		{
			name: "the slot open, an archive's name dropped", entry: archive, before: "ARCHIVE=app-1.2.2-macos-arm64.zip\n", after: "ARCHIVE=app-1.2.3\n",
			differs: `its line 1 reads "ARCHIVE=app-1.2.3\n", where press expected "ARCHIVE=app-1.2.3-macos-arm64.zip\n"`,
		},
		{
			name: "the slot open, a fourth number dropped", entry: versionFile, before: "VERSION = 1.2.2.5\n", after: "VERSION = 1.2.3\n",
			differs: `its line 1 reads "VERSION = 1.2.3\n", where press expected "VERSION = 1.2.3.5\n"`,
		},
		{
			// A release after a pre-release, its file's slot open, builds again once.
			name: "the slot open, a pre-release before", entry: versionFile, before: "VERSION = 1.2.3-rc.1\n", after: "VERSION = 1.2.3\n",
			differs: `its line 1 reads "VERSION = 1.2.3\n", where press expected "VERSION = 1.2.3-rc.1\n"`,
		},
		{
			name: "a slot holding other text, set", entry: plist, before: "<string>1.2.2</string><string>YES</string>\n", after: "<string>1.2.3</string><string>1.2.3</string>\n",
			differs: `its line 1 reads "<string>1.2.3</string><string>1.2.3</string>\n", where press expected "<string>1.2.3</string><string>YES</string>\n"`,
		},
		{
			name: "a test target's 1.0 set too", entry: settings, before: "Tests\n\tMARKETING_VERSION = 1.0;\nApp\n\tMARKETING_VERSION = 1.2.2;\n", after: "Tests\n\tMARKETING_VERSION = 1.2.3;\nApp\n\tMARKETING_VERSION = 1.2.3;\n",
			differs: `its line 2 reads "\tMARKETING_VERSION = 1.2.3;\n", where press expected "\tMARKETING_VERSION = 1.0;\n"`,
		},
		{
			name: "a version line emptied", entry: settings, before: "Debug\n\tMARKETING_VERSION = 1.2.2;\nRelease\n\tMARKETING_VERSION = 1.2.2;\n", after: "Debug\n\tMARKETING_VERSION = 1.2.3;\nRelease\n\tMARKETING_VERSION = ;\n",
			differs: `its line 4 reads "\tMARKETING_VERSION = ;\n", where press expected "\tMARKETING_VERSION = 1.2.3;\n"`,
		},
		{
			name: "a version line added", entry: settings, before: "Debug\n\tMARKETING_VERSION = 1.2.2;\n", after: "Debug\n\tMARKETING_VERSION = 1.2.3;\nRelease\n\tMARKETING_VERSION = 1.2.3;\n",
			differs: `its line 3 reads "Release\n", where press expected the file to end`,
		},
		{
			name: "a version line removed", entry: settings, before: "Debug\n\tMARKETING_VERSION = 1.2.2;\nRelease\n\tMARKETING_VERSION = 1.2.2;\n", after: "Debug\n\tMARKETING_VERSION = 1.2.3;\n",
			differs: `it ends before line 3, where press expected "Release\n"`,
		},
		{
			name: "no version line left", entry: versionFile, before: "x\nVERSION = 1.2.2\n", after: "x\nversion: 1.2.3\n",
			differs: `its line 2 reads "version: 1.2.3\n", where press expected "VERSION = 1.2.3\n"`,
		},
		{
			name: "lines ending in \\r\\n, another changed", entry: versionFile, before: "x\r\nVERSION = 1.2.2\r\n", after: "z\r\nVERSION = 1.2.3\r\n",
			differs: `its line 1 reads "z\r\n", where press expected "x\r\n"`,
		},
		{
			name: "the last line's ending dropped", entry: versionFile, before: "VERSION = 1.2.2\n", after: "VERSION = 1.2.3",
			differs: `its line 1 reads "VERSION = 1.2.3", where press expected "VERSION = 1.2.3\n"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, lineFileSince(tt.entry.Path, tt.before, tt.after)...)

			why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, tt.entry))

			if want := "changes " + tt.entry.Path + " beyond setting its version lines to 1.2.3: " + tt.differs; err != nil || why != want {
				t.Errorf("Beyond() with %s, %s = %q, %v, want %q", tt.entry.Path, tt.name, why, err, want)
			}
		})
	}
}

func TestBeyond_ALinePatternMatchingNoLineAtTheCommitBuiltDoesntFit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		entry         config.Bookkeeping
		before, after string
	}{
		{name: "another shape of line", entry: versionFile, before: "x\nversion: 1.2.2\n", after: "x\nVERSION = 1.2.3\n"},
		{name: "an empty slot", entry: versionFile, before: "x\nVERSION = \n", after: "x\nVERSION = 1.2.3\n"},
		{name: "an empty slot, the text after it taken", entry: manifest, before: "{\"version\": \"\", \"debug\": \"true\"}\n", after: "{\"version\": \"1.2.3\"debug\": \"true\"}\n"},
		{name: "a slot holding a setting", entry: settings, before: "MARKETING_VERSION = $(BASE);\n", after: "MARKETING_VERSION = 1.2.3;\n"},
		{name: "a slot holding two numbers", entry: settings, before: "MARKETING_VERSION = 1.0;\n", after: "MARKETING_VERSION = 1.2.3;\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fake := runnertest.New(t, lineFileSince(tt.entry.Path, tt.before, tt.after)...)

			why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(changelog, tt.entry))

			if want := "changes " + tt.entry.Path + ", which at the commit built holds no version where its line matches " + tt.entry.Line + " (a version, as 1.2.3)"; err != nil || why != want {
				t.Errorf("Beyond() with %s at the commit built = %q, %v, want %q", tt.name, why, err, want)
			}
		})
	}
}

func TestBeyond_EachLinePatternFileChangedMustFit(t *testing.T) {
	t.Parallel()
	fake := runnertest.New(t, slices.Concat(
		[]runnertest.Answer{changedBeyond("Info.plist\x00VERSION\x00")},
		shows(commit, commit, "Info.plist", "<key>v</key>\n<string>1.2.2</string>\n"),
		shows("v1.2.3", tagged, "Info.plist", "<key>v</key>\n<string>1.2.3</string>\n"),
		shows(commit, commit, "VERSION", "x\nVERSION = 1.2.2\n"),
		shows("v1.2.3", tagged, "VERSION", "y\nVERSION = 1.2.3\n"),
	)...)

	why, err := gitrepo.New(fake, root).Beyond(t.Context(), commit, release(plist, versionFile))

	if want := `changes VERSION beyond setting its version lines to 1.2.3: its line 1 reads "y\n", where press expected "x\n"`; err != nil || why != want {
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
