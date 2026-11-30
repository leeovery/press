package release_test

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/release"
	"github.com/leeovery/press/internal/runner"
)

// rebuilder is a rebuild that notes the job it builds, and whether it
// could take the work folder, then keeps a release of the tag's commit, as
// a rebuild of the tag would, its archives saying they're rebuilt; or fails
// with fail.
type rebuilder struct {
	t       *testing.T
	ran     int
	project config.Project
	took    error
	fail    error
	// from is the commit the build is kept as built from: the tag's where
	// it's "".
	from string
}

func (r *rebuilder) rebuild(_ context.Context, j *job.Job) error {
	r.ran++
	r.project = j.Project
	release, err := j.Work.Take(j.Holds, j.PID, j.Alive, j.Log.Say)
	r.took = err
	if err == nil {
		release()
	}
	if r.fail != nil {
		return r.fail
	}
	keepRelease(r.t, j, cmp.Or(r.from, tagCommit), "rebuilt")
	return nil
}

// uploaded is each argv of gh release upload run.
func uploaded(m *fakemac.Mac) [][]string {
	return slices.DeleteFunc(m.Argvs("gh"), func(argv []string) bool { return argv[1] != "release" || argv[2] != "upload" })
}

func TestUpload_UploadsTheKeptReleaseAndChecksEachIsListed(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := uploadJob(t, m, releaseKit)
	keepRelease(t, j, fakemac.Commit, "built")
	m.Releases.Make("v1.2.3")
	rb := &rebuilder{t: t}

	if err := release.Upload(t.Context(), j, rb.rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	kept := j.Work.Kept("1.2.3")
	names := []string{"kit_1.2.3_checksums.txt", "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"}
	want := []string{"gh", "release", "upload", "-R", "example/example", "v1.2.3"}
	for _, name := range names {
		want = append(want, filepath.Join(kept, name))
	}
	if got := uploaded(m); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("Upload() ran %q, want %q", got, want)
	}
	if got := m.Argvs("gh"); !slices.Equal(got[len(got)-1], []string{"gh", "api", "repos/example/example/releases/tags/v1.2.3"}) {
		t.Errorf("Upload() ran gh %q, want the release read after the upload", got)
	}
	for _, name := range names {
		if got, want := m.Releases.Made["v1.2.3"][name], size(t, filepath.Join(kept, name)); got != want {
			t.Errorf("v1.2.3 holds %s at %d bytes, want %d", name, got, want)
		}
	}
	if got := lines(said); !slices.Equal(got, []string{"Uploaded " + strings.Join(names, ", ") + " to v1.2.3"}) {
		t.Errorf("Upload() said %q", got)
	}
	if rb.ran != 0 {
		t.Errorf("Upload() of a kept release that fits built it again")
	}
	if j.Published == nil || j.Published.Commit != fakemac.Commit {
		t.Errorf("Upload() handed on %+v, want the kept release, of %s, for tap", j.Published, fakemac.Commit)
	}
}

func TestUpload_ASizeGitHubListsOtherwiseFails(t *testing.T) {
	t.Parallel()
	finish := "press run publish 1.2.3, run again, finishes the release"
	deleteArm := "where it's to go, gh release delete-asset v1.2.3 kit_1.2.3_darwin_arm64.tar.gz -R example/example, then press run publish 1.2.3"
	tests := []struct {
		name    string
		project string
		listed  string
		want    string
		wantFix string
	}{
		{
			name:    "another size",
			listed:  `{"assets":[{"name":"kit_1.2.3_checksums.txt","size":192,"state":"uploaded"},{"name":"kit_1.2.3_darwin_arm64.tar.gz","size":3,"state":"uploaded"},{"name":"kit_1.2.3_darwin_amd64.tar.gz","size":36,"state":"uploaded"}]}`,
			want:    "GitHub lists kit_1.2.3_darwin_arm64.tar.gz on v1.2.3 as 3, not 36 bytes",
			wantFix: deleteArm,
		},
		{
			name:    "another size, and no checksums",
			project: noChecksums,
			listed:  `{"assets":[{"name":"kit_1.2.3_darwin_arm64.tar.gz","size":3,"state":"uploaded"},{"name":"kit_1.2.3_darwin_amd64.tar.gz","size":36,"state":"uploaded"}]}`,
			want:    "GitHub lists kit_1.2.3_darwin_arm64.tar.gz on v1.2.3 as 3, not 36 bytes",
			wantFix: deleteArm,
		},
		{
			name:    "missing",
			listed:  `{"assets":[{"name":"kit_1.2.3_checksums.txt","size":192,"state":"uploaded"}]}`,
			want:    "GitHub lists kit_1.2.3_darwin_arm64.tar.gz on v1.2.3 as missing, not 36 bytes",
			wantFix: finish,
		},
		{
			name:    "not finished",
			listed:  `{"assets":[{"name":"kit_1.2.3_checksums.txt","size":192,"state":"uploaded"},{"name":"kit_1.2.3_darwin_arm64.tar.gz","size":36,"state":"open"},{"name":"kit_1.2.3_darwin_amd64.tar.gz","size":36,"state":"uploaded"}]}`,
			want:    "GitHub lists kit_1.2.3_darwin_arm64.tar.gz on v1.2.3 as open, an upload not finished",
			wantFix: finish,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := uploadJob(t, m, cmp.Or(tt.project, releaseKit))
			keepRelease(t, j, fakemac.Commit, "built")
			m.Releases.Make("v1.2.3")
			afterTheUpload := func(c runner.Command) bool { return fakemac.Argv("gh", "api")(c) && len(uploaded(m)) > 0 }
			m.On(afterTheUpload, fakemac.Gives(runner.Result{Stdout: tt.listed}))

			err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild)

			refused(t, err, tt.want, tt.wantFix)
			if j.Published != nil {
				t.Errorf("Upload() handed on a release GitHub doesn't list whole")
			}
		})
	}
}

