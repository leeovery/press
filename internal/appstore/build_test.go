package appstore_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
	"github.com/leeovery/press/internal/xcode"
)

// build runs press archive of version, as the pipeline runs it alone: its
// check items first, in a worktree of HEAD given its declared files.
func build(t *testing.T, j *job.Job, version string) error {
	t.Helper()
	j.Version = version
	return pipeline.Alone(t.Context(), j, config.BlockArchive)
}

// archived is what the archive the build of j made says it holds.
func archived(t *testing.T, m *fakemac.Mac, j *job.Job) xcode.Info {
	t.Helper()
	info, err := xcode.ReadInfo(t.Context(), m, filepath.Join(j.Work.Dist, "Ferry.xcarchive"))
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestBuild_ArchivesInAWorktreeWithTheDeclaredFiles(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)

	if err := build(t, j, "1.2.3"); err != nil {
		t.Fatalf("build 1.2.3 error = %v", err)
	}

	archives := commandsOf(m, "xcodebuild", "archive")
	if len(archives) != 1 || archives[0].Dir != j.Work.Tree {
		t.Fatalf("the build archived %v, want once, in the worktree %s", archives, j.Work.Tree)
	}
	if got := archived(t, m, j).App.Team; got != fakemac.Team {
		t.Errorf("the archive's team is %q, want %s, as the worktree's copy of Config/Local.xcconfig sets it", got, fakemac.Team)
	}
	for _, name := range []string{"Ferry.xcarchive", "Ferry.ipa"} {
		if !exists(filepath.Join(j.Work.Dist, name)) {
			t.Errorf("the build left no %s in %s", name, j.Work.Dist)
		}
	}
}

func TestBuild_TheArchiveSignsFromTheSigningKeychain(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)

	if err := build(t, j, "1.2.3"); err != nil {
		t.Fatalf("build 1.2.3 error = %v", err)
	}

	w := j.Work
	want := []string{
		"xcodebuild", "archive",
		"-project", "Ferry.xcodeproj",
		"-scheme", "Ferry",
		"-configuration", "Release",
		"-destination", "generic/platform=iOS",
		"-archivePath", filepath.Join(w.Dist, "Ferry.xcarchive"),
		"-derivedDataPath", w.Derived,
		"-clonedSourcePackagesDirPath", filepath.Join(j.Machine.Cache, "Ferry", "packages"),
		"MARKETING_VERSION=1.2.3",
		"CURRENT_PROJECT_VERSION=" + number,
		"OTHER_CODE_SIGN_FLAGS=$(inherited) --keychain " + m.Keychain.Path,
		"-allowProvisioningUpdates",
		"-authenticationKeyPath", s.Key.Path,
		"-authenticationKeyID", "KEY1234567",
		"-authenticationKeyIssuerID", "00000000-0000-0000-0000-000000000000",
		"-quiet",
	}
	if got := argvsOf(m, "xcodebuild", "archive"); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("the build archived with\n%q\nwant\n%q", got, want)
	}
}

func TestBuild_TheArchivesSignerIsTheIdentityTheCheckTried(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)

	if err := build(t, j, "1.2.3"); err != nil {
		t.Fatalf("build 1.2.3 error = %v", err)
	}

	trials := argvsOf(m, "codesign", "--force", "--timestamp=none")
	extracted := argvsOf(m, "codesign", "-d")
	app := filepath.Join(j.Work.Dist, "Ferry.xcarchive", "Products", "Applications", "Ferry.app")
	if len(trials) != 1 || !slices.Contains(trials[0], fakemac.DevelopmentSHA1) {
		t.Errorf("the check signed %q, want one trial with %s", trials, fakemac.DevelopmentSHA1)
	}
	if len(extracted) != 1 || extracted[0][len(extracted[0])-1] != app || !strings.HasPrefix(extracted[0][2], "--extract-certificates="+filepath.Join(j.Work.Temp, "certificates-")) {
		t.Errorf("the build read the certificates with %q, want those of %s extracted into the work folder's temp", extracted, app)
	}
}

