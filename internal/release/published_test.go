package release_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/release"
	"github.com/leeovery/press/internal/runner"
)

// noChecksums is releaseKit shipping no checksums file: each archive's
// sum is its own.
var noChecksums = strings.Replace(releaseKit, "checksums = \"kit_{version}_checksums.txt\"\n", "", 1)

// publish has v1.2.3's release serve a build of builtBy, as another Mac's
// upload left it: its archives, and its checksums where the project ships
// them, but those named in leaveOut. It gives each archive's sum.
func publish(t *testing.T, m *fakemac.Mac, j *job.Job, builtBy string, leaveOut ...string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	var names []string
	for _, a := range j.Project.Archives(j.Version) {
		writeFile(t, filepath.Join(dir, a.Name), builtBy+" "+a.Name+"\n")
		names = append(names, a.Name)
	}
	if checksums := j.Project.ChecksumsName(j.Version); checksums != "" {
		writeSums(t, dir, checksums, names)
		names = append(names, checksums)
	}
	sums := map[string]string{}
	for _, name := range names {
		path := filepath.Join(dir, name)
		sum, err := archive.SHA256(path)
		if err != nil {
			t.Fatal(err)
		}
		sums[name] = sum
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(leaveOut, name) {
			m.Releases.Put(j.Tag, name, data)
		}
	}
	return sums
}

func TestUpload_AReleaseListingEveryAssetGetsNothingBuiltOrUploaded(t *testing.T) {
	t.Parallel()
	arm, amd := "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"
	tests := []struct {
		name    string
		project string
		// keptBy is who built what's kept, "" for nothing kept.
		keptBy   string
		wantSaid []string
	}{
		{name: "kept, as it's published", project: releaseKit, keptBy: "built"},
		{name: "nothing kept, as on another Mac", project: releaseKit},
		{name: "nothing kept, and no checksums", project: noChecksums},
		{name: "kept, and no checksums", project: noChecksums, keptBy: "built"},
		{
			name: "kept, apart from what's published", project: releaseKit, keptBy: "built here",
			wantSaid: []string{
				arm + " kept in {kept} isn't the one v1.2.3 serves, by its sum: the tap is told the one served, and nothing is replaced.",
				amd + " kept in {kept} isn't the one v1.2.3 serves, by its sum: the tap is told the one served, and nothing is replaced.",
			},
		},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				t.Parallel()
				m := fakemac.New(t, t.TempDir())
				j, said := uploadJob(t, m, tt.project)
				j.DryRun = dryRun
				m.Releases.Make("v1.2.3")
				served := publish(t, m, j, "built")
				dir := j.Work.Served("1.2.3")
				if tt.keptBy != "" {
					keepRelease(t, j, fakemac.Commit, tt.keptBy)
					dir = j.Work.Kept("1.2.3")
				}
				tl, rb := &teller{m: m}, &rebuilder{t: t}

				if err := release.Upload(t.Context(), j, tl.tell, rb.rebuild); err != nil {
					t.Fatalf("Upload() error = %v", err)
				}

				does := map[bool]string{false: "builds and uploads", true: "would build and upload"}[dryRun]
				want := append([]string{"v1.2.3 lists every asset already, so press " + does + " nothing: it never replaces a published build."}, tt.wantSaid...)
				for i := range want {
					want[i] = strings.ReplaceAll(want[i], "{kept}", j.Work.Kept("1.2.3"))
				}
				if got := lines(said); !slices.Equal(got, want) {
					t.Errorf("Upload() said\n%q\nwant\n%q", got, want)
				}
				if rb.ran != 0 || len(uploaded(m)) != 0 {
					t.Errorf("Upload() built %d times and uploaded %q, want nothing built or uploaded", rb.ran, uploaded(m))
				}
				checkToldTheServed(t, j, tl, served, dir)
			})
		}
	}
}

