package appstore_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/asc"
	"github.com/leeovery/press/internal/asc/asctest"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/runner"
)

const (
	// what is the build kept, as press says it.
	what = "Ferry 1.2.3, build " + number
	// processing is how Apple's processing stands until it's done.
	processing = asc.UploadState("PROCESSING")
	// uploads is the question of how the build's upload stands.
	uploads = "apps/" + appID + "/buildUploads?filter[cfBundleVersion]=" + number + "&filter[cfBundleShortVersionString]=1.2.3&filter[platform]=IOS&fields[buildUploads]=cfBundleVersion,cfBundleShortVersionString,createdDate,state&limit=200"
	// ascKeyFix is how press says to put right a key App Store Connect
	// refuses.
	ascKeyFix = "App Store Connect takes the key KEY1234567 only while it's active, and with access to the team's apps: see to it at https://appstoreconnect.apple.com/access/integrations/api. " + keyFix
	// renumber is how press says to archive 1.2.3, its tag not yet made,
	// again under a new build number.
	renumber = "press prepare 1.2.3 archives it again under a new build number, then press upload 1.2.3 sends it"
	// validating is an upload state Apple doesn't document.
	validating = asc.UploadState("VALIDATING")
)

var (
	// ferryBuild is Ferry's build of 1.2.3 in App Store Connect.
	ferryBuild = asc.Build{App: appID, Short: "1.2.3", Number: number, Platform: asc.PlatformIOS}
	// unlisted is App Store Connect listing no upload of the build, as
	// before it's sent.
	unlisted = asctest.Answer{}
	// processed is a build Apple has processed.
	processed = asctest.Answer{Uploads: []asctest.Upload{latest(asc.UploadStateComplete)}, Build: asc.ProcessingStateValid}
	// itms90062 is Apple refusing an upload of a build number it has.
	itms90062 = []asc.Issue{{Code: "90062", Description: "This bundle is invalid. The value for key CFBundleVersion [" + number + "] in the Info.plist file must contain a higher version than that of the previously uploaded version [" + number + "]."}}
)

// earlier is an upload of the build App Store Connect lists in state before
// press sends it.
func earlier(state asc.UploadState) asctest.Upload {
	return asctest.Upload{ID: "earlier-upload", State: state, Created: "2026-11-26T09:20:00Z"}
}

// latest is the latest upload of the build, in state: the one press sends,
// where it sends one.
func latest(state asc.UploadState) asctest.Upload {
	return asctest.Upload{ID: "latest-upload", State: state, Created: "2026-11-26T09:31:00Z"}
}

// listing is App Store Connect listing uploads of the build, and no build.
func listing(uploads ...asctest.Upload) asctest.Answer { return asctest.Answer{Uploads: uploads} }

// failing is u, Apple's checks of it finding errs.
func failing(u asctest.Upload, errs []asc.Issue) asctest.Upload {
	u.Errors = errs
	return u
}

// uploading is a run that uploads Ferry's build of 1.2.3, kept, its tag not
// yet made, in a bubble, its clock running from now.
type uploading struct {
	m   *fakemac.Mac
	s   *asctest.Server
	j   *job.Job
	out *said
}

func newUploading(t *testing.T, a fakemac.Archive) *uploading {
	t.Helper()
	m, s := newMac(t, ferry)
	j, out := newJob(t, m, s, nil)
	running(j)
	releasing(t, j, a)
	return &uploading{m: m, s: s, j: j, out: out}
}

// upload uploads what u keeps, refusing to build it again.
func (u *uploading) upload(t *testing.T) error {
	t.Helper()
	return appstore.Upload(t.Context(), u.j, func(context.Context, *job.Job) error {
		t.Error("Upload() built the release again")
		return errors.New("built again")
	})
}

// exports are the exports run, each with the upload's ExportOptions.
func (u *uploading) exports() [][]string { return argvsOf(u.m, "xcodebuild", "-exportArchive") }

// asked is how often App Store Connect was asked how the upload stands.
func (u *uploading) asked() int {
	return len(slices.DeleteFunc(u.s.Paths(), func(p string) bool { return p != uploads }))
}

// ferryUploaded is the upload of Ferry 1.2.3 Xcode records.
var ferryUploaded = []fakemac.Upload{{BundleID: "com.example.ferry", Version: "1.2.3", Build: number, InternalOnly: true}}

func TestUpload_UploadsTheKeptArchiveThenWaitsUntilAppleHasProcessedIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		u.s.Process(ferryBuild,
			unlisted,
			listing(latest(processing)),
			asctest.Answer{Uploads: []asctest.Upload{latest(asc.UploadStateComplete)}, Build: asc.ProcessingState("PROCESSING")},
			processed)
		start := time.Now()

		if err := u.upload(t); err != nil {
			t.Fatalf("Upload() error = %v", err)
		}

		if waited := time.Since(start); waited != time.Minute {
			t.Errorf("Upload() waited %v, want a minute: two pauses of 30 seconds before the third answer", waited)
		}
		if !slices.Equal(u.m.Xcode.Uploads, ferryUploaded) {
			t.Errorf("Upload() uploaded %+v, want %+v", u.m.Xcode.Uploads, ferryUploaded)
		}
		wantSaid := []string{
			"Uploading " + what + " to App Store Connect…",
			"Uploaded " + what,
			"Waiting on App Store Connect's processing of " + what + ", up to 30 minutes…",
			"  PROCESSING",
			"  VALID",
			"App Store Connect has processed " + what + ": it's on TestFlight.",
		}
		if got := u.out.lines(); !slices.Equal(got, wantSaid) {
			t.Errorf("Upload() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantSaid, "\n"))
		}
		if left, _ := os.ReadDir(u.j.Temp); len(left) != 0 {
			t.Errorf("Upload() left %d entries in the temporary folder, want its ExportOptions gone", len(left))
		}
	})
}

