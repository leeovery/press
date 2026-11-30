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
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/runner"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// The end-to-end tests run press as main does, through cli.Run, each in a
// synctest bubble: its clock starts at 2000-01-01 00:00 UTC, so an App Store
// build's number is 0001010000, and every wait passes at once.

const (
	// tagCommit is the commit mint tags v1.2.3 at: its bookkeeping, on the
	// commit press built.
	tagCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	// buildNumber is an App Store build's number in a bubble.
	buildNumber = "0001010000"
)

func TestPrepare_EachProjectEndToEnd(t *testing.T) {
	t.Parallel()
	for _, p := range projects() {
		t.Run(p.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				p.on(t, b)

				code, _, stderr := b.press(t.Context(), "prepare", "1.2.3")

				if code != 0 {
					t.Fatalf("press prepare 1.2.3 of %s = %d, saying\n%s", p, code, stderr)
				}
				if got := b.kept(t, keptName(t, p), "1.2.3"); !slices.Equal(got, p.kept) {
					t.Errorf("press prepare 1.2.3 of %s kept %q, want %q", p, got, p.kept)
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

func TestPrepare_AnEmbeddedAppEndToEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "switchboard", 2).on(t, b)
		embedded := filepath.Join(b.cache(), "switchboard", "work", "embedded", "Switchboard.app")
		zip := filepath.Join(b.cache(), "switchboard", "work", "tree", "internal", "notify", "app", "Switchboard.app.zip")

		code, _, stderr := b.press(t.Context(), "prepare", "1.2.3")

		if code != 0 {
			t.Fatalf("press prepare 1.2.3 of switchboard = %d, saying\n%s", code, stderr)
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

func TestPrepare_RunsOnlyTheBinaryForThisMacsChip(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)

		code, _, stderr := b.press(t.Context(), "prepare", "1.2.3")

		if code != 0 {
			t.Fatalf("press prepare 1.2.3 of kit on Apple silicon without Rosetta = %d, saying\n%s", code, stderr)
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

func TestUpload_EndToEndToTheTap(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		project project
	}{
		{name: "schema 2 renders its template", project: projectNamed(t, "kit", 2)},
		{name: "schema 1 patches the tap's file", project: projectNamed(t, "kit", 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				tt.project.on(t, b)
				b.m.Tap.Takes, b.m.Tap.Late = 2, 1
				if code, _, stderr := b.press(t.Context(), "prepare", "1.2.3"); code != 0 {
					t.Fatalf("press prepare 1.2.3 = %d, saying\n%s", code, stderr)
				}
				b.tagged(t)
				b.env["MINT_NEW_VERSION"] = "9.9.9"
				from := len(b.m.Commands())

				code, _, stderr := b.press(t.Context(), "upload", "1.2.3")

				if code != 0 {
					t.Fatalf("press upload 1.2.3 under mint = %d, saying\n%s", code, stderr)
				}
				kept := filepath.Join(b.cache(), "kit", "1.2.3")
				said := "~/cache/kit/1.2.3"
				names := []string{"kit_1.2.3_checksums.txt", "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"}
				if got, want := b.m.Releases.Made["v1.2.3"], sizes(t, kept, names); !maps.Equal(got, want) {
					t.Errorf("the GitHub release v1.2.3 holds %v, want %v", got, want)
				}
				sums := func(name string) string {
					if name == "version" {
						return "1.2.3"
					}
					return sha256Of(t, filepath.Join(kept, "kit_1.2.3_"+strings.TrimPrefix(name, "sha256_")+".tar.gz"))
				}
				if got, want := b.m.Tap.Files["Formula/kit.rb"], formula("Kit", "kit", sums); got != want {
					t.Errorf("the tap's Formula/kit.rb holds\n%s\nwant\n%s", got, want)
				}
				if len(b.m.Tap.Sent) != 1 || b.m.Tap.Sent[0] != readFile(t, filepath.Join(kept, "tap.json")) {
					t.Errorf("the tap was sent %q, want the dispatch kept as tap.json, once", b.m.Tap.Sent)
				}
				if got, want := ghArgvs(b, from), uploadsToTheTap(said); !slices.Equal(got, want) {
					t.Errorf("press upload ran gh\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
			})
		})
	}
}

func TestUpload_TheTapsOwnEndReachesTheRendererWhole(t *testing.T) {
	t.Parallel()
	resend := "gh api repos/example/homebrew-tools/dispatches --method POST --input ~/cache/kit/1.2.3/tap.json"
	tests := []struct {
		name string
		// stopAfter is how long into the upload it's interrupted, none
		// where it isn't.
		stopAfter time.Duration
		wantCode  int
		// wantShown is what press shows of how it ended, the run's title
		// for {title}.
		wantShown []string
	}{
		{
			name:     "a run still going once the wait is over",
			wantCode: 4,
			wantShown: []string{
				"press: example/homebrew-tools's run is still going after 15 minutes, at https://github.com/example/homebrew-tools/actions/runs/7001; the release is uploaded, and the tap moves once the run ends",
				"fix: gh run watch 7001 -R example/homebrew-tools follows it; should it fail, send it again: " + resend,
			},
		},
		{
			name:      "an interrupt once the dispatch went",
			stopAfter: time.Minute,
			wantCode:  130,
			wantShown: []string{
				"press: interrupted once example/homebrew-tools was sent the dispatch, whose run may yet move the tap; the release is uploaded",
				`fix: look for a run titled "{title}" in example/homebrew-tools's runs (gh run list -R example/homebrew-tools --workflow write-formula.yml), and if there's none, send it: ` + resend,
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
				b.m.Tap.Takes = 1000
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				if tt.stopAfter > 0 {
					time.AfterFunc(tt.stopAfter, stop)
				}

				code, _, stderr := b.press(ctx, "upload", "1.2.3")

				title := b.m.Tap.Runs[0].Title
				want := strings.ReplaceAll(strings.Join(tt.wantShown, "\n"), "{title}", title)
				if got := strings.ReplaceAll(shown(stderr), b.m.Home, "~"); code != tt.wantCode || got != want {
					t.Errorf("press upload 1.2.3 = %d, showing\n%s\nwant %d, showing\n%s", code, got, tt.wantCode, want)
				}
			})
		})
	}
}

func TestUpload_RunAgainItReplacesNothingAndTellsTheTapWhatsServed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		preparedAndTagged(t, b)
		b.env["MINT_NEW_VERSION"] = "1.2.3"
		if code, _, stderr := b.press(t.Context(), "upload", "1.2.3"); code != 0 {
			t.Fatalf("press upload 1.2.3 = %d, saying\n%s", code, stderr)
		}
		before, formula := len(b.m.Argvs("gh")), b.m.Tap.Files["Formula/kit.rb"]
		if err := os.RemoveAll(filepath.Join(b.cache(), "kit", "1.2.3")); err != nil {
			t.Fatal(err)
		}

		code, _, stderr := b.press(t.Context(), "upload", "1.2.3")

		said := strings.Split(stderr, "\n")
		if code != 0 || !slices.Contains(said, "v1.2.3 lists every asset already, so press builds and uploads nothing: it never replaces a published build.") {
			t.Fatalf("press upload 1.2.3 again, nothing kept = %d, saying\n%s\nwant 0, nothing built or uploaded", code, stderr)
		}
		for _, argv := range b.m.Argvs("gh")[before:] {
			if argv[1] == "release" && argv[2] == "upload" {
				t.Errorf("press upload 1.2.3 again ran %q, want nothing uploaded", argv)
			}
		}
		if got := b.m.Tap.Files["Formula/kit.rb"]; got != formula || len(b.m.Tap.Sent) != 2 {
			t.Errorf("press upload 1.2.3 again sent the tap %d dispatches, leaving\n%s\nwant two, the formula as before:\n%s", len(b.m.Tap.Sent), got, formula)
		}
		if _, err := os.Stat(filepath.Join(b.cache(), "kit", "1.2.3")); !errors.Is(err, fs.ErrNotExist) || !files.IsRegular(filepath.Join(b.cache(), "kit", "1.2.3.served", "tap.json")) {
			t.Errorf("press upload 1.2.3 again, nothing kept, left the kept folder %v, want none, and the dispatch in 1.2.3.served", err)
		}
	})
}