// checkToldTheServed checks tell was handed the release as v1.2.3 serves
// it: each archive's sum, as downloaded, the tag's commit, and dir for the
// dispatch's body.
func checkToldTheServed(t *testing.T, j *job.Job, tl *teller, served map[string]string, dir string) {
	t.Helper()
	if tl.told.Commit != tagCommit || tl.told.Dir != dir || tl.dryRun != j.DryRun {
		t.Errorf("Upload() told the tap of %+v, as a dry run %v, want the tag's commit, %s, and %s", tl.told, tl.dryRun, tagCommit, dir)
	}
	for _, a := range j.Project.Archives(j.Version) {
		if got, err := tl.told.Sum(a.Name); err != nil || got != served[a.Name] {
			t.Errorf("Upload() told the tap %s's sum is %q, %v, want the one served, %s", a.Name, got, err, served[a.Name])
		}
	}
}

func TestUpload_TellsTheTapTheSumsOfTheArchivesAsDownloaded(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	m.Releases.Make("v1.2.3")
	publish(t, m, j, "built")
	tl := &teller{m: m}

	if err := release.Upload(t.Context(), j, tl.tell, (&rebuilder{t: t}).rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	for _, a := range j.Project.Archives(j.Version) {
		want := sha256.Sum256(m.Releases.Served["v1.2.3"][a.Name])
		if got, err := tl.told.Sum(a.Name); err != nil || got != hex.EncodeToString(want[:]) {
			t.Errorf("Upload() told the tap %s's sum is %q, %v, want the sum of the bytes served, %x", a.Name, got, err, want)
		}
	}
	if got := m.Argvs("gh"); !slices.ContainsFunc(got, func(argv []string) bool {
		return slices.Contains(argv, "download") && slices.Contains(argv, "kit_1.2.3_darwin_arm64.tar.gz")
	}) {
		t.Errorf("Upload() ran %q, want each archive downloaded", got)
	}
}

func TestUpload_AReleaseListingEveryAssetMustAgreeWithItsChecksums(t *testing.T) {
	t.Parallel()
	arm, checksums := "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_checksums.txt"
	tests := []struct {
		name string
		// serve has the release serve what it does in place of the build
		// publish left.
		serve    func(m *fakemac.Mac)
		wantWhat string
		wantFix  string
	}{
		{
			name:     "an archive of the same size and other bytes",
			serve:    func(m *fakemac.Mac) { m.Releases.Put("v1.2.3", arm, []byte(strings.ToUpper("built "+arm+"\n"))) },
			wantWhat: "v1.2.3 serves " + arm + ", and it isn't what its " + checksums + " lists: one of them is cut short, or of another build",
			wantFix:  "where it's to go, gh release delete-asset v1.2.3 " + arm + ", then press upload 1.2.3",
		},
		{
			name: "an archive cut short, as a rerun finds it",
			serve: func(m *fakemac.Mac) {
				m.Releases.Put("v1.2.3", arm, m.Releases.Served["v1.2.3"][arm][:5])
			},
			wantWhat: "v1.2.3 serves " + arm + ", and it isn't what its " + checksums + " lists: one of them is cut short, or of another build",
			wantFix:  "where it's to go, gh release delete-asset v1.2.3 " + arm + ", then press upload 1.2.3",
		},
		{
			name: "checksums listing an archive alone",
			serve: func(m *fakemac.Mac) {
				m.Releases.Put("v1.2.3", checksums, []byte(strings.Split(string(m.Releases.Served["v1.2.3"][checksums]), "\n")[0]+"\n"))
			},
			wantWhat: "v1.2.3 serves " + arm + ", and its " + checksums + " lists no sum of it",
			wantFix:  "where it's to go, gh release delete-asset v1.2.3 " + checksums + ", then press upload 1.2.3",
		},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				t.Parallel()
				m := fakemac.New(t, t.TempDir())
				j, _ := uploadJob(t, m, releaseKit)
				j.DryRun = dryRun
				keepRelease(t, j, fakemac.Commit, "built")
				m.Releases.Make("v1.2.3")
				publish(t, m, j, "built")
				tt.serve(m)
				tl := &teller{m: m}

				err := release.Upload(t.Context(), j, tl.tell, (&rebuilder{t: t}).rebuild)

				refused(t, err, tt.wantWhat, tt.wantFix)
				if len(uploaded(m)) != 0 || len(tl.kept) != 0 {
					t.Errorf("Upload() refused, having uploaded %q and told the tap %d times, want nothing", uploaded(m), len(tl.kept))
				}
			})
		}
	}
}