func TestUpload_TheExportUploadsWithTheKey(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		u.s.Process(ferryBuild, unlisted, processed)

		if err := u.upload(t); err != nil {
			t.Fatalf("Upload() error = %v", err)
		}

		exports := u.exports()
		if len(exports) != 1 {
			t.Fatalf("Upload() exported %q, want one upload", exports)
		}
		folder := filepath.Dir(exports[0][5])
		want := []string{
			"xcodebuild", "-exportArchive",
			"-archivePath", filepath.Join(u.j.Work.Kept("1.2.3"), "Ferry.xcarchive"),
			"-exportOptionsPlist", filepath.Join(folder, "ExportOptions-upload.plist"),
			"-exportPath", filepath.Join(folder, "out"),
			"-allowProvisioningUpdates",
			"-authenticationKeyPath", u.s.Key.Path,
			"-authenticationKeyID", "KEY1234567",
			"-authenticationKeyIssuerID", "00000000-0000-0000-0000-000000000000",
		}
		if !slices.Equal(exports[0], want) || !strings.HasPrefix(folder, filepath.Join(u.j.Temp, "press-upload-")) {
			t.Errorf("Upload() exported with\n%q\nwant\n%q, in a folder of the run's temporary one", exports[0], want)
		}
	})
}

func TestUpload_ApplesProcessingErrorsAreSaid(t *testing.T) {
	t.Parallel()
	checked := func(state asc.UploadState) asctest.Upload {
		u := failing(latest(state), []asc.Issue{{Code: "90161", Description: "Invalid Provisioning Profile."}})
		u.Warnings = []asc.Issue{{Code: "90683", Description: "Missing purpose string in Info.plist."}}
		return u
	}
	tests := []struct {
		name    string
		answer  asctest.Answer
		verdict string
	}{
		{name: "the upload failed", answer: listing(checked(asc.UploadStateFailed)), verdict: "FAILED"},
		{name: "the build invalid", answer: asctest.Answer{Uploads: []asctest.Upload{checked(asc.UploadStateComplete)}, Build: asc.ProcessingStateInvalid}, verdict: "INVALID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				u.s.Process(ferryBuild, unlisted, tt.answer)

				err := u.upload(t)

				refusedWith(t, err, "App Store Connect refused "+what+" ("+tt.verdict+") once it was uploaded, as Apple's errors above say", renumber)
				for _, line := range []string{"  error ITMS-90161: Invalid Provisioning Profile.", "  warning ITMS-90683: Missing purpose string in Info.plist."} {
					if !u.out.has(line) {
						t.Errorf("Upload() said\n%s\nwant %q among it", strings.Join(u.out.lines(), "\n"), line)
					}
				}
			})
		})
	}
}

func TestUpload_AnInvalidBuildWithNoReasonSaysWhereAppleGivesIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		u.s.Process(ferryBuild, unlisted, asctest.Answer{Uploads: []asctest.Upload{latest(asc.UploadStateComplete)}, Build: asc.ProcessingStateInvalid})

		err := u.upload(t)

		refusedWith(t, err, "App Store Connect refused "+what+" (INVALID) once it was uploaded, and its answer gives no reason", "Apple's email to the team says why. "+renumber)
	})
}

func TestUpload_TheUploadWaitedOnIsTheOneFurthestOn(t *testing.T) {
	t.Parallel()
	complete := latest(asc.UploadStateComplete)
	duplicate := asctest.Upload{ID: "duplicate-upload", State: asc.UploadStateFailed, Created: "2026-11-26T09:32:00Z"}
	tests := []struct {
		name   string
		answer asctest.Answer
	}{
		{name: "complete, listed before a newer duplicate refused", answer: asctest.Answer{Uploads: []asctest.Upload{complete, duplicate}, Build: asc.ProcessingStateValid}},
		{name: "complete, listed after a newer duplicate refused", answer: asctest.Answer{Uploads: []asctest.Upload{duplicate, complete}, Build: asc.ProcessingStateValid}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				u.s.Process(ferryBuild, unlisted, tt.answer)

				if err := u.upload(t); err != nil {
					t.Fatalf("Upload() of a build with an upload complete = %v, want it processed", err)
				}
			})
		})
	}
}

