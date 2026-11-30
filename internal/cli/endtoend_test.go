package cli_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/asc"
	"github.com/leeovery/press/internal/asc/asctest"
	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// The end-to-end tests run press as main does, through cli.Run, each in a
// synctest bubble: its clock starts at 2000-01-01 00:00 UTC, so an App Store
// build's number is 0001010000, and every wait passes at once.

const (
	// tagCommit is the commit the release tool tags v1.2.3 at: its
	// bookkeeping, on the commit press built.
	tagCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	// buildNumber is an App Store build's number in a bubble.
	buildNumber = "0001010000"
)

// The goldens in testdata/prepare are every command a release's prepare
// runs: press run prepare 1.2.3 of a schema 2 project, each block alone up
// to keep of a schema 1 project, which has no process.

func TestPrepare_EachProjectEndToEnd(t *testing.T) {
	t.Parallel()
	for _, p := range projects() {
		t.Run(p.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				p.on(t, b)

				ran(p.prepares(t)...)(t, b)

				if got := b.kept(t, keptName(t, p), "1.2.3"); !slices.Equal(got, p.kept) {
					t.Errorf("preparing 1.2.3 of %s kept %q, want %q", p, got, p.kept)
				}
				checkRecords(t, b, keptName(t, p))
				checkLocales(t, b)
				checkGolden(t, filepath.Join("prepare", fmt.Sprintf("%s-%d", p.name, p.schema)), strings.Join(b.argvs(), "\n")+"\n")
			})
		})
	}
}

// keptName is the name p's work folder and kept releases are under: its
// name as its .press.toml says it.
func keptName(t *testing.T, p project) string {
	t.Helper()
	loaded, err := config.LoadProject(".press.toml", []byte(p.config(t)))
	if err != nil {
		t.Fatal(err)
	}
	return loaded.Name
}

// checkRecords checks the records press keeps beside the release of
// name's 1.2.3: the commit it was built from, the press that built it, and,
// where Apple notarised it, the submission.
func checkRecords(t *testing.T, b *bench, name string) {
	t.Helper()
	kept := filepath.Join(b.cache(), name, "1.2.3")
	want := map[string]string{"commit": fakemac.Commit + "\n", "built-by": "press version " + buildinfo.Version + "\n"}
	if len(b.m.Notary.Submissions) > 0 {
		want["notarised"] = b.m.Notary.Submissions[0].ID + "\n"
	}
	for _, file := range slices.Sorted(maps.Keys(want)) {
		if got := readFile(t, filepath.Join(kept, file)); got != want[file] {
			t.Errorf("%s's kept %s holds %q, want %q", name, file, got, want[file])
		}
	}
}

// checkLocales checks press ran git in the C locale, whose words it reads,
// and no other tool: xcodebuild and the Swift toolchain run in the user's.
func checkLocales(t *testing.T, b *bench) {
	t.Helper()
	for _, c := range b.m.Commands() {
		inC := slices.Contains(c.Env, "LC_ALL=C")
		if isGit := c.Name == "git"; inC != isGit {
			t.Errorf("press ran %s with the environment %q: want LC_ALL=C for git alone", b.line(append([]string{c.Name}, c.Args...)), c.Env)
		}
	}
}

func TestRun_AnEmbeddedAppEndToEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "switchboard", 2).on(t, b)
		embedded := filepath.Join(b.cache(), "switchboard", "work", "embedded", "Switchboard.app")
		zip := filepath.Join(b.cache(), "switchboard", "work", "tree", "internal", "notify", "app", "Switchboard.app.zip")

		code, _, stderr := b.press(t.Context(), "run", "prepare", "1.2.3")

		if code != 0 {
			t.Fatalf("press run prepare 1.2.3 of switchboard = %d, saying\n%s", code, stderr)
		}
		argvs := b.m.Argvs("")
		signed := indexOf(argvs, "codesign", "--force", "--options", "runtime", "--timestamp", "--keychain", b.m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1, embedded)
		zipped := indexOf(argvs, "ditto", "-c", "-k", "--norsrc", "--noextattr", "--noqtn", "--noacl", "--keepParent", embedded, zip)
		built := slices.IndexFunc(argvs, func(argv []string) bool { return argv[0] == "sh" && strings.HasPrefix(argv[2], "go build") })
		if signed < 0 || zipped < signed || built < zipped {
			t.Errorf("press signed the embedded app at command %d, zipped it into the tree at %d, built the first binary at %d: want it signed with a secure timestamp, then zipped into the tree, then the binaries built", signed, zipped, built)
		}
		if sent := indexOf(argvs, "ditto", embedded, filepath.Join(b.cache(), "switchboard", "work", "submit", "Switchboard.app")); sent < 0 {
			t.Error("press didn't send the embedded app to Apple's notary service")
		}
		if got := len(b.m.Notary.Submissions[0].Notarised); got != 3 {
			t.Errorf("Apple notarised %d signatures, want 3: the embedded app and each Mac binary", got)
		}
		for _, argv := range b.m.Argvs("xcrun") {
			if argv[1] == "stapler" {
				t.Errorf("press ran %q, want nothing stapled: an embedded app is notarised, not stapled", argv)
			}
		}
		for _, argv := range b.m.Argvs("tar") {
			if argv[1] == "--create" && argv[len(argv)-1] != "switchboard" {
				t.Errorf("press archived %q, want the binary alone: the app ships inside it", argv)
			}
		}
	})
}