func TestUpload_RefusesToReplaceAnAssetTheReleaseLists(t *testing.T) {
	t.Parallel()
	arm, amd, checksums := "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz", "kit_1.2.3_checksums.txt"
	tests := []struct {
		name    string
		project string
		// builtBy and leaveOut are what the release serves, as publish has
		// them.
		builtBy  string
		leaveOut []string
		// want is the asset the refusal names.
		want string
	}{
		{name: "an archive of another size", project: releaseKit, builtBy: "built elsewhere", leaveOut: []string{amd}, want: arm},
		{name: "an archive of the same size and other bytes", project: releaseKit, builtBy: "BUILT", leaveOut: []string{amd}, want: arm},
		{name: "an archive of the same size and other bytes, the checksums not listed", project: releaseKit, builtBy: "BUILT", leaveOut: []string{amd, checksums}, want: arm},
		{name: "an archive of the same size and other bytes, and no checksums", project: noChecksums, builtBy: "BUILT", leaveOut: []string{amd}, want: arm},
		{name: "checksums of other archives", project: releaseKit, builtBy: "BUILT", leaveOut: []string{arm, amd}, want: checksums},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				t.Parallel()
				m := fakemac.New(t, t.TempDir())
				j, _ := uploadJob(t, m, tt.project)
				j.DryRun = dryRun
				keepRelease(t, j, fakemac.Commit, "built")
				m.Releases.Make("v1.2.3")
				publish(t, m, j, tt.builtBy, tt.leaveOut...)
				tl := &teller{m: m}

				err := release.Upload(t.Context(), j, tl.tell, (&rebuilder{t: t}).rebuild)

				refused(t, err,
					"v1.2.3 lists "+tt.want+" already, and it isn't what's kept: press never replaces a published build",
					"where it's to go, gh release delete-asset v1.2.3 "+tt.want+", then press upload 1.2.3")
				if len(uploaded(m)) != 0 || len(tl.kept) != 0 {
					t.Errorf("Upload() refused, having uploaded %q and told the tap %d times, want nothing", uploaded(m), len(tl.kept))
				}
			})
		}
	}
}

func TestUpload_NothingKeptFittingAndAnAssetListedRefusesBeforeBuilding(t *testing.T) {
	t.Parallel()
	arm, checksums := "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_checksums.txt"
	tests := []struct {
		name     string
		leaveOut []string
		wantHeld string
		wantFix  string
	}{
		{
			name: "one listed", leaveOut: []string{checksums, "kit_1.2.3_darwin_amd64.tar.gz"}, wantHeld: arm,
			wantFix: "where it's to go, gh release delete-asset v1.2.3 " + arm + ", then press upload 1.2.3",
		},
		{
			name: "two listed", leaveOut: []string{"kit_1.2.3_darwin_amd64.tar.gz"}, wantHeld: checksums + ", " + arm,
			wantFix: "where they're to go, gh release delete-asset v1.2.3 " + checksums + "; gh release delete-asset v1.2.3 " + arm + ", then press upload 1.2.3",
		},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				t.Parallel()
				m := fakemac.New(t, t.TempDir())
				j, _ := uploadJob(t, m, releaseKit)
				j.DryRun = dryRun
				m.Releases.Make("v1.2.3")
				publish(t, m, j, "built", tt.leaveOut...)
				tl, rb := &teller{m: m}, &rebuilder{t: t}

				err := release.Upload(t.Context(), j, tl.tell, rb.rebuild)

				refused(t, err,
					"nothing kept fits v1.2.3, as "+j.Work.Kept("1.2.3")+" has no commit, and v1.2.3 lists "+tt.wantHeld+" already: a build made again is signed and notarised anew, so it can't be what's published",
					tt.wantFix)
				if rb.ran != 0 || len(uploaded(m)) != 0 || len(tl.kept) != 0 {
					t.Errorf("Upload() refused, having built %d times, uploaded %q and told the tap %d times, want nothing", rb.ran, uploaded(m), len(tl.kept))
				}
			})
		}
	}
}