func TestUpload_AWaitThatRunsOutIsWaitingAndSaysHowToWaitAgain(t *testing.T) {
	t.Parallel()
	const unanswered = ", and its last answer was none: App Store Connect didn't answer " + uploads + ": The service is unavailable.: Try again later.; no network fails the same way"
	tests := []struct {
		name    string
		answers []asctest.Answer
		tag     string
		last    string
		again   string
	}{
		{name: "still processing", answers: []asctest.Answer{unlisted, listing(latest(processing))}, tag: "v1.2.3", again: "press upload 1.2.3"},
		{name: "a test build", answers: []asctest.Answer{unlisted, listing(latest(processing))}, again: "press upload"},
		{name: "unanswered at the last", answers: []asctest.Answer{unlisted, listing(latest(processing)), {Status: http.StatusServiceUnavailable}}, tag: "v1.2.3", last: unanswered, again: "press upload 1.2.3"},
		{
			name: "no upload of the send listed", answers: []asctest.Answer{unlisted}, tag: "v1.2.3",
			last: ": Apple lists no upload of this send yet", again: "press upload 1.2.3",
		},
		{
			name: "only the upload listed before the send", answers: []asctest.Answer{listing(earlier(asc.UploadStateAwaitingUpload))}, tag: "v1.2.3",
			last: ": Apple lists no upload of this send yet", again: "press upload 1.2.3",
		},
		{
			name: "the send in a state press doesn't know", answers: []asctest.Answer{unlisted, listing(latest(processing)), listing(latest(validating))}, tag: "v1.2.3",
			last: ": its upload's state is VALIDATING, which press doesn't know", again: "press upload 1.2.3",
		},
		{
			name: "the upload Apple had, no longer listed", answers: []asctest.Answer{listing(latest(processing)), unlisted}, tag: "v1.2.3",
			last: ": Apple no longer lists the upload it had", again: "press upload 1.2.3",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				u.j.Tag = tt.tag
				u.s.Process(ferryBuild, tt.answers...)
				start := time.Now()

				err := u.upload(t)

				if waited := time.Since(start); waited != 30*time.Minute {
					t.Errorf("Upload() waited %v, want 30 minutes", waited)
				}
				if code := failure.ExitCode(err); code != 4 {
					t.Errorf("Upload() exit code = %d, want 4, waiting", code)
				}
				refusedWith(t, err,
					"App Store Connect hasn't finished processing "+what+" after 30 minutes"+tt.last,
					tt.again+" again reads what App Store Connect lists then")
			})
		})
	}
}

func TestUpload_AWaitAppStoreConnectNeverAnswersSaysSo(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		u.s.Process(ferryBuild, unlisted, asctest.Answer{Status: http.StatusServiceUnavailable})

		err := u.upload(t)

		if code := failure.ExitCode(err); code != 4 {
			t.Errorf("Upload() exit code = %d, want 4, waiting", code)
		}
		refusedWith(t, err,
			"App Store Connect didn't answer press's questions on its processing of "+what+" in 30 minutes: App Store Connect didn't answer "+uploads+": The service is unavailable.: Try again later.; no network fails the same way",
			"press upload 1.2.3 again reads what App Store Connect lists then")
	})
}

func TestUpload_TheWaitCountsTheJobsClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		start := time.Now()
		u.j.Now = func() time.Time { return now.Add(10 * time.Since(start)) }
		u.s.Process(ferryBuild, unlisted, listing(latest(processing)))

		err := u.upload(t)

		if waited := time.Since(start); waited != 3*time.Minute || failure.ExitCode(err) != 4 {
			t.Errorf("Upload() by a clock ten times as fast waited %v, exit %d, want 3 minutes, 30 by its clock, then exit 4", waited, failure.ExitCode(err))
		}
	})
}

func TestUpload_AnAnswerThatDoesntComeIsAskedForAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		down := asctest.Answer{Status: http.StatusServiceUnavailable}
		u.s.Process(ferryBuild, unlisted, down, asctest.Answer{Status: http.StatusTooManyRequests}, processed)

		if err := u.upload(t); err != nil {
			t.Fatalf("Upload() error = %v, want an answer that doesn't come asked for again", err)
		}

		if asked := u.asked(); asked != 4 {
			t.Errorf("Upload() asked how the upload stands %d times, want 4: once before sending, then until it's processed", asked)
		}
	})
}

func TestUpload_ARefusalFailsAtOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   int
		wantWhat string
		wantFix  string
	}{
		{name: "a key without the access", status: http.StatusForbidden, wantWhat: "This request is forbidden for security reasons: The API key in use does not allow this request", wantFix: ascKeyFix},
		{name: "a question Apple can't read", status: http.StatusBadRequest, wantWhat: "A parameter has an invalid value: The value provided is not valid for this parameter."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				u.s.Process(ferryBuild, unlisted, asctest.Answer{Status: tt.status})
				start := time.Now()

				err := u.upload(t)

				refusedWith(t, err, "App Store Connect refused "+uploads+": "+tt.wantWhat, tt.wantFix)
				if waited, code := time.Since(start), failure.ExitCode(err); waited != 0 || code != 1 {
					t.Errorf("Upload() refused waited %v, exit %d, want no wait, exit 1", waited, code)
				}
			})
		})
	}
}