func TestUpload_AFailedUploadSaysHowToFinish(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	keepRelease(t, j, fakemac.Commit, "built")
	m.Releases.Make("v1.2.3")
	m.On(fakemac.Argv("gh", "release", "upload"), fakemac.Gives(runner.Result{Code: 1, Stderr: "HTTP 502: Bad Gateway\n"}))

	err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild)

	refused(t, err, "gh couldn't upload to v1.2.3: HTTP 502: Bad Gateway", "press run publish 1.2.3, run again, finishes the release")
}

func TestUpload_AKeptFileGoneOnceUploadedSaysHowToFinish(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	keepRelease(t, j, fakemac.Commit, "built")
	m.Releases.Make("v1.2.3")
	gone := filepath.Join(j.Work.Kept("1.2.3"), "kit_1.2.3_checksums.txt")
	m.On(fakemac.Argv("gh", "release", "upload"), func(c runner.Command) runner.Result {
		r := m.Simulate(c)
		remove(t, j.Work.Kept("1.2.3"), "kit_1.2.3_checksums.txt")
		return r
	})

	err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild)

	refused(t, err, "read what's kept: stat "+gone+": no such file or directory", "press run publish 1.2.3, run again, finishes the release")
}

func TestUpload_DryRunSendsAndUploadsNothing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := uploadJob(t, m, releaseKit)
	j.DryRun = true
	keepRelease(t, j, fakemac.Commit, "built")
	m.Releases.Make("v1.2.3")
	arm, err := os.ReadFile(filepath.Join(j.Work.Kept("1.2.3"), "kit_1.2.3_darwin_arm64.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	m.Releases.Put("v1.2.3", "kit_1.2.3_darwin_arm64.tar.gz", arm)
	before := m.State()

	if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	if got := uploaded(m); len(got) != 0 || m.State() != before {
		t.Errorf("Upload() under --dry-run ran %q, changing the Mac", got)
	}
	want := []string{
		"Would upload to v1.2.3:",
		"  kit_1.2.3_checksums.txt  192",
		"  kit_1.2.3_darwin_arm64.tar.gz is on v1.2.3 already, as kept",
		"  kit_1.2.3_darwin_amd64.tar.gz  36",
	}
	if got := lines(said); !slices.Equal(got, want) {
		t.Errorf("Upload() under --dry-run said\n%q\nwant\n%q", got, want)
	}
	if j.Published == nil || j.Published.Commit != fakemac.Commit {
		t.Errorf("Upload() under --dry-run handed on %+v, want the kept release, of %s", j.Published, fakemac.Commit)
	}
}

func TestUpload_DryRunOfACheckBuildWithNoTag(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := uploadJob(t, m, releaseKit)
	delete(m.Repo.Tags, "v1.2.3")
	j.Commit, j.DryRun = "", true
	keepRelease(t, j, fakemac.Commit, "built")

	if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	want := []string{
		"v1.2.3 isn't tagged, so this says only what press would upload once it is.",
		"Would upload to v1.2.3:",
		"  kit_1.2.3_checksums.txt  192",
		"  kit_1.2.3_darwin_arm64.tar.gz  36",
		"  kit_1.2.3_darwin_amd64.tar.gz  36",
	}
	if got := lines(said); !slices.Equal(got, want) {
		t.Errorf("Upload() of a check build said\n%q\nwant\n%q", got, want)
	}
	if got := m.Argvs("gh"); len(got) != 0 {
		t.Errorf("Upload() of a check build with no tag ran %q, want gh unasked", got)
	}
	if j.Published == nil || j.Published.Commit != fakemac.Commit {
		t.Errorf("Upload() of a check build handed on %+v, want the kept release, of %s", j.Published, fakemac.Commit)
	}
}

func TestUpload_DryRunOfATagWithNoReleaseYet(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := uploadJob(t, m, releaseKit)
	j.DryRun = true
	keepRelease(t, j, strings.Repeat("c", 40), "built")

	if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	if got := lines(said)[0]; got != "v1.2.3 has no GitHub release, so this says only what press would upload once it is." {
		t.Errorf("Upload() of a tag with no release said first %q", got)
	}
}

func TestUpload_DryRunOfACheckBuildWithNothingKept(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	delete(m.Repo.Tags, "v1.2.3")
	j.Commit, j.DryRun = "", true

	err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild)

	refused(t, err, "nothing kept to upload, as "+j.Work.Kept("1.2.3")+" has no commit", "press run prepare 1.2.3 builds and keeps it")
	if j.Published != nil {
		t.Errorf("Upload() with nothing kept handed on %+v", j.Published)
	}
}