func TestRun_RunsOnlyTheBinaryForThisMacsChip(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)

		code, _, stderr := b.press(t.Context(), "run", "prepare", "1.2.3")

		if code != 0 {
			t.Fatalf("press run prepare 1.2.3 of kit on Apple silicon without Rosetta = %d, saying\n%s", code, stderr)
		}
		var chips []string
		for _, argv := range b.m.Argvs("arch") {
			chips = append(chips, argv[1])
		}
		if want := []string{"-arm64", "-arm64", "-arm64"}; !slices.Equal(chips, want) {
			t.Errorf("press ran arch %q, want the arm64 binary alone run, as built, verified and unpacked: %q", chips, want)
		}
	})
}

// indexOf is the index of argv among argvs, -1 where it isn't there.
func indexOf(argvs [][]string, argv ...string) int {
	return slices.IndexFunc(argvs, func(a []string) bool { return slices.Equal(a, argv) })
}

// The goldens in testdata/release are every command a schema 2 release
// runs: press run prepare 1.2.3, then, once the release tool tags it, press
// run publish 1.2.3.

func TestRun_EachProjectEndToEnd(t *testing.T) {
	t.Parallel()
	for _, p := range projects() {
		if p.schema != 2 {
			continue
		}
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				p.on(t, b)
				before := b.m.Tap.Tip()

				ran("run prepare 1.2.3")(t, b)
				p.tag(t, b)
				if p.route(t) == config.RouteAppStore {
					b.s.Process(ferryBuild(), processedOnASecondLook()...)
				}
				ran("run publish 1.2.3")(t, b)

				name := keptName(t, p)
				if got := b.kept(t, name, "1.2.3"); !slices.Equal(got, p.kept) {
					t.Errorf("releasing 1.2.3 of %s kept %q, want %q", p.name, got, p.kept)
				}
				p.checkPublished(t, b, filepath.Join(b.cache(), name, "1.2.3"), before)
				checkGolden(t, filepath.Join("release", p.name), strings.Join(b.argvs(), "\n")+"\n")
			})
		})
	}
}

// checkPublished checks p's release of 1.2.3, kept in kept, is published
// whole: on TestFlight, for an App Store project; else every archive and
// its sums on the GitHub release, as kept, and, where p ships a formula or
// cask, the tap's file filled with their sums, pushed onto before.
func (p project) checkPublished(t *testing.T, b *bench, kept string, before fakemac.TapCommit) {
	t.Helper()
	if p.route(t) == config.RouteAppStore {
		want := []fakemac.Upload{{BundleID: "com.example.ferry", Version: "1.2.3", Build: buildNumber, InternalOnly: true}}
		if !slices.Equal(b.m.Xcode.Uploads, want) {
			t.Errorf("releasing %s uploaded %+v to App Store Connect, want %+v", p.name, b.m.Xcode.Uploads, want)
		}
		return
	}
	published := slices.DeleteFunc(slices.Clone(p.kept), func(name string) bool {
		return slices.Contains([]string{"built-by", "commit", "notarised"}, name) || strings.HasSuffix(name, ".sha256")
	})
	if got, want := b.m.Releases.Made["v1.2.3"], sizes(t, kept, published); !maps.Equal(got, want) {
		t.Errorf("releasing %s left the GitHub release v1.2.3 holding %v, want %v", p.name, got, want)
	}
	if p.tapFile == nil {
		return
	}
	if got, _ := b.m.Tap.File(p.tapPath); got != p.tapFile(keptSums(t, kept)) {
		t.Errorf("releasing %s left the tap's %s holding\n%s\nwant\n%s", p.name, p.tapPath, got, p.tapFile(keptSums(t, kept)))
	}
	if tip := b.m.Tap.Tip(); tip.Parent != before.ID || !strings.HasPrefix(tip.Message, "Update ") || !strings.HasSuffix(tip.Message, " to 1.2.3") {
		t.Errorf("the tap's tip is %q on %s, want %s pushed onto %s", tip.Message, tip.Parent, p.tapPath, before.ID)
	}
}

