package cli_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

// versionLine lists VERSION, kit's version file in these tests, on its
// version line alone.
const versionLine = `{ path = "VERSION", line = "VERSION = {version}" }`

// bookkept has kit's .press.toml, committed at HEAD, list bookkeeping, a TOML
// array, in place of its own list.
func bookkept(t *testing.T, b *bench, bookkeeping string) {
	t.Helper()
	own := `bookkeeping = ["CHANGELOG.md", ".mint.toml"]`
	text := projectNamed(t, "kit", 2).config(t)
	if !strings.Contains(text, own) {
		t.Fatalf("kit's .press.toml doesn't list %s", own)
	}
	b.m.Repo.Track(".press.toml", strings.Replace(text, own, "bookkeeping = "+bookkeeping, 1))
}

func TestCheck_TheCheckoutLeavesTheBookkeepingOut(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// bookkeeping is kit's list; change, what the release's tool writes in
		// the checkout before the tag.
		bookkeeping string
		change      func(r *fakemac.Repo)
	}{
		{
			name:        "a file listed whole, changed",
			bookkeeping: `["CHANGELOG.md"]`,
			change: func(r *fakemac.Repo) {
				r.Track("CHANGELOG.md", "## 1.2.2\n")
				r.Write("CHANGELOG.md", "## 1.2.3\n")
			},
		},
		{
			name:        "a file listed whole, new",
			bookkeeping: `["NEXT_RELEASE.md"]`,
			change:      func(r *fakemac.Repo) { r.Write("NEXT_RELEASE.md", "## 1.2.3\n") },
		},
		{
			name:        "a file in a listed folder",
			bookkeeping: `["docs/releases"]`,
			change:      func(r *fakemac.Repo) { r.Write("docs/releases/1.2.3.md", "## 1.2.3\n") },
		},
		{
			name:        "a version file on its version line",
			bookkeeping: "[" + versionLine + "]",
			change: func(r *fakemac.Repo) {
				r.Track("VERSION", "x\nVERSION = 1.2.2\n")
				r.Write("VERSION", "x\nVERSION = 1.2.3\n")
			},
		},
		{
			name:        "a version file new, and ignored",
			bookkeeping: "[" + versionLine + "]",
			change: func(r *fakemac.Repo) {
				r.Write("VERSION", "VERSION = 1.2.3\n")
				r.Ignore("VERSION")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				bookkept(t, b, tt.bookkeeping)
				tt.change(b.m.Repo)

				code, _, stderr := b.press(t.Context(), "check", "1.2.3")

				if want := "  checkout          clean at aaaaaaa, but for the bookkeeping; v1.2.3 is free"; code != 0 || !slices.Contains(strings.Split(stderr, "\n"), want) {
					t.Errorf("press check 1.2.3 with %s = %d, saying\n%s\nwant 0, saying %q", tt.name, code, stderr, want)
				}
			})
		})
	}
}

func TestCheck_TheCheckoutChangedBeyondTheBookkeepingIsRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// bookkeeping is kit's list; change, what the checkout holds that
		// HEAD doesn't.
		bookkeeping string
		change      func(r *fakemac.Repo)
		want        string
	}{
		{
			name:        "a file not listed",
			bookkeeping: `["CHANGELOG.md"]`,
			change:      func(r *fakemac.Repo) { r.Write("NEXT_RELEASE.md", "## 1.2.3\n") },
			want:        "press: the checkout has changes\nfix: press builds HEAD, so commit or remove them, or have git ignore them\n",
		},
		{
			name:        "a version file beyond its version line",
			bookkeeping: "[" + versionLine + "]",
			change: func(r *fakemac.Repo) {
				r.Track("VERSION", "x\nVERSION = 1.2.2\n")
				r.Write("VERSION", "y\nVERSION = 1.2.3\n")
			},
			want: "press: the checkout has changes: bookkeeping lets VERSION change on its version line alone, and more of it changed\nfix: press builds HEAD, so undo or commit that change\n",
		},
		{
			name:        "a version file new, and not ignored",
			bookkeeping: "[" + versionLine + "]",
			change:      func(r *fakemac.Repo) { r.Write("VERSION", "VERSION = 1.2.3\n") },
			want:        "press: the checkout has changes: bookkeeping lets VERSION change on its version line alone, and it's new\nfix: press builds HEAD, so remove or commit it, or have git ignore it\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				bookkept(t, b, tt.bookkeeping)
				tt.change(b.m.Repo)

				code, _, stderr := b.press(t.Context(), "check", "1.2.3")

				if code != 1 || !strings.Contains(stderr, tt.want) {
					t.Errorf("press check 1.2.3 with %s = %d, saying\n%s\nwant 1, saying %q", tt.name, code, stderr, tt.want)
				}
			})
		})
	}
}

func TestCheck_MintsNotesFileLeavesNothingOut(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		b.m.Repo.Write("NEXT_RELEASE.md", "## 1.2.3\n")
		b.env["MINT_NOTES_FILE"] = filepath.Join(b.m.Repo.Root, "NEXT_RELEASE.md")

		code, _, stderr := b.press(t.Context(), "check", "1.2.3")

		if want := "press: the checkout has changes\n"; code != 1 || !strings.Contains(stderr, want) {
			t.Errorf("press check 1.2.3 with MINT_NOTES_FILE naming NEXT_RELEASE.md, unlisted = %d, saying\n%s\nwant 1, saying %q", code, stderr, want)
		}
	})
}