func TestUpload_ABuildAppleHasIsWaitedOnNotSentAgain(t *testing.T) {
	t.Parallel()
	hasIt := func(state string) string {
		return "App Store Connect has " + what + " already (" + state + "), so press waits on Apple's processing of it, and doesn't upload it again."
	}
	tests := []struct {
		name     string
		uploaded string
		answers  []asctest.Answer
		said     string
	}{
		{
			name: "as Xcode recorded it, App Store Connect listing it complete", uploaded: number,
			answers: []asctest.Answer{processed},
			said:    hasIt("COMPLETE"),
		},
		{
			name:    "processing, the upload seen failing once Apple had it",
			answers: []asctest.Answer{listing(latest(processing)), processed},
			said:    hasIt("PROCESSING"),
		},
		{
			name:    "complete",
			answers: []asctest.Answer{processed},
			said:    hasIt("COMPLETE"),
		},
		{
			name:    "processing beside an upload never finished",
			answers: []asctest.Answer{listing(earlier(asc.UploadStateAwaitingUpload), latest(processing)), processed},
			said:    hasIt("PROCESSING"),
		},
		{
			name:    "complete beside an upload in a state press doesn't know",
			answers: []asctest.Answer{{Uploads: []asctest.Upload{earlier(validating), latest(asc.UploadStateComplete)}, Build: asc.ProcessingStateValid}},
			said:    hasIt("COMPLETE"),
		},
		{
			name:    "an older upload complete beside a newer duplicate refused",
			answers: []asctest.Answer{{Uploads: []asctest.Upload{earlier(asc.UploadStateComplete), latest(asc.UploadStateFailed)}, Build: asc.ProcessingStateValid}},
			said:    hasIt("COMPLETE"),
		},
		{
			name:    "the same, the newest listed first",
			answers: []asctest.Answer{{Uploads: []asctest.Upload{latest(asc.UploadStateFailed), earlier(asc.UploadStateComplete)}, Build: asc.ProcessingStateValid}},
			said:    hasIt("COMPLETE"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				a := ferryArchive()
				a.Uploaded = tt.uploaded
				u := newUploading(t, a)
				u.s.Process(ferryBuild, tt.answers...)

				if err := u.upload(t); err != nil {
					t.Fatalf("Upload() error = %v", err)
				}

				if exports := u.exports(); len(exports) != 0 || len(u.m.Xcode.Uploads) != 0 {
					t.Errorf("Upload() exported %q, uploading %+v, want nothing sent again", exports, u.m.Xcode.Uploads)
				}
				if !u.out.has(tt.said) || !u.out.has("App Store Connect has processed "+what+": it's on TestFlight.") {
					t.Errorf("Upload() said\n%s\nwant %q, then the build processed", strings.Join(u.out.lines(), "\n"), tt.said)
				}
			})
		})
	}
}

func TestUpload_AnUploadNeverFinishedIsSentAgain(t *testing.T) {
	t.Parallel()
	refused := asctest.Upload{ID: "refused-upload", State: asc.UploadStateFailed, Created: "2026-11-26T09:10:00Z"}
	tests := []struct {
		name   string
		before asctest.Answer
	}{
		{name: "never finished", before: listing(earlier(asc.UploadStateAwaitingUpload))},
		{name: "never finished beside one refused", before: listing(refused, earlier(asc.UploadStateAwaitingUpload))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				u.s.Process(ferryBuild, tt.before, asctest.Answer{Uploads: append(slices.Clone(tt.before.Uploads), latest(asc.UploadStateComplete)), Build: asc.ProcessingStateValid})

				if err := u.upload(t); err != nil {
					t.Fatalf("Upload() error = %v", err)
				}

				if !slices.Equal(u.m.Xcode.Uploads, ferryUploaded) {
					t.Errorf("Upload() uploaded %+v, want %+v sent again", u.m.Xcode.Uploads, ferryUploaded)
				}
				if said := "An upload of " + what + " was started and never finished, so Apple doesn't have it: press sends it again."; !u.out.has(said) {
					t.Errorf("Upload() said\n%s\nwant %q among it", strings.Join(u.out.lines(), "\n"), said)
				}
			})
		})
	}
}

func TestUpload_TheWaitFollowsOnlyTheUploadSent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		stale := earlier(asc.UploadStateAwaitingUpload)
		u.s.Process(ferryBuild,
			listing(stale),
			listing(stale),
			listing(stale),
			listing(stale, latest(processing)),
			asctest.Answer{Uploads: []asctest.Upload{stale, latest(asc.UploadStateComplete)}, Build: asc.ProcessingStateValid})
		start := time.Now()

		if err := u.upload(t); err != nil {
			t.Fatalf("Upload() error = %v", err)
		}

		if waited := time.Since(start); waited != 90*time.Second {
			t.Errorf("Upload() waited %v, want 90 seconds: three pauses before the fourth answer", waited)
		}
		wantSaid := []string{
			"An upload of " + what + " was started and never finished, so Apple doesn't have it: press sends it again.",
			"Uploading " + what + " to App Store Connect…",
			"Uploaded " + what,
			"Waiting on App Store Connect's processing of " + what + ", up to 30 minutes…",
			"  PROCESSING",
			"  VALID",
			"App Store Connect has processed " + what + ": it's on TestFlight.",
		}
		if got := u.out.lines(); !slices.Equal(got, wantSaid) {
			t.Errorf("Upload() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantSaid, "\n"))
		}
	})
}

func TestUpload_TheWaitLeavesAsideTheUploadsListedBeforeTheSendWhileUnchanged(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		refused := asctest.Upload{ID: "refused-upload", State: asc.UploadStateFailed, Created: "2026-11-26T09:10:00Z"}
		stale := earlier(asc.UploadStateAwaitingUpload)
		u.s.Process(ferryBuild,
			listing(refused, stale),
			listing(refused, stale),
			listing(refused, stale),
			asctest.Answer{Uploads: []asctest.Upload{refused, stale, latest(asc.UploadStateComplete)}, Build: asc.ProcessingStateValid})
		start := time.Now()

		if err := u.upload(t); err != nil {
			t.Fatalf("Upload() error = %v, want the refused and the stale upload left aside", err)
		}

		if waited := time.Since(start); waited != time.Minute || len(u.exports()) != 1 {
			t.Errorf("Upload() waited %v, exporting %q, want one upload, then a minute: two pauses before the third answer", waited, u.exports())
		}
	})
}