func TestUpload_AnAssetListedWhoseUploadNeverFinishedIsRefused(t *testing.T) {
	t.Parallel()
	arm := "kit_1.2.3_darwin_arm64.tar.gz"
	tests := []struct {
		name     string
		leaveOut []string
	}{
		{name: "some listed", leaveOut: []string{"kit_1.2.3_darwin_amd64.tar.gz"}},
		{name: "every one listed"},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				t.Parallel()
				m := fakemac.New(t, t.TempDir())
				j, _ := uploadJob(t, m, releaseKit)
				j.DryRun = dryRun
				keepRelease(t, j, fakemac.Commit, "built")
				m.Releases.Make("v1.2.3")
				publish(t, m, j, "built", tt.leaveOut...)
				m.Releases.PutUnfinished("v1.2.3", arm, m.Releases.Served["v1.2.3"][arm][:5])
				tl := &teller{m: m}

				err := release.Upload(t.Context(), j, tl.tell, (&rebuilder{t: t}).rebuild)

				refused(t, err, "v1.2.3 lists "+arm+" as open, an upload never finished", "where it's to go, gh release delete-asset v1.2.3 "+arm+", then press upload 1.2.3")
				if got := m.Argvs("gh"); len(uploaded(m)) != 0 || len(tl.kept) != 0 || slices.ContainsFunc(got, func(argv []string) bool { return argv[2] == "download" }) {
					t.Errorf("Upload() refused, having run %q and told the tap %d times, want nothing downloaded, uploaded or told", got, len(tl.kept))
				}
			})
		}
	}
}

func TestUpload_UploadsWhatTheReleaseDoesntListAlone(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, project string }{
		{name: "checksums", project: releaseKit},
		{name: "a .sha256 each, kept", project: noChecksums},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := uploadJob(t, m, tt.project)
			keepRelease(t, j, fakemac.Commit, "built")
			m.Releases.Make("v1.2.3")
			amd := "kit_1.2.3_darwin_amd64.tar.gz"
			publish(t, m, j, "built", amd)
			tl, rb := &teller{m: m}, &rebuilder{t: t}

			if err := release.Upload(t.Context(), j, tl.tell, rb.rebuild); err != nil {
				t.Fatalf("Upload() error = %v", err)
			}

			want := []string{"gh", "release", "upload", "v1.2.3", filepath.Join(j.Work.Kept("1.2.3"), amd)}
			if got := uploaded(m); rb.ran != 0 || len(got) != 1 || !slices.Equal(got[0], want) {
				t.Errorf("Upload() built %d times and ran %q, want nothing built and %q alone", rb.ran, got, want)
			}
			if len(tl.kept) != 1 || tl.told.Commit != fakemac.Commit {
				t.Errorf("Upload() told the tap of %q, %+v, want the kept release once", tl.kept, tl.told)
			}
		})
	}
}