// keptSums fills a tap's file as press fills it for 1.2.3, from what's
// kept in kept: each placeholder's sum that of the archive it names, a
// formula's by its chip, a cask's its one zip.
func keptSums(t *testing.T, kept string) func(placeholder string) string {
	t.Helper()
	entries, err := os.ReadDir(kept)
	if err != nil {
		t.Fatal(err)
	}
	return func(placeholder string) string {
		if placeholder == "version" {
			return "1.2.3"
		}
		suffix := ".zip"
		if chip, ok := strings.CutPrefix(placeholder, "sha256_"); ok {
			suffix = "_" + chip + ".tar.gz"
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), suffix) {
				return sha256Of(t, filepath.Join(kept, e.Name()))
			}
		}
		t.Fatalf("nothing kept in %s fills %s", kept, placeholder)
		return ""
	}
}

func TestRun_ATagPatternHoldingASlashEndToEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		p := projectNamed(t, "kit", 2)
		p.on(t, b)
		b.m.Repo.Track(".press.toml", strings.Replace(p.config(t), "name = \"kit\"\n", "name = \"kit\"\ntag = \"release/{version}\"\n", 1))
		before := b.m.Tap.Tip()

		ran("run prepare 1.2.3")(t, b)
		b.taggedAs(t, "release/1.2.3")
		ran("run publish 1.2.3", "tap 1.2.3")(t, b)

		kept := filepath.Join(b.cache(), "kit", "1.2.3")
		names := []string{"kit_1.2.3_checksums.txt", "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"}
		if got, want := b.m.Releases.Made["release/1.2.3"], sizes(t, kept, names); !maps.Equal(got, want) {
			t.Errorf("the GitHub release release/1.2.3 holds %v, want %v", got, want)
		}
		if got, _ := b.m.Tap.File("Formula/kit.rb"); got != formula("Kit", "kit", keptSums(t, kept)) {
			t.Errorf("the tap's Formula/kit.rb holds\n%s\nwant\n%s", got, formula("Kit", "kit", keptSums(t, kept)))
		}
		if tip := b.m.Tap.Tip(); tip.Message != "Update kit formula to 1.2.3" || tip.Parent != before.ID {
			t.Errorf("the tap's tip is %q on %s, want kit's formula pushed onto %s, once", tip.Message, tip.Parent, before.ID)
		}
		argvs := b.argvs()
		for _, line := range []string{
			"git rev-parse -q --verify refs/tags/release/1.2.3",
			"gh release view -R example/example release/1.2.3",
			"gh api repos/example/example/releases/tags/release%2F1.2.3",
			"gh release upload -R example/example release/1.2.3 ~/cache/kit/1.2.3/kit_1.2.3_checksums.txt ~/cache/kit/1.2.3/kit_1.2.3_darwin_arm64.tar.gz ~/cache/kit/1.2.3/kit_1.2.3_darwin_amd64.tar.gz",
			"gh release download -R example/example release/1.2.3 --pattern kit_1.2.3_darwin_arm64.tar.gz --output ~/cache/kit/work/temp/press-served-*/kit_1.2.3_darwin_arm64.tar.gz",
			"git push --porcelain origin HEAD:refs/heads/main",
		} {
			if !slices.Contains(argvs, line) {
				t.Errorf("releasing kit as release/1.2.3 ran no %q", line)
			}
		}
		checkGolden(t, filepath.Join("release", "kit-tagged-release-slash"), strings.Join(argvs, "\n")+"\n")
	})
}