func TestUpload_TheUploadAppleHasRefusedSinceFailsAtOnceWithItsErrors(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		stale := earlier(asc.UploadStateAwaitingUpload)
		u.s.Process(ferryBuild, listing(stale, latest(processing)), listing(stale, failing(latest(asc.UploadStateFailed), itms90062)))
		start := time.Now()

		err := u.upload(t)

		refusedWith(t, err, "App Store Connect refused "+what+" (FAILED) once it was uploaded, as Apple's errors above say", renumber)
		if waited := time.Since(start); waited != 0 || len(u.exports()) != 0 {
			t.Errorf("Upload() waited %v and exported %q, want nothing sent, refused at once", waited, u.exports())
		}
		if said := "  error ITMS-90062: " + itms90062[0].Description; !u.out.has(said) {
			t.Errorf("Upload() said\n%s\nwant %q among it", strings.Join(u.out.lines(), "\n"), said)
		}
	})
}

func TestUpload_AnUploadXcodeRecordedIsDecidedByWhatAppleLists(t *testing.T) {
	t.Parallel()
	const waits = what + " went up to App Store Connect at 2026-11-26T09:45:00Z, so press waits on Apple's processing of it, and doesn't upload it again."
	tests := []struct {
		name     string
		answers  []asctest.Answer
		said     string
		wantWhat string
		wantFix  string
	}{
		{
			name:     "in a state press doesn't know",
			answers:  []asctest.Answer{listing(latest(validating))},
			wantWhat: "press doesn't know App Store Connect's state VALIDATING for " + what + ", so it sends nothing",
			wantFix:  "see build " + number + " of 1.2.3 in App Store Connect, under the app's TestFlight; where Apple doesn't have it, " + renumber,
		},
		{
			name:     "refused alone",
			answers:  []asctest.Answer{listing(failing(latest(asc.UploadStateFailed), itms90062))},
			wantWhat: "App Store Connect refused " + what + " (FAILED) once it was uploaded, as Apple's errors above say",
			wantFix:  renumber,
		},
		{
			name: "never finished, then processing and processed",
			answers: []asctest.Answer{
				listing(latest(asc.UploadStateAwaitingUpload)),
				listing(latest(processing)),
				{Uploads: []asctest.Upload{latest(asc.UploadStateComplete)}, Build: asc.ProcessingStateValid},
			},
			said: waits,
		},
		{
			name: "beside one never finished, then refused",
			answers: []asctest.Answer{
				listing(earlier(asc.UploadStateAwaitingUpload)),
				listing(earlier(asc.UploadStateAwaitingUpload), failing(latest(asc.UploadStateFailed), itms90062)),
			},
			said:     waits,
			wantWhat: "App Store Connect refused " + what + " (FAILED) once it was uploaded, as Apple's errors above say",
			wantFix:  renumber,
		},
		{
			name:     "never listed",
			answers:  []asctest.Answer{unlisted},
			said:     waits,
			wantWhat: "App Store Connect hasn't finished processing " + what + " after 30 minutes: Apple lists no upload of the send Xcode recorded yet",
			wantFix:  "press upload 1.2.3 again reads what App Store Connect lists then; if App Store Connect still lists no upload of build " + number + ", " + renumber,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				a := ferryArchive()
				a.Uploaded = number
				u := newUploading(t, a)
				u.s.Process(ferryBuild, tt.answers...)

				err := u.upload(t)

				if tt.wantWhat == "" && err != nil {
					t.Errorf("Upload() error = %v, want the upload Xcode recorded processed", err)
				}
				if tt.wantWhat != "" {
					refusedWith(t, err, tt.wantWhat, tt.wantFix)
				}
				if exports := u.exports(); len(exports) != 0 {
					t.Errorf("Upload() exported %q, want nothing sent again", exports)
				}
				if tt.said != "" && !u.out.has(tt.said) {
					t.Errorf("Upload() said\n%s\nwant %q among it", strings.Join(u.out.lines(), "\n"), tt.said)
				}
			})
		})
	}
}

func TestUpload_TheUploadSentAgainRefusedFailsAtOnceWithApplesErrors(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		stale := earlier(asc.UploadStateAwaitingUpload)
		u.s.Process(ferryBuild, listing(stale), listing(stale, failing(latest(asc.UploadStateFailed), itms90062)))
		start := time.Now()

		err := u.upload(t)

		refusedWith(t, err, "App Store Connect refused "+what+" (FAILED) once it was uploaded, as Apple's errors above say", renumber)
		if waited := time.Since(start); waited != 0 || len(u.exports()) != 1 {
			t.Errorf("Upload() waited %v and exported %q, want one upload, refused at once", waited, u.exports())
		}
		if said := "  error ITMS-90062: " + itms90062[0].Description; !u.out.has(said) {
			t.Errorf("Upload() said\n%s\nwant %q among it", strings.Join(u.out.lines(), "\n"), said)
		}
	})
}

func TestUpload_AStatePressDoesntKnowBeforeTheSendIsRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		uploads []asctest.Upload
	}{
		{name: "alone", uploads: []asctest.Upload{earlier(validating)}},
		{name: "beside one refused", uploads: []asctest.Upload{earlier(asc.UploadStateFailed), latest(validating)}},
		{name: "beside one never finished", uploads: []asctest.Upload{earlier(asc.UploadStateAwaitingUpload), latest(validating)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				u.s.Process(ferryBuild, listing(tt.uploads...))

				err := u.upload(t)

				refusedWith(t, err,
					"press doesn't know App Store Connect's state VALIDATING for "+what+", so it sends nothing",
					"see build "+number+" of 1.2.3 in App Store Connect, under the app's TestFlight; where Apple doesn't have it, "+renumber)
				if exports, code := u.exports(), failure.ExitCode(err); len(exports) != 0 || code != 1 || u.asked() != 1 {
					t.Errorf("Upload() exported %q, exit %d, asking %d times, want nothing sent, exit 1, asked once", exports, code, u.asked())
				}
			})
		})
	}
}