func TestUpload_AKeptReleaseThatDoesntFitIsBuiltAgainFromTheTag(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := uploadJob(t, m, releaseKit)
	elsewhere := m.Repo.Child(fakemac.Commit, strings.Repeat("c", 40), map[string]string{})
	keepRelease(t, j, elsewhere, "built")
	m.Releases.Make("v1.2.3")
	rb := &rebuilder{t: t}

	if err := release.Upload(t.Context(), j, rb.rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	if rb.ran != 1 || rb.took != nil {
		t.Fatalf("Upload() built the tag again %d times, taking the work folder: %v; want once, the folder free", rb.ran, rb.took)
	}
	if got := lines(said)[0]; got != "Building v1.2.3 again, as "+elsewhere+", the commit built, isn't under v1.2.3." {
		t.Errorf("Upload() said first %q, want why it builds the tag again", got)
	}
	rebuilt := size(t, filepath.Join(j.Work.Kept("1.2.3"), "kit_1.2.3_darwin_arm64.tar.gz"))
	if got := m.Releases.Made["v1.2.3"]["kit_1.2.3_darwin_arm64.tar.gz"]; got != rebuilt {
		t.Errorf("Upload() uploaded the arm64 archive at %d bytes, want the rebuilt one's, %d", got, rebuilt)
	}
}

func TestUpload_RebuildsAV1TagWithItsV1Config(t *testing.T) {
	t.Parallel()
	const v1 = `name = "kit"

[binary]
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -o {out} ./cmd/kit"
version = "kit version {version}"

[package]
name = "kit-{version}-{os}-{arch}.tar.gz"
checksums = "kit-{version}-sums.txt"

[tap]
kind = "formula"
`
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, v1)
	m.Releases.Make("v1.2.3")
	rb := &rebuilder{t: t}

	if err := release.Upload(t.Context(), j, rb.rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	if rb.ran != 1 || rb.project.Schema != 1 || rb.project.Source != "v1.2.3:.press.toml" {
		t.Errorf("Upload() built v1.2.3 again %d times, with schema %d from %s, want once, with schema 1 from v1.2.3:.press.toml", rb.ran, rb.project.Schema, rb.project.Source)
	}
	if got := slices.Sorted(maps.Keys(m.Releases.Made["v1.2.3"])); !slices.Equal(got, []string{"kit-1.2.3-darwin-amd64.tar.gz", "kit-1.2.3-darwin-arm64.tar.gz", "kit-1.2.3-sums.txt"}) {
		t.Errorf("Upload() uploaded %q, want the v1 config's names", got)
	}
}

func TestUpload_ATagWithNoConfigCantBeBuiltAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		dryRun bool
	}{
		{name: "uploading", dryRun: false},
		{name: "under --dry-run", dryRun: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := uploadJob(t, m, releaseKit)
			j.Commit, j.DryRun = "", tt.dryRun
			m.Releases.Make("v1.2.3")
			rb := &rebuilder{t: t}

			err := release.Upload(t.Context(), j, rb.rebuild)

			refused(t, err, "nothing kept fits v1.2.3, as "+j.Work.Kept("1.2.3")+" has no commit, and v1.2.3 has no .press.toml, so press can't build it again", "")
			if rb.ran != 0 {
				t.Errorf("Upload() built again a tag holding no config")
			}
		})
	}
}