func TestPublish_AnAppStoreTagNothingKeptFitsIsArchivedAgainInAWorktreeOfIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		p := projectNamed(t, "ferry", 2)
		p.on(t, b)
		b.tagged(t)
		b.s.Process(ferryBuild(), processedOnASecondLook()...)

		code, _, stderr := b.press(t.Context(), "testflight", "1.2.3")

		if code != 0 {
			t.Fatalf("press testflight 1.2.3, nothing kept = %d, saying\n%s", code, stderr)
		}
		tree := filepath.Join(b.cache(), "Ferry", "work", "tree")
		var archived []runner.Command
		for _, c := range b.m.Commands() {
			if c.Name == "xcodebuild" && slices.Contains(c.Args, "archive") {
				archived = append(archived, c)
			}
		}
		if len(archived) != 1 || archived[0].Dir != tree {
			t.Errorf("press testflight 1.2.3 archived %v, want once, in the worktree %s", archived, tree)
		}
		argvs := b.argvs()
		for _, line := range []string{
			"git ls-tree " + tagCommit + " -- Config/Local.xcconfig",
			"git worktree add --quiet --detach ~/cache/Ferry/work/tree " + tagCommit,
		} {
			if !slices.Contains(argvs, line) {
				t.Errorf("press testflight 1.2.3 ran no %q: the tag is built again in a worktree of its own, its worktree files checked against it", line)
			}
		}
		if got, want := readFile(t, filepath.Join(b.cache(), "Ferry", "1.2.3", "commit")), tagCommit+"\n"; got != want {
			t.Errorf("the build made again is kept as of %q, want the tag's commit, %q", got, want)
		}
		if got := b.kept(t, "Ferry", "1.2.3"); !slices.Equal(got, p.kept) {
			t.Errorf("press testflight 1.2.3 kept %q, want %q", got, p.kept)
		}
		want := []fakemac.Upload{{BundleID: "com.example.ferry", Version: "1.2.3", Build: buildNumber, InternalOnly: true}}
		if !slices.Equal(b.m.Xcode.Uploads, want) {
			t.Errorf("press testflight 1.2.3 uploaded %+v, want %+v, the build made again", b.m.Xcode.Uploads, want)
		}
		checkGolden(t, filepath.Join("release", "ferry-built-again"), strings.Join(argvs, "\n")+"\n")
	})
}

func TestPublish_EndToEndToTheTap(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		project project
		// served are the commands tap runs, alone, reading what the
		// release serves.
		served []string
	}{
		{name: "schema 2's publish workflow renders its template", project: projectNamed(t, "kit", 2)},
		{
			name:    "schema 1's blocks alone patch the tap's file",
			project: projectNamed(t, "kit", 1),
			served: []string{
				"gh release view -R example/example v1.2.3",
				"gh api repos/example/example/releases/tags/v1.2.3",
				"gh release download -R example/example v1.2.3 --pattern kit_1.2.3_checksums.txt --output ~/cache/kit/work/temp/press-served-*/kit_1.2.3_checksums.txt",
				"gh release download -R example/example v1.2.3 --pattern kit_1.2.3_darwin_arm64.tar.gz --output ~/cache/kit/work/temp/press-served-*/kit_1.2.3_darwin_arm64.tar.gz",
				"gh release download -R example/example v1.2.3 --pattern kit_1.2.3_darwin_amd64.tar.gz --output ~/cache/kit/work/temp/press-served-*/kit_1.2.3_darwin_amd64.tar.gz",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				tt.project.on(t, b)
				ran(tt.project.prepares(t)...)(t, b)
				tt.project.tag(t, b)
				b.env["MINT_NEW_VERSION"] = "9.9.9"
				before := b.m.Tap.Tip()
				from := len(b.m.Commands())

				ran(tt.project.publishes(t)...)(t, b)

				kept := filepath.Join(b.cache(), "kit", "1.2.3")
				said := "~/cache/kit/1.2.3"
				names := []string{"kit_1.2.3_checksums.txt", "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"}
				if got, want := b.m.Releases.Made["v1.2.3"], sizes(t, kept, names); !maps.Equal(got, want) {
					t.Errorf("the GitHub release v1.2.3 holds %v, want %v", got, want)
				}
				if got, _ := b.m.Tap.File("Formula/kit.rb"); got != formula("Kit", "kit", keptSums(t, kept)) {
					t.Errorf("the tap's Formula/kit.rb holds\n%s\nwant\n%s", got, formula("Kit", "kit", keptSums(t, kept)))
				}
				if tip := b.m.Tap.Tip(); tip.Message != "Update kit formula to 1.2.3" || tip.Parent != before.ID {
					t.Errorf("the tap's tip is %q on %s, want kit's formula pushed onto %s", tip.Message, tip.Parent, before.ID)
				}
				want := slices.Insert(uploadsToTheTap(said), 4, tt.served...)
				if got := ghAndTheTaps(b, from); !slices.Equal(got, want) {
					t.Errorf("publishing ran\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
			})
		})
	}
}