func TestUpload_ABuildNumberAppleHasIsArchivedAgainUnderANewOne(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		u.s.Process(ferryBuild, listing(earlier(asc.UploadStateAwaitingUpload)))
		u.m.Xcode.UploadRefused = "error: exportArchive: ERROR ITMS-4238: \"Redundant Binary Upload. You've already uploaded a build with build number '" + number + "' for version number '1.2.3'.\""

		err := u.upload(t)

		refusedWith(t, err, "uploading "+what+" failed: "+u.m.Xcode.UploadRefused, "Apple has build "+number+" of 1.2.3 already: "+renumber)
	})
}

func TestUpload_AnUploadAppleRefusedAloneIsntSentAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		project string
		tag     string
		tagged  bool
		fix     string
	}{
		{name: "a release not yet tagged", project: ferry, tag: "v1.2.3", fix: renumber},
		{name: "a test build", project: ferry, fix: "press prepare archives it again under a new build number, then press upload sends it"},
		{name: "a release tagged", project: ferry, tag: "v1.2.3", tagged: true, fix: "press prepare 1.2.3 v1.2.3 archives it again under a new build number, then press upload 1.2.3 sends it"},
		{
			name: "a schema 1 release tagged", project: ferryV1, tag: "v1.2.3", tagged: true,
			fix: "check out v1.2.3, then press prepare 1.2.3 archives it again under a new build number and press upload 1.2.3 sends it",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				use(t, u.j, tt.project)
				u.j.Tag = tt.tag
				if tt.tagged {
					u.m.Repo.Tags[tt.tag] = fakemac.Commit
				}
				u.s.Process(ferryBuild, listing(failing(earlier(asc.UploadStateFailed), itms90062)))

				err := u.upload(t)

				refusedWith(t, err, "App Store Connect refused "+what+" (FAILED) once it was uploaded, as Apple's errors above say", tt.fix)
				if exports := u.exports(); len(exports) != 0 || !u.out.has("  error ITMS-90062: "+itms90062[0].Description) {
					t.Errorf("Upload() exported %q, said\n%s\nwant nothing sent, Apple's errors said", exports, strings.Join(u.out.lines(), "\n"))
				}
			})
		})
	}
}

func TestUpload_WhereAppleCantSayWhatItHasNothingIsSent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		tag  string
		fix  string
	}{
		{name: "a release", tag: "v1.2.3", fix: "run press upload 1.2.3 again; it asks App Store Connect before sending"},
		{name: "a test build", fix: "run press upload again; it asks App Store Connect before sending"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				u := newUploading(t, ferryArchive())
				u.j.Tag = tt.tag
				u.s.Process(ferryBuild, asctest.Answer{Status: http.StatusServiceUnavailable})

				err := u.upload(t)

				refusedWith(t, err, "press can't tell whether App Store Connect has "+what+" already, so it sends nothing: App Store Connect didn't answer "+uploads+": The service is unavailable.: Try again later.; no network fails the same way", tt.fix)
				if exports := u.exports(); len(exports) != 0 || !errors.Is(err, asc.ErrUnanswered) {
					t.Errorf("Upload() exported %q, erring %v, not knowing whether App Store Connect has the build, want nothing sent", exports, err)
				}
			})
		})
	}
}

func TestUpload_AnAppBuiltForAPlatformAppleDoesntFileIsRefused(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		a := ferryArchive()
		a.Platform = "watchos"
		u := newUploading(t, a)

		err := u.upload(t)

		refusedWith(t, err, "Ferry.xcarchive's app is built with the SDK watchos, which App Store Connect files no builds under", "press uploads apps built with iphoneos, macosx, appletvos or xros")
		if len(u.exports()) != 0 || len(u.s.Paths()) != 0 {
			t.Errorf("Upload() of a watchOS app exported %q and asked %q, want nothing", u.exports(), u.s.Paths())
		}
	})
}

func TestUpload_AnArchiveThatSaysNoAppPathIsRefusedAsHoldingNoApp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		props := map[string]any{"CFBundleIdentifier": "com.example.ferry", "CFBundleShortVersionString": "1.2.3", "CFBundleVersion": number, "Team": fakemac.Team}
		if err := fakemac.WritePlist(filepath.Join(u.j.Work.Kept("1.2.3"), "Ferry.xcarchive", "Info.plist"), map[string]any{"ApplicationProperties": props, "ArchiveVersion": 2, "Name": "Ferry"}); err != nil {
			t.Fatal(err)
		}

		err := u.upload(t)

		refusedWith(t, err, "Ferry.xcarchive holds no app: its Info.plist has no ApplicationPath", noAppFix)
		if len(u.exports()) != 0 || len(u.s.Paths()) != 0 {
			t.Errorf("Upload() of an archive that names no app's path exported %q and asked %q, want nothing", u.exports(), u.s.Paths())
		}
	})
}

