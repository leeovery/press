package cli_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/fakemac"
)

func TestCLI_EveryVerbThroughTheRealDispatch(t *testing.T) {
	t.Parallel()
	steps := []string{"build 1.2.3", "sign", "notarise", "staple", "verify", "package", "sum"}
	ferry := projectNamed(t, "ferry", 2)
	tests := []struct {
		name string
		// project is the project the verb runs on: kit, where it's none.
		project *project
		// arrange readies its checkout and work folder for the verb.
		arrange func(t *testing.T, b *bench)
		args    string
		// wantSaid is a line the verb alone says, on stderr; wantOut what
		// it prints on stdout.
		wantSaid, wantOut string
	}{
		{name: "check", args: "check 1.2.3", wantSaid: "  process           go-tool, from ~/.config/press/processes.toml"},
		{name: "build", args: "build 1.2.3", wantSaid: "Building kit 1.2.3 from " + fakemac.Commit},
		{name: "build a ref", arrange: tagsV1, args: "build 1.0.0 v1.0.0", wantSaid: "Building kit 1.0.0 from " + fakemac.Commit},
		{name: "sign", arrange: ran(steps[:1]...), args: "sign", wantSaid: "Signed kit.app"},
		{name: "sign a folder", arrange: laysKitApp, args: "sign --dev build", wantSaid: "Signed kit.app"},
		{name: "notarise", arrange: ran(steps[:2]...), args: "notarise", wantSaid: "Submission 11111111-2222-3333-4444-000000000001: Accepted"},
		{name: "staple", arrange: ran(steps[:3]...), args: "staple", wantSaid: "Stapled kit.app"},
		{name: "verify", arrange: ran(steps[:4]...), args: "verify", wantSaid: "Verified kit.app"},
		{name: "verify a folder", arrange: signsAFolder, args: "verify --dev build", wantSaid: "Verified kit.app"},
		{name: "package", arrange: ran(steps[:5]...), args: "package", wantSaid: "Packaged kit_1.2.3_darwin_arm64.tar.gz"},
		{name: "sum", arrange: ran(steps[:6]...), args: "sum", wantSaid: "Summed into kit_1.2.3_checksums.txt"},
		{name: "keep", arrange: ran(steps...), args: "keep", wantSaid: "  kit_1.2.3_checksums.txt  192"},
		{name: "run prepare", args: "run prepare 1.2.3", wantSaid: "  kit_1.2.3_checksums.txt  192"},
		{name: "run publish, a dry run", arrange: ran("run prepare 1.2.3"), args: "run publish 1.2.3 --dry-run", wantSaid: "v1.2.3 isn't tagged, so this says only what press would upload once it is."},
		{name: "run publish", arrange: preparedAndTagged, args: "run publish 1.2.3", wantSaid: "Pushed Formula/kit.rb at 1.2.3 to the tap, git@github.com:example/homebrew-tap.git."},
		{name: "archive", project: &ferry, args: "archive 1.2.3", wantSaid: "Archived Ferry.xcarchive"},
		{
			name: "github-release", arrange: preparedAndTagged, args: "github-release 1.2.3",
			wantSaid: "Uploaded kit_1.2.3_checksums.txt, kit_1.2.3_darwin_arm64.tar.gz, kit_1.2.3_darwin_amd64.tar.gz to v1.2.3",
		},
		{
			name: "tap",
			arrange: func(t *testing.T, b *bench) {
				t.Helper()
				preparedAndTagged(t, b)
				ran("github-release 1.2.3")(t, b)
			},
			args: "tap 1.2.3", wantSaid: "Pushed Formula/kit.rb at 1.2.3 to the tap, git@github.com:example/homebrew-tap.git.",
		},
		{
			name: "testflight", project: &ferry, args: "testflight 1.2.3",
			arrange: func(t *testing.T, b *bench) {
				t.Helper()
				preparedAndTagged(t, b)
				b.s.Process(ferryBuild(), processedOnASecondLook()...)
			},
			wantSaid: "App Store Connect has processed Ferry 1.2.3, build " + buildNumber + ": it's on TestFlight.",
		},
		{name: "version", args: "version", wantOut: "press version " + buildinfo.Version + "\n"},
		{name: "help", args: "help", wantOut: readFile(t, filepath.Join("testdata", "help", "press.golden"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				p := projectNamed(t, "kit", 2)
				if tt.project != nil {
					p = *tt.project
				}
				p.on(t, b)
				if tt.arrange != nil {
					tt.arrange(t, b)
				}

				code, stdout, stderr := b.press(t.Context(), strings.Fields(tt.args)...)

				said := strings.Split(stderr, "\n")
				if code != 0 || (tt.wantSaid != "" && !slices.Contains(said, tt.wantSaid)) || stdout != tt.wantOut {
					t.Errorf("press %s = %d, printing %q, saying\n%s\nwant 0, printing %q, saying %q among it", tt.args, code, stdout, stderr, tt.wantOut, tt.wantSaid)
				}
			})
		})
	}
}

func TestCLI_ABrokenProcessesTomlFailsOnlyWhatReadsIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args     string
		arrange  func(t *testing.T, b *bench)
		wantCode int
	}{
		{args: "sign --dev build", arrange: laysKitApp, wantCode: 0},
		{args: "build 1.2.3", wantCode: 0},
		{args: "check", wantCode: 3},
		{args: "run prepare 1.2.3", wantCode: 3},
		{args: "github-release 1.2.3", wantCode: 3},
		{args: "tap 1.2.3", wantCode: 3},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				writeFile(t, filepath.Join(b.m.Home, ".config", "press", "processes.toml"), "schema = 2\n[go-tool]\nprepare = []\n")
				if tt.arrange != nil {
					tt.arrange(t, b)
				}

				code, _, stderr := b.press(t.Context(), strings.Fields(tt.args)...)

				broken := strings.Contains(stderr, "go-tool.prepare holds no block")
				if code != tt.wantCode || broken != (tt.wantCode != 0) {
					t.Errorf("press %s with a broken processes.toml = %d, saying\n%s\nwant %d, refused for it only where it reads it", tt.args, code, stderr, tt.wantCode)
				}
			})
		})
	}
}

// ran runs press with each of lines, its arguments, each to exit 0.
func ran(lines ...string) func(t *testing.T, b *bench) {
	return func(t *testing.T, b *bench) {
		t.Helper()
		for _, line := range lines {
			if code, _, stderr := b.press(t.Context(), strings.Fields(line)...); code != 0 {
				t.Fatalf("press %s = %d, saying\n%s", line, code, stderr)
			}
		}
	}
}

// preparedAndTagged has press run prepare 1.2.3, then the release tool tag it.
func preparedAndTagged(t *testing.T, b *bench) {
	t.Helper()
	ran("run prepare 1.2.3")(t, b)
	b.tagged(t)
}

// tagsV1 has kit's repository tag v1.0.0 at the commit HEAD names.
func tagsV1(_ *testing.T, b *bench) { b.m.Repo.Tags["v1.0.0"] = fakemac.Commit }

// laysKitApp has kit's checkout hold kit.app, built unsigned, in build.
func laysKitApp(t *testing.T, b *bench) {
	t.Helper()
	if err := app(filepath.Join(b.m.Repo.Root, "build", "kit.app"), "com.example.kit", "1.2.3"); err != nil {
		t.Fatal(err)
	}
}

// signsAFolder has kit.app, in the checkout's build, signed for the Mac
// alone.
func signsAFolder(t *testing.T, b *bench) {
	t.Helper()
	laysKitApp(t, b)
	ran("sign --dev build")(t, b)
}