func TestUpload_NothingKeptAndAnAssetListedBuildsNothing(t *testing.T) {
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

		code, _, stderr := b.press(t.Context(), "upload", "1.2.3")

		if code != 1 || !strings.Contains(stderr, "a build made again is signed and notarised anew, so it can't be what's published") {
			t.Errorf("press upload 1.2.3, nothing kept and %s listed = %d, saying\n%s\nwant it refused", arm, code, stderr)
		}
		for _, argv := range b.m.Argvs("")[before:] {
			if argv[0] == "codesign" || argv[0] == "xcrun" || argv[0] == "go" || (argv[0] == "gh" && argv[2] == "upload") {
				t.Errorf("press upload 1.2.3, refused, ran %q, want nothing built, signed, notarised or uploaded", argv)
			}
		}
	})
}

func TestUpload_AnInterruptBeforeTheTapKeepsHowToFinish(t *testing.T) {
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

		code, _, stderr := b.press(ctx, "upload", "1.2.3")

		want := "press: interrupted uploading to v1.2.3\nfix: press upload 1.2.3, run again, finishes the release"
		if got := shown(stderr); code != 130 || got != want {
			t.Errorf("press upload 1.2.3, interrupted uploading = %d, showing\n%s\nwant 130, showing\n%s", code, got, want)
		}
	})
}