func TestUpload_AFailedUploadSaysHowToFinishIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		u.m.Xcode.UploadRefused = "error: exportArchive: The network connection was lost."

		err := u.upload(t)

		refusedWith(t, err, "uploading "+what+" failed: error: exportArchive: The network connection was lost.", "press upload 1.2.3, run again, finishes it")
		if asked := u.asked(); asked != 1 {
			t.Errorf("Upload() asked how the upload stands %d times, want once, before sending, and no wait on an upload that failed", asked)
		}
	})
}

func TestUpload_DryRunUploadsAndWaitsOnNothing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		u := newUploading(t, ferryArchive())
		u.j.DryRun = true
		start := time.Now()

		if err := u.upload(t); err != nil {
			t.Fatalf("Upload() error = %v", err)
		}

		archive := filepath.Join(u.j.Work.Kept("1.2.3"), "Ferry.xcarchive")
		want := []string{
			"Would upload " + what + ", from " + archive + ", to App Store Connect's app " + appID + ", com.example.ferry, with xcodebuild -exportArchive and these ExportOptions: destination upload, manageAppVersionAndBuildNumber false, method app-store-connect, signingStyle automatic, teamID ABCDE12345, testFlightInternalTestingOnly true, uploadSymbols true",
			"Would wait up to 30 minutes on Apple's processing of it.",
		}
		if got := u.out.lines(); !slices.Equal(got, want) {
			t.Errorf("a dry run said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if len(u.exports()) != 0 || time.Since(start) != 0 || len(u.s.Paths()) != 2 || u.asked() != 1 {
			t.Errorf("a dry run exported %q, waited %v, asked %q, want nothing but the app and its upload looked up", u.exports(), time.Since(start), u.s.Paths())
		}
	})
}

func TestUpload_ADryRunOfATagThatDoesntFitSaysWhatItWouldBuildAndSend(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, s := newMac(t, ferry)
		m.Repo.Tags["v1.2.3"] = fakemac.Commit
		j, out := newJob(t, m, s, nil)
		use(t, j, ferry)
		j.Version, j.Tag, j.DryRun = "1.2.3", "v1.2.3", true

		err := appstore.Upload(t.Context(), j, func(context.Context, *job.Job) error {
			t.Error("a dry run built the release again")
			return nil
		})

		kept := j.Work.Kept("1.2.3")
		want := []string{
			"Nothing kept fits v1.2.3, as " + kept + " has no Ferry.xcarchive: press would build v1.2.3 again in a worktree, then upload it.",
			"Would upload Ferry 1.2.3 once it's built, from " + filepath.Join(kept, "Ferry.xcarchive") + ", to App Store Connect, with xcodebuild -exportArchive and these ExportOptions: destination upload, manageAppVersionAndBuildNumber false, method app-store-connect, signingStyle automatic, teamID ABCDE12345, testFlightInternalTestingOnly true, uploadSymbols true",
			"Would wait up to 30 minutes on Apple's processing of it.",
		}
		if got := out.lines(); err != nil || !slices.Equal(got, want) {
			t.Errorf("a dry run = %v, said\n%s\nwant\n%s", err, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if len(s.Paths()) != 0 || len(m.Argvs("xcodebuild")) != 0 {
			t.Errorf("a dry run asked %q and ran xcodebuild %q, want nothing", s.Paths(), m.Argvs("xcodebuild"))
		}
	})
}

func TestUpload_NothingKeptThatFitsIsRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		project  string
		version  string
		tag      string
		tagged   bool
		wantWhat string
		wantFix  string
	}{
		{
			name: "a release not yet tagged", project: ferry, version: "1.2.3", tag: "v1.2.3",
			wantWhat: "nothing kept to upload, as <kept> has no Ferry.xcarchive",
			wantFix:  "press prepare 1.2.3 builds it",
		},
		{
			name: "a test build", project: ferry, version: "1.2",
			wantWhat: "nothing kept to upload, as <kept> has no Ferry.xcarchive",
			wantFix:  "press prepare builds it",
		},
		{
			name: "a schema 1 release tagged", project: ferryV1, version: "1.2.3", tag: "v1.2.3", tagged: true,
			wantWhat: "nothing kept fits v1.2.3, as <kept> has no Ferry.xcarchive: a schema 1 App Store project is archived from the checkout",
			wantFix:  "check out v1.2.3, then press prepare 1.2.3 builds it and press upload 1.2.3 uploads it",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, tt.project)
			if tt.tagged {
				m.Repo.Tags[tt.tag] = fakemac.Commit
			}
			j, _ := newJob(t, m, s, nil)
			use(t, j, tt.project)
			j.Version, j.Tag = tt.version, tt.tag

			err := appstore.Upload(t.Context(), j, func(context.Context, *job.Job) error {
				t.Error("Upload() built the release again")
				return nil
			})

			refusedWith(t, err, strings.ReplaceAll(tt.wantWhat, "<kept>", j.Work.Kept(tt.version)), tt.wantFix)
		})
	}
}