func TestBuild_ASignerOtherThanTheChecksFails(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.Xcode.Signer = &fakemac.Identity{SHA1: fakemac.LoginDevelopmentSHA1, Name: fakemac.DevelopmentName, Team: fakemac.Team}
	j, out := newJob(t, m, s, nil)

	err := build(t, j, "1.2.3")

	refusedWith(t, err,
		"Ferry.xcarchive is signed with another key than Apple Development: Someone (FGHIJ67890), which press check tried in the signing keychain: its certificate's SHA-1 is "+fakemac.LoginDevelopmentSHA1+", not "+fakemac.DevelopmentSHA1,
		"keep that identity in the signing keychain, and no other of its name in any keychain, as Xcode can take one in its place; "+signingFix)
	if archive := filepath.Join(j.Work.Dist, "Ferry.xcarchive"); exists(archive) || !out.has("Removed "+archive+", which press won't keep") {
		t.Error("an archive another key signed is still there to keep, or its removal unsaid")
	}
}

func TestBuild_TheArchiveCarriesThePlainVersionAndTheBuildNumber(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)

	if err := build(t, j, "1.2.3-rc.1"); err != nil {
		t.Fatalf("build 1.2.3-rc.1 error = %v", err)
	}

	app := archived(t, m, j).App
	state, err := j.Work.Load()
	if err != nil {
		t.Fatal(err)
	}
	if app.Version != "1.2.3" || app.Build != number || state.Version != "1.2.3-rc.1" || state.BuildNumber != number {
		t.Errorf("a build of 1.2.3-rc.1 archived %s, build %s, its state %+v, want 1.2.3, build %s, the local time, in a state of 1.2.3-rc.1", app.Version, app.Build, state, number)
	}
}

func TestBuild_ATestBuildHasTheProjectsVersionANewNumberAndNoTag(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	j, _ := newJob(t, m, s, nil)

	if err := build(t, j, ""); err != nil {
		t.Fatalf("build error = %v", err)
	}

	app := archived(t, m, j).App
	if j.Version != "1.2" || j.Tag != "" || app.Version != "1.2" || app.Build != number {
		t.Errorf("a test build = version %q, tag %q, archived %s build %s, want the project's 1.2, no tag, build %s", j.Version, j.Tag, app.Version, app.Build, number)
	}
}

func TestBuild_AnArchiveUnlikeWhatPressAskedForFailsAndGoes(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.Xcode.Projects["Ferry.xcodeproj"].Targets[0].Build = "7"
	j, out := newJob(t, m, s, nil)

	err := build(t, j, "1.2.3")

	refusedWith(t, err,
		"Ferry.xcarchive holds an app press didn't ask for: its CFBundleVersion is 7, not "+number,
		"the app's Info.plist takes its identifier, version and build number from $(PRODUCT_BUNDLE_IDENTIFIER), $(MARKETING_VERSION) and $(CURRENT_PROJECT_VERSION), which press archives with")
	if archive := filepath.Join(j.Work.Dist, "Ferry.xcarchive"); exists(archive) || !out.has("Removed "+archive+", which press won't keep") {
		t.Error("an archive unlike what press asked for is still there to keep, or its removal unsaid")
	}
}

func TestBuild_AGenericArchiveIsRefusedAsHoldingNoApp(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.On(fakemac.Argv("xcodebuild", "archive"), func(c runner.Command) runner.Result {
		path := c.Args[slices.Index(c.Args, "-archivePath")+1]
		if err := os.MkdirAll(filepath.Join(path, "Products", "usr", "local", "lib"), 0o755); err != nil {
			t.Error(err)
		}
		if err := fakemac.WritePlist(filepath.Join(path, "Info.plist"), map[string]any{"ArchiveVersion": 2, "Name": "Ferry", "SchemeName": "Ferry"}); err != nil {
			t.Error(err)
		}
		return runner.Result{}
	})
	j, out := newJob(t, m, s, nil)

	err := build(t, j, "1.2.3")

	refusedWith(t, err, "Ferry.xcarchive holds no app: its Info.plist has no ApplicationPath", noAppFix)
	if archive := filepath.Join(j.Work.Dist, "Ferry.xcarchive"); exists(archive) || !out.has("Removed "+archive+", which press won't keep") {
		t.Error("a generic archive is still there to keep, or its removal unsaid")
	}
}

func TestBuild_CloudSigningWithoutAdminAccessSaysSo(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.Xcode.AppManager = true
	j, _ := newJob(t, m, s, nil)

	err := build(t, j, "1.2.3")

	refusedWith(t, err,
		"exporting Ferry.xcarchive failed: error: exportArchive: Cloud signing permission error\nError Domain=IDEDistributionSigningAssetStepErrorDomain Code=0 \"Cloud signing permission error\" UserInfo={NSLocalizedDescription=Cloud signing permission error, NSLocalizedRecoverySuggestion=You haven't been given access to cloud-managed distribution certificates. Please contact your team's Account Holder or an Admin.}",
		"Xcode's cloud signing makes the distribution certificate, which needs the App Store Connect key to have Admin access: App Manager isn't enough")
}