func TestPublish_TheTapsOwnEndReachesTheRendererWhole(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// stopAfter is how long into the upload it's interrupted, none
		// where it isn't.
		stopAfter time.Duration
		wantCode  int
		wantShown []string
	}{
		{
			name:     "the tap moving on at each push",
			wantCode: 1,
			wantShown: []string{
				"press: the release is uploaded, but the tap isn't told: the tap, git@github.com:example/homebrew-tap.git, moved on each of the 5 times press pushed Formula/kit.rb to it",
				"fix: press tap 1.2.3, run again, tells the tap",
			},
		},
		{
			name:      "an interrupt waiting to push again",
			stopAfter: 500 * time.Millisecond,
			wantCode:  130,
			wantShown: []string{
				"press: the release is uploaded, but the tap isn't told: press was interrupted",
				"fix: press tap 1.2.3, run again, tells the tap",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				preparedAndTagged(t, b)
				b.m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
					b.m.Tap.Commit("Update another formula", map[string]string{"Formula/another.rb": "class Another < Formula\nend\n"})
					return b.m.Simulate(c)
				})
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				if tt.stopAfter > 0 {
					time.AfterFunc(tt.stopAfter, stop)
				}

				code, _, stderr := b.press(ctx, "run", "publish", "1.2.3")

				want := strings.Join(tt.wantShown, "\n")
				if got := shown(stderr); code != tt.wantCode || got != want {
					t.Errorf("press run publish 1.2.3 = %d, showing\n%s\nwant %d, showing\n%s", code, got, tt.wantCode, want)
				}
			})
		})
	}
}

func TestPublish_GitsOwnWordsEndWhatPressShows(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		preparedAndTagged(t, b)
		b.m.On(fakemac.Argv("git", "push"), fakemac.Gives(runner.Result{
			Code:   1,
			Stdout: "To git@github.com:example/homebrew-tap.git\n!\tHEAD:refs/heads/main\t[remote rejected] (pre-receive hook declined)\n",
			Stderr: "error: failed to push some refs to 'git@github.com:example/homebrew-tap.git'\n",
		}))

		code, _, stderr := b.press(t.Context(), "run", "publish", "1.2.3")

		want := strings.Join([]string{
			"press: the release is uploaded, but the tap isn't told: git can't push to the tap, git@github.com:example/homebrew-tap.git: To git@github.com:example/homebrew-tap.git",
			"!\tHEAD:refs/heads/main\t[remote rejected] (pre-receive hook declined)",
			"error: failed to push some refs to 'git@github.com:example/homebrew-tap.git'",
			"fix: press tap 1.2.3, run again, tells the tap",
		}, "\n")
		if got := shown(stderr); code != 1 || got != want {
			t.Errorf("press run publish 1.2.3, its push refused = %d, showing\n%s\nwant 1, showing\n%s", code, got, want)
		}
	})
}

func TestPublish_RunAgainItReplacesNothingAndTellsTheTapWhatsServed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		preparedAndTagged(t, b)
		ran("run publish 1.2.3")(t, b)
		before, tip := len(b.m.Argvs("gh")), b.m.Tap.Tip()
		if err := os.RemoveAll(filepath.Join(b.cache(), "kit", "1.2.3")); err != nil {
			t.Fatal(err)
		}

		code, _, stderr := b.press(t.Context(), "run", "publish", "1.2.3")

		said := strings.Split(stderr, "\n")
		if code != 0 || !slices.Contains(said, "v1.2.3 lists every asset already, so press builds and uploads nothing: it never replaces a published build.") {
			t.Fatalf("press run publish 1.2.3 again, nothing kept = %d, saying\n%s\nwant 0, nothing built or uploaded", code, stderr)
		}
		if held := "The tap, git@github.com:example/homebrew-tap.git, holds Formula/kit.rb at 1.2.3 already."; !slices.Contains(said, held) {
			t.Errorf("press run publish 1.2.3 again said\n%s\nwant %q among it", stderr, held)
		}
		for _, argv := range b.m.Argvs("gh")[before:] {
			if argv[1] == "release" && argv[2] == "upload" {
				t.Errorf("press run publish 1.2.3 again ran %q, want nothing uploaded", argv)
			}
		}
		if got := b.m.Tap.Tip(); got.ID != tip.ID {
			t.Errorf("press run publish 1.2.3 again moved the tap to %q, want it left at %q, which holds the release's sums, as served", got.Message, tip.Message)
		}
		if _, err := os.Stat(filepath.Join(b.cache(), "kit", "1.2.3")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("press run publish 1.2.3 again, nothing kept, left the kept folder: %v", err)
		}
	})
}