func TestUpload_AV2TagThatDoesntFitIsBuiltAgainInAWorktree(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m, s := newMac(t, ferry)
		m.Repo.Tags["v1.2.3"] = fakemac.Commit
		s.Process(ferryBuild, unlisted, processed)
		j, out := newJob(t, m, s, nil)
		running(j)
		j.Args, j.Version = []string{"upload", "1.2.3"}, "1.2.3"

		if err := pipeline.Upload(t.Context(), j); err != nil {
			t.Fatalf("Upload() error = %v", err)
		}

		said := "Nothing kept fits v1.2.3, as " + j.Work.Kept("1.2.3") + " has no Ferry.xcarchive: building v1.2.3 again in a worktree."
		if !out.has(said) {
			t.Errorf("Upload() said\n%s\nwant %q among it", strings.Join(out.lines(), "\n"), said)
		}
		archives := commandsOf(m, "xcodebuild", "archive")
		if len(archives) != 1 || archives[0].Dir != j.Work.Tree {
			t.Errorf("Upload() archived %v, want once, in the worktree %s", archives, j.Work.Tree)
		}
		inTree := slices.DeleteFunc(commandsOf(m, "xcodebuild", "-showBuildSettings"), func(c runner.Command) bool { return c.Dir != j.Work.Tree })
		if len(inTree) != 1 {
			t.Errorf("Upload() read the settings in the worktree %d times, want once: the tag's are its worktree's", len(inTree))
		}
		if adds := argvsOf(m, "git", "worktree", "add"); len(adds) != 1 || !slices.Equal(adds[0][len(adds[0])-1:], []string{fakemac.Commit}) {
			t.Errorf("Upload() made worktrees %q, want one of v1.2.3's commit", adds)
		}
		if !slices.Equal(m.Xcode.Uploads, ferryUploaded) || !out.has("App Store Connect has processed "+what+": it's on TestFlight.") {
			t.Errorf("Upload() uploaded %+v, want %+v, processed", m.Xcode.Uploads, ferryUploaded)
		}
	})
}

func TestToken_NeverReachesTheLog(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		answers []asctest.Answer
	}{
		{name: "Apple refusing the build", answers: []asctest.Answer{unlisted, listing(latest(processing)), {Uploads: []asctest.Upload{latest(asc.UploadStateComplete)}, Build: asc.ProcessingStateInvalid}}},
		{name: "no answer until the wait ends", answers: []asctest.Answer{unlisted, {Status: http.StatusServiceUnavailable}}},
		{name: "App Store Connect refusing the key", answers: []asctest.Answer{unlisted, {Status: http.StatusUnauthorized}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, s := newMac(t, ferry)
				m.Repo.Tags["v1.2.3"] = fakemac.Commit
				s.Process(ferryBuild, tt.answers...)
				j, out := newJob(t, m, s, nil)
				running(j)
				j.Args, j.Version = []string{"upload", "1.2.3"}, "1.2.3"

				err := pipeline.Upload(t.Context(), j)
				if err == nil {
					t.Fatal("Upload() passed, want it to fail")
				}

				said := append([]string{strings.Join(out.lines(), "\n")}, chainOf(err)...)
				for _, c := range m.Commands() {
					said = append(said, c.String(), strings.Join(c.Args, " "), strings.Join(c.Env, " "), c.Input)
				}
				for _, folder := range []string{j.Machine.Logs, j.Machine.Cache, j.Temp} {
					said = append(said, filesIn(t, folder)...)
				}
				if logs := filesIn(t, j.Machine.Logs); len(logs) == 0 || logs[0] == "" {
					t.Fatal("the run logged nothing, so the test reads nothing")
				}
				for _, secret := range secretsOf(t, s) {
					for _, text := range said {
						if strings.Contains(text, secret) {
							t.Fatalf("a secret of the key reached what press said, logged, ran or left:\n%s", text)
						}
					}
				}
			})
		})
	}
}

// chainOf is what err says, and every error it wraps, with every fix
// among them.
func chainOf(err error) []string {
	if err == nil {
		return nil
	}
	said := []string{err.Error()}
	if e, ok := err.(*failure.Error); ok { //nolint:errorlint // each error of the chain is read in turn
		said = append(said, e.Fix)
	}
	switch wrapped := err.(type) { //nolint:errorlint // as above
	case interface{ Unwrap() []error }:
		for _, inner := range wrapped.Unwrap() {
			said = append(said, chainOf(inner)...)
		}
	case interface{ Unwrap() error }:
		said = append(said, chainOf(wrapped.Unwrap())...)
	}
	return said
}

// secretsOf are what a leak of s's key would show: each token App Store
// Connect was asked with, its header and claims, and its signature; and the
// key itself, each line of its .p8, its bytes, and its private scalar, D,
// in decimal and in hex.
func secretsOf(t *testing.T, s *asctest.Server) []string {
	t.Helper()
	tokens := s.Tokens()
	if len(tokens) == 0 {
		t.Fatal("the run asked App Store Connect nothing")
	}
	var secrets []string
	for _, token := range tokens {
		cut := strings.LastIndex(token, ".")
		secrets = append(secrets, token, token[:cut], token[cut+1:])
	}
	p8, err := os.ReadFile(s.Key.Path)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(p8)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "-----") {
			secrets = append(secrets, line)
		}
	}
	block, _ := pem.Decode(p8)
	if block == nil {
		t.Fatalf("%s holds no PEM key", s.Key.Path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		t.Fatalf("%s holds a %T, not an ECDSA key", s.Key.Path, parsed)
	}
	scalar, err := key.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d := new(big.Int).SetBytes(scalar)
	return append(secrets, string(block.Bytes), d.Text(10), d.Text(16), strings.ToUpper(d.Text(16)), hex.EncodeToString(scalar))
}

// filesIn is what each file in folder holds.
func filesIn(t *testing.T, folder string) []string {
	t.Helper()
	var all []string
	err := filepath.WalkDir(folder, func(path string, d os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		all = append(all, string(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}