func TestUpload_DownloadsIntoTheWorkFoldersTempAndLeavesNothingThere(t *testing.T) {
	t.Parallel()
	amd := "kit_1.2.3_darwin_amd64.tar.gz"
	tests := []struct {
		name string
		// builtBy and leaveOut are what the release serves, as publish has
		// them; wantErr, whether the upload is refused.
		builtBy  string
		leaveOut []string
		wantErr  bool
	}{
		{name: "some listed", builtBy: "built", leaveOut: []string{amd}},
		{name: "every one listed", builtBy: "built"},
		{name: "refused", builtBy: "BUILT", leaveOut: []string{amd}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := uploadJob(t, m, releaseKit)
			keepRelease(t, j, fakemac.Commit, "built")
			m.Releases.Make("v1.2.3")
			publish(t, m, j, tt.builtBy, tt.leaveOut...)
			var into []string
			m.On(fakemac.Argv("gh", "release", "download"), func(c runner.Command) runner.Result {
				into = append(into, filepath.Dir(c.Args[len(c.Args)-1]))
				return m.Simulate(c)
			})

			err := release.Upload(t.Context(), j, (&teller{m: m}).tell, (&rebuilder{t: t}).rebuild)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Upload() error = %v, want refused %v", err, tt.wantErr)
			}
			if len(into) == 0 || filepath.Dir(into[0]) != j.Work.Temp || !strings.HasPrefix(filepath.Base(into[0]), "press-served-") {
				t.Errorf("Upload() downloaded into %q, want a press-served- folder in %s", into, j.Work.Temp)
			}
			if entries, err := os.ReadDir(j.Work.Temp); err != nil || len(entries) != 0 {
				t.Errorf("Upload() left %v in %s, %v, want nothing", entries, j.Work.Temp, err)
			}
		})
	}
}

func TestUpload_AnInterruptSaysWhatItStoppedAndHowToFinish(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// keep is whether a release fitting the tag is kept; publish, whether
		// the release lists an archive of it.
		keep, publish bool
		// stops is the command the interrupt comes in, nil for the rebuild.
		stops    func(runner.Command) bool
		wantWhat string
	}{
		{name: "the listing", keep: true, stops: fakemac.Argv("gh", "api", "repos/{owner}/{repo}/releases/tags/v1.2.3"), wantWhat: "interrupted reading what v1.2.3 lists"},
		{name: "the download", keep: true, publish: true, stops: fakemac.Argv("gh", "release", "download"), wantWhat: "interrupted reading what v1.2.3 serves"},
		{name: "the rebuild", wantWhat: "interrupted building v1.2.3 again"},
		{name: "the asset upload", keep: true, stops: fakemac.Argv("gh", "release", "upload"), wantWhat: "interrupted uploading to v1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := uploadJob(t, m, releaseKit)
			if tt.keep {
				keepRelease(t, j, fakemac.Commit, "built")
			}
			m.Releases.Make("v1.2.3")
			if tt.publish {
				publish(t, m, j, "built", "kit_1.2.3_checksums.txt", "kit_1.2.3_darwin_amd64.tar.gz")
			}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			rb := &rebuilder{t: t, fail: fmt.Errorf("go build: %w", context.Canceled)}
			if tt.stops != nil {
				m.On(tt.stops, func(runner.Command) runner.Result {
					stop()
					return runner.Result{Code: -1, Stderr: context.Canceled.Error()}
				})
			}

			err := release.Upload(ctx, j, (&teller{m: m}).tell, rb.rebuild)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.Kind != failure.KindInterrupted || e.What != tt.wantWhat || e.Fix != "press upload 1.2.3, run again, finishes the release" {
				t.Errorf("Upload() interrupted in %s = %#v, want the interrupt %q, saying how to finish", tt.name, err, tt.wantWhat)
			}
		})
	}
}

func TestUpload_ACommitGoneOnceUploadedSaysTheReleaseIsUploaded(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	m.Releases.Make("v1.2.3")
	rb := &rebuilder{t: t}
	rebuild := func(ctx context.Context, j *job.Job) error {
		err := rb.rebuild(ctx, j)
		return errors.Join(err, os.Remove(filepath.Join(j.Work.Kept("1.2.3"), "commit")))
	}

	err := release.Upload(t.Context(), j, (&teller{m: m}).tell, rebuild)

	kept := j.Work.Kept("1.2.3")
	refused(t, err, "read the commit kept with the release: open "+kept+"/commit: no such file or directory; the release is uploaded", "run press upload 1.2.3 again")
}