func TestPublish_NothingKeptAndAnAssetListedBuildsNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		preparedAndTagged(t, b)
		kept := filepath.Join(b.cache(), "kit", "1.2.3")
		arm := "kit_1.2.3_darwin_arm64.tar.gz"
		data, err := os.ReadFile(filepath.Join(kept, arm))
		if err != nil {
			t.Fatal(err)
		}
		b.m.Releases.Put("v1.2.3", arm, data)
		if err := os.RemoveAll(kept); err != nil {
			t.Fatal(err)
		}
		before := len(b.m.Argvs(""))

		code, _, stderr := b.press(t.Context(), "run", "publish", "1.2.3")

		if code != 1 || !strings.Contains(stderr, "a build made again is signed and notarised anew, so it can't be what's published") {
			t.Errorf("press run publish 1.2.3, nothing kept and %s listed = %d, saying\n%s\nwant it refused", arm, code, stderr)
		}
		for _, argv := range b.m.Argvs("")[before:] {
			if argv[0] == "codesign" || argv[0] == "xcrun" || argv[0] == "go" || (argv[0] == "gh" && argv[2] == "upload") {
				t.Errorf("press run publish 1.2.3, refused, ran %q, want nothing built, signed, notarised or uploaded", argv)
			}
		}
	})
}

func TestPublish_AnInterruptBeforeTheTapKeepsHowToFinish(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		preparedAndTagged(t, b)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		b.m.On(fakemac.Argv("gh", "release", "upload"), func(runner.Command) runner.Result {
			stop()
			return runner.Result{Code: -1, Stderr: context.Canceled.Error()}
		})

		code, _, stderr := b.press(ctx, "run", "publish", "1.2.3")

		want := "press: interrupted uploading to v1.2.3\nfix: press run publish 1.2.3, run again, finishes the release"
		if got := shown(stderr); code != 130 || got != want {
			t.Errorf("press run publish 1.2.3, interrupted uploading = %d, showing\n%s\nwant 130, showing\n%s", code, got, want)
		}
	})
}

// uploadsToTheTap are the gh and git commands that upload kit 1.2.3, kept
// in kept, as argvs says it, to the GitHub repository origin names, then
// push its formula to the tap from press's own clone of it, made then.
func uploadsToTheTap(kept string) []string {
	return []string{
		"gh release view -R example/example v1.2.3",
		"gh api repos/example/example/releases/tags/v1.2.3",
		"gh release upload -R example/example v1.2.3 " + kept + "/kit_1.2.3_checksums.txt " + kept + "/kit_1.2.3_darwin_arm64.tar.gz " + kept + "/kit_1.2.3_darwin_amd64.tar.gz",
		"gh api repos/example/example/releases/tags/v1.2.3",
		"git clone --origin origin git@github.com:example/homebrew-tap.git ~/cache/taps/homebrew-tap",
		"git fetch --prune origin",
		"git ls-remote --symref origin HEAD",
		"git checkout --force -B main refs/remotes/origin/main",
		"git reset --hard refs/remotes/origin/main",
		"git clean -ffdx",
		"git add -- Formula/kit.rb",
		"git diff --cached --quiet",
		"git commit -m 'Update kit formula to 1.2.3'",
		"git push --porcelain origin HEAD:refs/heads/main",
	}
}

// ghAndTheTaps are the gh commands, and the git commands in press's clones
// of taps, run from the from'th command on, each as argvs says it.
func ghAndTheTaps(b *bench, from int) []string {
	taps := filepath.Join(b.cache(), "taps")
	var lines []string
	for _, c := range b.m.Commands()[from:] {
		if c.Name == "gh" || c.Dir == taps || strings.HasPrefix(c.Dir, taps+string(filepath.Separator)) {
			lines = append(lines, b.line(append([]string{c.Name}, c.Args...)))
		}
	}
	return lines
}

// sizes are the size of each file names names in folder, by name.
func sizes(t *testing.T, folder string, names []string) map[string]int64 {
	t.Helper()
	got := map[string]int64{}
	for _, name := range names {
		info, err := os.Stat(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		got[name] = info.Size()
	}
	return got
}

func sha256Of(t *testing.T, path string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(readFile(t, path)))
	return hex.EncodeToString(sum[:])
}

func TestPublish_AppStoreEndToEnd(t *testing.T) {
	t.Parallel()
	for _, schema := range []int{2, 1} {
		t.Run(fmt.Sprintf("schema %d", schema), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				p := projectNamed(t, "ferry", schema)
				p.on(t, b)
				ran(p.prepares(t)...)(t, b)
				p.tag(t, b)
				b.s.Process(ferryBuild(), processedOnASecondLook()...)
				publish := p.publishes(t)

				code, _, stderr := b.press(t.Context(), strings.Fields(publish[0])...)

				if code != 0 || len(publish) != 1 {
					t.Fatalf("press %s = %d, saying\n%s", publish[0], code, stderr)
				}
				want := []fakemac.Upload{{BundleID: "com.example.ferry", Version: "1.2.3", Build: buildNumber, InternalOnly: true}}
				if !slices.Equal(b.m.Xcode.Uploads, want) {
					t.Errorf("press %s uploaded %+v, want %+v", publish[0], b.m.Xcode.Uploads, want)
				}
				said := "App Store Connect has processed Ferry 1.2.3, build " + buildNumber + ": it's on TestFlight."
				if !slices.Contains(strings.Split(stderr, "\n"), said) {
					t.Errorf("press %s said\n%s\nwant %q among it", publish[0], stderr, said)
				}
			})
		})
	}
}