// uploadsToTheTap are the gh commands that upload kit 1.2.3, kept in kept,
// as argvs says it,
// then tell the tap: the run gh list misses once it's sent is found the
// next time, and is in progress twice before it ends.
func uploadsToTheTap(kept string) []string {
	runs := "gh run list -R example/homebrew-tools --workflow write-formula.yml --event repository_dispatch --limit 20 --json databaseId,displayTitle"
	view := "gh run view 7001 -R example/homebrew-tools --json status,conclusion"
	return []string{
		"gh release view v1.2.3",
		"gh api 'repos/{owner}/{repo}/releases/tags/v1.2.3'",
		"gh release upload v1.2.3 " + kept + "/kit_1.2.3_checksums.txt " + kept + "/kit_1.2.3_darwin_arm64.tar.gz " + kept + "/kit_1.2.3_darwin_amd64.tar.gz",
		"gh api 'repos/{owner}/{repo}/releases/tags/v1.2.3'",
		"gh release view --json tagName --jq .tagName",
		runs,
		"gh api repos/example/homebrew-tools/dispatches --method POST --input " + kept + "/tap.json",
		runs, runs,
		view, view, view,
	}
}

// ghArgvs are the gh commands run from the from'th command on, each as
// argvs says it, but the read of the tap's file schema 1 patches, which
// only its tap holds.
func ghArgvs(b *bench, from int) []string {
	var lines []string
	for _, c := range b.m.Commands()[from:] {
		if c.Name == "gh" && !strings.Contains(strings.Join(c.Args, " "), "/contents/") {
			lines = append(lines, b.line(append([]string{"gh"}, c.Args...)))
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

func TestUpload_AppStoreEndToEnd(t *testing.T) {
	t.Parallel()
	tests := []struct {
		schema int
		// set tags the release once it's prepared.
		set func(t *testing.T, b *bench)
	}{
		{schema: 2, set: func(t *testing.T, b *bench) { b.tagged(t) }},
		// A schema 1 tag lists no bookkeeping, so what's kept fits only a
		// tag that changes nothing since.
		{schema: 1, set: func(_ *testing.T, b *bench) { b.m.Repo.Tags["v1.2.3"] = fakemac.Commit }},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("schema %d", tt.schema), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "ferry", tt.schema).on(t, b)
				if code, _, stderr := b.press(t.Context(), "prepare", "1.2.3"); code != 0 {
					t.Fatalf("press prepare 1.2.3 = %d, saying\n%s", code, stderr)
				}
				tt.set(t, b)
				b.s.Process(ferryBuild(), processedOnASecondLook()...)

				code, _, stderr := b.press(t.Context(), "upload", "1.2.3")

				if code != 0 {
					t.Fatalf("press upload 1.2.3 = %d, saying\n%s", code, stderr)
				}
				want := []fakemac.Upload{{BundleID: "com.example.ferry", Version: "1.2.3", Build: buildNumber, InternalOnly: true}}
				if !slices.Equal(b.m.Xcode.Uploads, want) {
					t.Errorf("press upload 1.2.3 uploaded %+v, want %+v", b.m.Xcode.Uploads, want)
				}
				said := "App Store Connect has processed Ferry 1.2.3, build " + buildNumber + ": it's on TestFlight."
				if !slices.Contains(strings.Split(stderr, "\n"), said) {
					t.Errorf("press upload 1.2.3 said\n%s\nwant %q among it", stderr, said)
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

func TestStepsAlone_MakeWhatPrepareDoes(t *testing.T) {
	t.Parallel()
	developerID := []string{"sign", "notarise", "staple", "verify", "package", "sum", "keep"}
	tests := []struct {
		project project
		steps   []string
	}{
		{project: projectNamed(t, "kit", 2), steps: developerID},
		{project: projectNamed(t, "sitrep", 2), steps: developerID},
		{project: projectNamed(t, "switchboard", 2), steps: developerID},
		{project: projectNamed(t, "mint", 1), steps: developerID},
		{project: projectNamed(t, "ferry", 2), steps: []string{"keep"}},
	}
	for _, tt := range tests {
		t.Run(tt.project.String(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				prepared, alone := newBench(t), newBench(t)
				tt.project.on(t, prepared)
				tt.project.on(t, alone)
				name := keptName(t, tt.project)

				if code, _, stderr := prepared.press(t.Context(), "prepare", "1.2.3"); code != 0 {
					t.Fatalf("press prepare 1.2.3 = %d, saying\n%s", code, stderr)
				}
				for _, args := range append([][]string{{"build", "1.2.3"}}, each(tt.steps)...) {
					if code, _, stderr := alone.press(t.Context(), args...); code != 0 {
						t.Fatalf("press %s = %d, saying\n%s", strings.Join(args, " "), code, stderr)
					}
				}

				if got, want := keptFiles(t, alone, name), keptFiles(t, prepared, name); !maps.Equal(got, want) {
					t.Errorf("each step alone kept\n%v\nwant what press prepare keeps\n%v", got, want)
				}
			})
		})
	}
}

// each is each step as press's arguments.
func each(steps []string) [][]string {
	var args [][]string
	for _, step := range steps {
		args = append(args, []string{step})
	}
	return args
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

// tagged has mint tag 1.2.3 as it does once pre_tag has passed: its
// bookkeeping committed on the commit press built, HEAD moved to it and
// tagged v1.2.3, and its GitHub release published.
func (b *bench) tagged(t *testing.T) {
	t.Helper()
	r := b.m.Repo
	r.Head = r.Child(fakemac.Commit, tagCommit, maps.Clone(r.Commits[fakemac.Commit]))
	r.Track("CHANGELOG.md", "## 1.2.3\n")
	r.Tags["v1.2.3"] = tagCommit
	b.m.Releases.Make("v1.2.3")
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