func TestUpload_ARebuildThatDoesntFitTheTagIsRefusedUploadingNothing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	m.Releases.Make("v1.2.3")
	elsewhere := m.Repo.Child(fakemac.Commit, strings.Repeat("c", 40), map[string]string{})
	rb := &rebuilder{t: t, from: elsewhere}

	err := release.Upload(t.Context(), j, rb.rebuild)

	refused(t, err, "what press built again of v1.2.3 doesn't fit it either, as "+elsewhere+", the commit built, isn't under v1.2.3",
		"check v1.2.3 still names the commit to release (git show -s v1.2.3), as it may have moved while press built it; then press run publish 1.2.3, run again, builds it again")
	if rb.ran != 1 || len(uploaded(m)) != 0 {
		t.Errorf("Upload() built again %d times, then uploaded %q; want once, then nothing", rb.ran, uploaded(m))
	}
}

func TestUpload_ARebuildFailingSaysHowToFinish(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	m.Releases.Make("v1.2.3")
	rb := &rebuilder{t: t, fail: &failure.Error{Kind: failure.KindWaiting, What: "Apple is still notarising", Fix: "xcrun notarytool wait sub-1"}}

	err := release.Upload(t.Context(), j, rb.rebuild)

	refused(t, err, "build v1.2.3 again: Apple is still notarising", "xcrun notarytool wait sub-1; then press run publish 1.2.3, run again, finishes the release")
	if got := failure.ExitCode(err); got != 4 {
		t.Errorf("Upload() with the rebuild waiting exits %d, want 4", got)
	}
	if len(uploaded(m)) != 0 {
		t.Errorf("Upload() uploaded what a failed rebuild left")
	}
}

func TestUpload_ADryRunThatWouldBuildAgainSaysOnlyTheNames(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := uploadJob(t, m, releaseKit)
	j.DryRun = true
	m.Releases.Make("v1.2.3")
	rb := &rebuilder{t: t}

	if err := release.Upload(t.Context(), j, rb.rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	want := []string{
		"Would build v1.2.3 again, as " + j.Work.Kept("1.2.3") + " has no commit.",
		"Would upload to v1.2.3, once built:",
		"  kit_1.2.3_checksums.txt",
		"  kit_1.2.3_darwin_arm64.tar.gz",
		"  kit_1.2.3_darwin_amd64.tar.gz",
	}
	if got := lines(said); !slices.Equal(got, want) {
		t.Errorf("Upload() under --dry-run said\n%q\nwant\n%q", got, want)
	}
	if rb.ran != 0 || len(uploaded(m)) != 0 {
		t.Errorf("Upload() under --dry-run built %d times, uploaded %d", rb.ran, len(uploaded(m)))
	}
	if j.Published == nil || j.Published.Commit != tagCommit {
		t.Fatalf("Upload() under --dry-run handed on %+v, want the tag's commit, %s, which a rebuild builds", j.Published, tagCommit)
	}
	if sum, err := j.Published.Sum("kit_1.2.3_darwin_arm64.tar.gz"); err != nil || sum != "<sha256>" {
		t.Errorf("Upload() under --dry-run handed on the sum %q, %v, want a placeholder: the rebuilt archives' sums aren't known", sum, err)
	}
}

func TestUpload_NoReleaseSaysHowToMakeIt(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	keepRelease(t, j, fakemac.Commit, "built")

	err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild)

	refused(t, err, "gh finds no GitHub release v1.2.3, which the release tool makes as it tags", "make it, as gh release create v1.2.3 --verify-tag -R example/example, then press run publish 1.2.3; if GitHub has it already, gh auth status says whether gh is signed in")
}

func TestUpload_RefusesAnUntaggedReleaseBeforeBuildingAgain(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	delete(m.Repo.Tags, "v1.2.3")
	j.Commit = ""
	rb := &rebuilder{t: t}

	err := release.Upload(t.Context(), j, rb.rebuild)

	refused(t, err, "no tag v1.2.3: press publishes a tagged release", "fetch the tags (git fetch --tags), or name a version that's tagged; a release tagged before .press.toml's tag pattern changed publishes from a checkout of its tag")
	if rb.ran != 0 {
		t.Errorf("Upload() of an untagged release built it again")
	}
}