// ferryBuild is the build of Ferry 1.2.3 press archives in a bubble, as App
// Store Connect knows it.
func ferryBuild() asc.Build {
	return asc.Build{App: ferryApp, Short: "1.2.3", Number: buildNumber, Platform: asc.PlatformIOS}
}

// processedOnASecondLook is how App Store Connect answers each asking of
// how a build press sends stands: no upload listed before it's sent, then
// processing, then processed.
func processedOnASecondLook() []asctest.Answer {
	upload := func(state asc.UploadState) asctest.Upload {
		return asctest.Upload{ID: "the-upload", State: state, Created: "2000-01-01T00:01:00Z"}
	}
	return []asctest.Answer{
		{},
		{Uploads: []asctest.Upload{upload("PROCESSING")}},
		{Uploads: []asctest.Upload{upload(asc.UploadStateComplete)}, Build: asc.ProcessingStateValid},
	}
}

func TestBlocksAlone_MakeWhatTheirWorkflowDoes(t *testing.T) {
	t.Parallel()
	developerID := []string{"build 1.2.3", "sign", "notarise", "staple", "verify", "package", "sum", "keep"}
	tests := []struct {
		project project
		blocks  []string
	}{
		{project: projectNamed(t, "kit", 2), blocks: developerID},
		{project: projectNamed(t, "sitrep", 2), blocks: developerID},
		{project: projectNamed(t, "switchboard", 2), blocks: developerID},
		{project: projectNamed(t, "ferry", 2), blocks: []string{"archive 1.2.3", "keep"}},
	}
	for _, tt := range tests {
		t.Run(tt.project.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				workflow, alone := newBench(t), newBench(t)
				tt.project.on(t, workflow)
				tt.project.on(t, alone)
				name := keptName(t, tt.project)

				ran("run prepare 1.2.3")(t, workflow)
				ran(tt.blocks...)(t, alone)

				if got, want := keptFiles(t, alone, name), keptFiles(t, workflow, name); !maps.Equal(got, want) {
					t.Errorf("each block alone kept\n%v\nwant what press run prepare keeps\n%v", got, want)
				}
			})
		})
	}
}

func TestBuild_AnAppStoreProjectPointsToArchive(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "ferry", 2).on(t, b)

		code, _, stderr := b.press(t.Context(), "build", "1.2.3")

		want := "press: press build doesn't apply to an App Store project: Xcode archives it\nfix: press archive archives it"
		if got := shown(stderr); code != 1 || got != want {
			t.Errorf("press build 1.2.3 of an App Store project = %d, showing\n%s\nwant 1, showing\n%s", code, got, want)
		}
	})
}

func TestRun_TheVersionIsRequired(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want string
	}{
		{args: []string{"run", "prepare"}, want: "press: no version\nfix: give it, as press run prepare 1.2.3"},
		{args: []string{"run", "publish"}, want: "press: no version\nfix: give it, as press run publish 1.2.3"},
		{args: []string{"build"}, want: "press: no version\nfix: give it, as press build 1.2.3"},
		{args: []string{"github-release"}, want: "press: no version\nfix: give it, as press github-release 1.2.3"},
		{args: []string{"tap"}, want: "press: no version\nfix: give it, as press tap 1.2.3"},
		{args: []string{"run", "prepare", "latest"}, want: "press: latest isn't a version, as 1.2.3 or 1.2.3-check"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				b.env["MINT_NEW_VERSION"] = "1.2.3"

				code, _, stderr := b.press(t.Context(), tt.args...)

				want := tt.want + "\n\n" + verbHelp(t, tt.args[0])
				if got := shown(stderr) + "\n"; code != 2 || got != want || len(b.m.Argvs("go")) != 0 {
					t.Errorf("press %q, a release tool's version variable set, = %d, showing\n%s\nwant 2, nothing built, showing\n%s", tt.args, code, got, want)
				}
			})
		})
	}
}

func TestPublish_ASchema1TagThatDoesntFitSaysHowToBuildItByHand(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 1).on(t, b)
		b.tagged(t)

		code, _, stderr := b.press(t.Context(), "github-release", "1.2.3")

		want := "press: kit's .press.toml at HEAD is schema 1, which has no process, so press can't build v1.2.3 again\n" +
			"fix: press build 1.2.3 v1.2.3, then each block on to press keep, builds the tag; then press github-release 1.2.3 publishes it"
		if got := shown(stderr); code != 1 || got != want || len(b.m.Argvs("go")) != 0 {
			t.Errorf("press github-release 1.2.3 of a schema 1 tag, nothing kept, = %d, showing\n%s\nwant 1, nothing built, showing\n%s", code, got, want)
		}
	})
}