func TestBuild_AV1ProjectArchivesTheCheckoutAndRefusesARef(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferryV1)
	j, _ := newJob(t, m, s, nil)

	if err := build(t, j, "1.2.3"); err != nil {
		t.Fatalf("build 1.2.3 of a schema 1 project error = %v", err)
	}
	archives := commandsOf(m, "xcodebuild", "archive")
	if len(archives) != 1 || archives[0].Dir != m.Repo.Root || len(argvsOf(m, "git", "worktree", "add")) != 0 {
		t.Errorf("a schema 1 build archived %v, made worktrees %q, want the checkout archived, %s, and none made", archives, argvsOf(m, "git", "worktree", "add"), m.Repo.Root)
	}

	m.Repo.Tags["v1.0.0"] = fakemac.Commit
	j.Ref = "v1.0.0"
	err := build(t, j, "1.0.0")
	refusedWith(t, err, "an App Store project is archived from the checkout, where its gitignored settings are, so not from v1.0.0", "check out v1.0.0, then run press there")
}

func TestBuild_ACheckoutChangedDuringTheArchiveFails(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferry)
	m.On(fakemac.Argv("xcodebuild", "archive"), func(c runner.Command) runner.Result {
		m.Repo.Dirty = true
		return m.Simulate(c)
	})
	j, _ := newJob(t, m, s, nil)

	err := build(t, j, "1.2.3")

	refusedWith(t, err, "the checkout changed during the release of aaaaaaa: the tag would hold changes press didn't build", "undo, remove or commit them, or have git ignore them, then release again")
}

func TestBuild_TheBuildNumberIsTheStatesElseOneStampedAndSaved(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		saved string
		want  string
	}{
		{name: "the state's", saved: "2611250800", want: "2611250800"},
		{name: "none in the state", want: number},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferryV1)
			j, _ := newJob(t, m, s, nil)
			use(t, j, ferryV1)
			j.Version, j.Commit = "1.2.3", fakemac.Commit
			for _, dir := range []string{j.Work.Dist, j.Work.Temp} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := j.Work.Save(work.State{Version: "1.2.3", Commit: fakemac.Commit, Ref: "HEAD", Head: true, BuildNumber: tt.saved}); err != nil {
				t.Fatal(err)
			}

			if err := appstore.Build(t.Context(), j); err != nil {
				t.Fatalf("Build() error = %v", err)
			}

			state, err := j.Work.Load()
			if err != nil {
				t.Fatal(err)
			}
			if got := archived(t, m, j).App.Build; got != tt.want || state.BuildNumber != tt.want {
				t.Errorf("Build() of a state numbered %q archived build %s, saved %q, want %s in both", tt.saved, got, state.BuildNumber, tt.want)
			}
		})
	}
}

func TestArchive_ReadsTheSettingsOnceAFolderAndTheAppOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		version string
		run     func(context.Context, *job.Job) error
	}{
		{
			name: "the build workflow of a release", version: "1.2.3",
			run: func(ctx context.Context, j *job.Job) error { return pipeline.Run(ctx, j, "prepare") },
		},
		{
			name: "archive alone, a test build of the project's own version",
			run:  func(ctx context.Context, j *job.Job) error { return pipeline.Alone(ctx, j, config.BlockArchive) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferry)
			j, _ := newJob(t, m, s, nil)
			j.Version = tt.version

			if err := tt.run(t.Context(), j); err != nil {
				t.Fatalf("%s error = %v", tt.name, err)
			}

			var read []string
			for _, c := range commandsOf(m, "xcodebuild", "-showBuildSettings") {
				read = append(read, c.Dir)
			}
			apps := slices.DeleteFunc(s.Paths(), func(p string) bool { return !strings.HasPrefix(p, "apps?") })
			if want := []string{m.Repo.Root, j.Work.Tree}; !slices.Equal(read, want) || len(apps) != 1 {
				t.Errorf("%s read the settings in %q and asked for the app %q, want them read once in the checkout, for the check, then once in the worktree, for the build, and the app asked for once", tt.name, read, apps)
			}
		})
	}
}