func TestPrepare_TheBookkeepingMayAppearDuringTheBuild(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		bookkeeping string
		wantCode    int
		wantSaid    string
	}{
		{name: "listed", bookkeeping: `["NEXT_RELEASE.md"]`},
		{name: "not listed", bookkeeping: `["CHANGELOG.md"]`, wantCode: 1, wantSaid: "press: the checkout changed during the release"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				bookkept(t, b, tt.bookkeeping)
				notes := filepath.Join(b.m.Repo.Root, "NEXT_RELEASE.md")
				b.m.On(fakemac.Argv("xcrun", "notarytool", "submit"), func(c runner.Command) runner.Result {
					if err := os.WriteFile(notes, []byte("## 1.2.3\n"), 0o644); err != nil {
						t.Error(err)
					}
					return b.m.Simulate(c)
				})

				code, _, stderr := b.press(t.Context(), "run", "prepare", "1.2.3")

				if code != tt.wantCode || !strings.Contains(stderr, tt.wantSaid) {
					t.Errorf("press run prepare 1.2.3 with NEXT_RELEASE.md %s, written as it notarises = %d, saying\n%s\nwant %d, saying %q", tt.name, code, stderr, tt.wantCode, tt.wantSaid)
				}
			})
		})
	}
}

// taggedWithVersion has kit prepared with VERSION at 1.2.2, then tagged as
// tagged does, VERSION at the tag holding atTag.
func taggedWithVersion(t *testing.T, b *bench, atTag string) {
	t.Helper()
	b.m.Repo.Track("VERSION", "x\nVERSION = 1.2.2\n")
	ran("run prepare 1.2.3")(t, b)
	b.tagged(t)
	b.m.Repo.Track("VERSION", atTag)
}

// buildsSince are the builds begun from the from'th command on: each
// worktree made of the tag's commit.
func buildsSince(b *bench, from int) int {
	n := 0
	for _, argv := range b.m.Argvs("")[from:] {
		if len(argv) == 7 && slices.Equal(argv[:3], []string{"git", "worktree", "add"}) && argv[6] == tagCommit {
			n++
		}
	}
	return n
}

func TestPublish_ATagChangingOnlyBookkeepingPublishesWhatsKept(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		bookkeeping string
		// set tags 1.2.3 once it's prepared, its bookkeeping on the commit
		// built.
		set func(t *testing.T, b *bench)
	}{
		{name: "a file listed whole", bookkeeping: `["CHANGELOG.md"]`, set: preparedAndTagged},
		{
			name:        "a version file on its version line",
			bookkeeping: `["CHANGELOG.md", ` + versionLine + "]",
			set:         func(t *testing.T, b *bench) { taggedWithVersion(t, b, "x\nVERSION = 1.2.3\n") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				bookkept(t, b, tt.bookkeeping)
				tt.set(t, b)
				kept := filepath.Join(b.cache(), "kit", "1.2.3")
				names := []string{"kit_1.2.3_checksums.txt", "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"}
				want := sizes(t, kept, names)
				from := len(b.m.Commands())

				code, _, stderr := b.press(t.Context(), "run", "publish", "1.2.3")

				if code != 0 {
					t.Fatalf("press run publish 1.2.3 = %d, saying\n%s", code, stderr)
				}
				if n := buildsSince(b, from); n != 0 {
					t.Errorf("press run publish 1.2.3 of a tag changing %s ran go build %d times, want what's kept published, nothing built", tt.name, n)
				}
				if got := b.m.Releases.Made["v1.2.3"]; !maps.Equal(got, want) {
					t.Errorf("the GitHub release v1.2.3 holds %v, want what's kept, %v", got, want)
				}
			})
		})
	}
}

func TestPublish_ATagChangingMoreBuildsItAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		bookkeeping string
		// set tags 1.2.3 once it's prepared, changing more than its
		// bookkeeping on the commit built.
		set  func(t *testing.T, b *bench)
		want string
	}{
		{
			name:        "a file not listed",
			bookkeeping: `["CHANGELOG.md"]`,
			set: func(t *testing.T, b *bench) {
				preparedAndTagged(t, b)
				b.m.Repo.Track("README.md", "# kit, changed\n")
			},
			want: "changes more than its bookkeeping:\nREADME.md",
		},
		{
			// The tag's own config is the rule, not the checkout's.
			name:        "a file listed by a commit after the tag alone",
			bookkeeping: `["CHANGELOG.md"]`,
			set: func(t *testing.T, b *bench) {
				preparedAndTagged(t, b)
				b.m.Repo.Track("README.md", "# kit, changed\n")
				r := b.m.Repo
				r.Head = r.Child(tagCommit, strings.Repeat("c", 40), r.Commits[tagCommit])
				bookkept(t, b, `["CHANGELOG.md", "README.md"]`)
			},
			want: "changes more than its bookkeeping:\nREADME.md",
		},
		{
			name:        "a version file beyond its version line",
			bookkeeping: `["CHANGELOG.md", ` + versionLine + "]",
			set:         func(t *testing.T, b *bench) { taggedWithVersion(t, b, "y\nVERSION = 1.2.3\n") },
			want:        `changes VERSION beyond setting its version lines to 1.2.3: its line 1 reads "y\n", where press expected "x\n"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				bookkept(t, b, tt.bookkeeping)
				tt.set(t, b)
				from := len(b.m.Commands())

				code, _, stderr := b.press(t.Context(), "run", "publish", "1.2.3")

				said := "Building v1.2.3 again, as v1.2.3, since " + fakemac.Commit + ", the commit built, " + tt.want + "."
				if code != 0 || !strings.Contains(stderr, said) {
					t.Fatalf("press run publish 1.2.3 of a tag changing %s = %d, saying\n%s\nwant 0, saying %q", tt.name, code, stderr, said)
				}
				if buildsSince(b, from) == 0 {
					t.Errorf("press run publish 1.2.3 of a tag changing %s ran no go build, want the tag built again", tt.name)
				}
			})
		})
	}
}