func TestRun_ASchema1ProjectHasNoProcess(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 1).on(t, b)

		code, _, stderr := b.press(t.Context(), "run", "prepare", "1.2.3")

		want := "press: HEAD:.press.toml is schema 1, which has no process: press run needs schema 2\n" +
			"fix: move it to schema 2, naming a process or writing [workflows] (https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md); or run its blocks alone, from press build <version>"
		if got := shown(stderr); code != 3 || got != want {
			t.Errorf("press run prepare 1.2.3 of a schema 1 project = %d, showing\n%s\nwant 3, showing\n%s", code, got, want)
		}
	})
}

func TestRun_AWorkflowTheProcessLacksIsUsage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)

		code, _, stderr := b.press(t.Context(), "run", "ship", "1.2.3")

		want := "press: kit's process has no workflow ship\nfix: name one it has: prepare, publish\n\n" + verbHelp(t, "run")
		if got := shown(stderr) + "\n"; code != 2 || got != want {
			t.Errorf("press run ship 1.2.3 = %d, showing\n%s\nwant 2, showing\n%s", code, got, want)
		}
	})
}

func TestPublish_ATagThatDoesntFitBuildsTheBuildWorkflowAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		b.tagged(t)

		code, _, stderr := b.press(t.Context(), "github-release", "1.2.3")

		if code != 0 {
			t.Fatalf("press github-release 1.2.3, nothing kept = %d, saying\n%s", code, stderr)
		}
		adds := slices.DeleteFunc(b.m.Argvs("git"), func(argv []string) bool { return !hasPrefix(argv, "git", "worktree", "add") })
		if len(adds) != 1 || adds[0][len(adds[0])-1] != tagCommit || len(b.m.Notary.Submissions) != 1 {
			t.Errorf("press github-release 1.2.3, nothing kept, made worktrees %q and %d notary submissions, want the tag's commit built, signed and notarised once, as the go-tool prepare workflow does", adds, len(b.m.Notary.Submissions))
		}
		if got := b.m.Releases.Made["v1.2.3"]; len(got) != 3 {
			t.Errorf("the GitHub release v1.2.3 holds %v, want the rebuilt archives and sums", got)
		}
	})
}

// keptFiles is every file below name's kept 1.2.3, by its path there, with
// what it holds, its Mac's home said as ~.
func keptFiles(t *testing.T, b *bench, name string) map[string]string {
	t.Helper()
	kept := filepath.Join(b.cache(), name, "1.2.3")
	files := map[string]string{}
	err := filepath.WalkDir(kept, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(kept, path)
		files[rel] = strings.ReplaceAll(readFile(t, path), b.m.Home, "~")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// tagged has the release tool tag 1.2.3 v1.2.3, as taggedAs does.
func (b *bench) tagged(t *testing.T) {
	t.Helper()
	b.taggedAs(t, "v1.2.3")
}

// taggedAs has the release tool tag 1.2.3 as tag, as it does once press run
// prepare has passed: its bookkeeping committed on the commit press built,
// HEAD moved to it and tagged, and its GitHub release published.
func (b *bench) taggedAs(t *testing.T, tag string) {
	t.Helper()
	r := b.m.Repo
	r.Head = r.Child(fakemac.Commit, tagCommit, maps.Clone(r.Commits[fakemac.Commit]))
	r.Track("CHANGELOG.md", "## 1.2.3\n")
	r.Tags[tag] = tagCommit
	b.m.Releases.Make(tag)
}

// checkGolden compares got with testdata/<name>.golden, rewriting the file
// first when -update is set.
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("update %s: %v", path, err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (go test -update writes it)", path, err)
	}
	if got != string(want) {
		t.Errorf("%s differs (-want +got):\n%s", path, diffLines(string(want), got))
	}
}

// diffLines lists the lines that differ, position by position.
func diffLines(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var b strings.Builder
	for i := range max(len(w), len(g)) {
		switch {
		case i >= len(w):
			fmt.Fprintf(&b, "+%d: %q\n", i+1, g[i])
		case i >= len(g):
			fmt.Fprintf(&b, "-%d: %q\n", i+1, w[i])
		case w[i] != g[i]:
			fmt.Fprintf(&b, "-%d: %q\n+%d: %q\n", i+1, w[i], i+1, g[i])
		}
	}
	return b.String()
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