func TestUpload_NeedsNoTapInTheAccount(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"1.2.3", "1.2.3-rc.1"} {
		t.Run(v, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := uploadJob(t, m, releaseKit)
			m.Repo.Tags["v"+v] = tagCommit
			j.Account.Tap, j.Version, j.Tag = nil, v, "v"+v
			keepRelease(t, j, fakemac.Commit, "built")
			m.Releases.Make("v" + v)

			if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
				t.Errorf("Upload() of %s with no tap in the account = %v, want it uploaded: the tap block needs the tap", v, err)
			}
		})
	}
}

func TestUpload_HandsTheKeptReleaseOnOnceItsUploaded(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	keepRelease(t, j, fakemac.Commit, "built")
	m.Releases.Make("v1.2.3")

	if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	if j.Published == nil || j.Published.Commit != fakemac.Commit || len(m.Releases.Made["v1.2.3"]) != 3 {
		t.Fatalf("Upload() handed on %+v, the release holding %v, want the kept release's, %s, uploaded", j.Published, m.Releases.Made["v1.2.3"], fakemac.Commit)
	}
	kept := j.Work.Kept("1.2.3")
	for _, name := range []string{"kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"} {
		want, err := archive.SHA256(filepath.Join(kept, name))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := j.Published.Sum(name); err != nil || got != want {
			t.Errorf("Upload() handed on the sum of %s as %q, %v, want what's kept's, %s", name, got, err, want)
		}
	}
}

func TestUpload_NoTapOutputHandsNothingOn(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, strings.TrimSuffix(releaseKit, "[output.formula]\n"))
	keepRelease(t, j, fakemac.Commit, "built")
	m.Releases.Make("v1.2.3")

	if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	if j.Published != nil {
		t.Errorf("Upload() of a project with no tap output handed on %+v", j.Published)
	}
}

func TestGitHubRelease_NamesTheRepositoryFromOrigin(t *testing.T) {
	t.Parallel()
	for _, origin := range []string{"git@github.com:example/kit.git", "ssh://git@github.com/example/kit", "https://github.com/example/kit.git"} {
		t.Run(origin, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Repo.Origin, m.Releases.Repo = origin, "example/kit"
			j, _ := uploadJob(t, m, releaseKit)
			keepRelease(t, j, fakemac.Commit, "built")
			m.Releases.Make("v1.2.3")

			if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
				t.Fatalf("Upload() with origin %s error = %v", origin, err)
			}

			for _, argv := range m.Argvs("gh") {
				released := argv[1] == "release" && slices.Equal(argv[3:5], []string{"-R", "example/kit"})
				asked := argv[1] == "api" && strings.HasPrefix(argv[2], "repos/example/kit/")
				if !released && !asked {
					t.Errorf("Upload() with origin %s ran %q, want example/kit named", origin, argv)
				}
			}
			if len(m.Releases.Made["v1.2.3"]) != 3 {
				t.Errorf("Upload() with origin %s left example/kit's v1.2.3 holding %v, want the release", origin, m.Releases.Made["v1.2.3"])
			}
		})
	}
}

func TestGitHubRelease_RefusesARemoteNotOnGitHub(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, origin, what, fix string
	}{
		{
			name:   "another host",
			origin: "https://token@gitlab.example.com/example/kit.git",
			what:   "press publishes to GitHub; origin is https://gitlab.example.com/example/kit.git",
			fix:    "point origin at the project's GitHub repository, as git remote set-url origin git@github.com:<owner>/<name>.git",
		},
		{
			name:   "an ssh host alias",
			origin: "git@github-work:example/kit.git",
			what:   "origin is git@github-work:example/kit.git, which names no repository on GitHub, so press can't tell which the release is in",
			fix:    "give origin as GitHub's own URL, not an ssh host alias, as git remote set-url origin git@github.com:<owner>/<name>.git",
		},
		{
			name: "no origin",
			what: " has no remote origin, so press can't tell which GitHub repository the release is in",
			fix:  "add it, as git remote add origin git@github.com:<owner>/<name>.git",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Repo.Origin = tt.origin
			j, _ := uploadJob(t, m, releaseKit)
			keepRelease(t, j, fakemac.Commit, "built")
			m.Releases.Make("v1.2.3")

			err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild)

			what := tt.what
			if tt.origin == "" {
				what = m.Repo.Root + what
			}
			refused(t, err, what, tt.fix)
			if got := m.Argvs("gh"); len(got) != 0 {
				t.Errorf("Upload() with origin %q ran %q, want gh unasked", tt.origin, got)
			}
		})
	}
}

// refused fails t unless err is press's failure saying what, with fix.
func refused(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}
