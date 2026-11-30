package asc_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/asc"
	"github.com/leeovery/press/internal/asc/asctest"
	"github.com/leeovery/press/internal/failure"
)

const (
	// keyFix is how press says to put right a key App Store Connect
	// refuses as without the access.
	keyFix = "App Store Connect takes the key KEY1234567 only while it's active, and with access to the team's apps: see to it at https://appstoreconnect.apple.com/access/integrations/api; " + fix
	// tokenFix is how press says to put right a key or a token App Store
	// Connect doesn't take.
	tokenFix = "App Store Connect takes the key KEY1234567 only while it's active, and with access to the team's apps, and its tokens only while they're live by this Mac's clock: see to the key at https://appstoreconnect.apple.com/access/integrations/api, and check the clock is right; " + fix
	// uploads and builds are the questions of how Ferry 1.2.3's upload and
	// build stand.
	uploads = "apps/1234567890/buildUploads?filter[cfBundleVersion]=2611260930&filter[cfBundleShortVersionString]=1.2.3&filter[platform]=IOS&fields[buildUploads]=cfBundleVersion,cfBundleShortVersionString,createdDate,state&limit=200"
	builds  = "builds?filter[app]=1234567890&filter[version]=2611260930&filter[preReleaseVersion.version]=1.2.3&filter[preReleaseVersion.platform]=IOS&fields[builds]=version,processingState&limit=200"
)

// ferry is Ferry 1.2.3's build, for iOS.
var ferry = asc.Build{App: "1234567890", Short: "1.2.3", Number: "2611260930", Platform: asc.PlatformIOS}

// newServer is an App Store Connect whose clock says it's now.
func newServer(t *testing.T) *asctest.Server {
	t.Helper()
	s := asctest.New(t)
	s.Clock = func() time.Time { return now }
	return s
}

// newClient is a client of the App Store Connect s, its tokens issued now.
func newClient(s *asctest.Server) *asc.Client {
	return &asc.Client{Key: s.Key, HTTP: s.HTTP, Base: s.Base, Fix: fix, Now: func() time.Time { return now }}
}

// app asks c for Ferry's app.
func app(ctx context.Context, c *asc.Client) error {
	_, err := c.App(ctx, "com.example.ferry")
	return err
}

// upload asks c for Ferry 1.2.3's uploads.
func upload(ctx context.Context, c *asc.Client) error {
	_, err := c.Uploads(ctx, ferry)
	return err
}

func TestClient_FindsTheAppByItsBundleID(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.AddApp("com.example.other", "999")
	s.AddApp("com.example.ferry", "1234567890")

	id, err := newClient(s).App(t.Context(), "com.example.ferry")

	if err != nil || id != "1234567890" {
		t.Errorf("App(com.example.ferry) = %q, %v, want 1234567890", id, err)
	}
	if want := []string{"apps?filter[bundleId]=com.example.ferry&fields[apps]=bundleId"}; !slices.Equal(s.Paths(), want) {
		t.Errorf("App(com.example.ferry) asked %q, want %q", s.Paths(), want)
	}
}

func TestClient_NoAppSaysWhereToAddIt(t *testing.T) {
	t.Parallel()
	s := newServer(t)

	_, err := newClient(s).App(t.Context(), "com.example.ferry")

	refusedWith(t, err, "App Store Connect has no app with the bundle ID com.example.ferry", "add it at https://appstoreconnect.apple.com/apps, then run press again")
}

func TestClient_UnansweredSaysNoNetworkFailsTheSame(t *testing.T) {
	t.Parallel()
	const askedApp = "App Store Connect didn't answer apps?filter[bundleId]=com.example.ferry&fields[apps]=bundleId: "
	tests := []struct {
		name   string
		breaks func(*asctest.Server)
		ask    func(context.Context, *asc.Client) error
		want   string
	}{
		{
			name:   "a server that's down",
			breaks: func(s *asctest.Server) { s.Down(1) },
			ask:    app,
			want:   askedApp + "The service is unavailable.: Try again later.; no network fails the same way",
		},
		{
			name:   "too many questions",
			breaks: func(s *asctest.Server) { s.Process(ferry, asctest.Answer{Status: http.StatusTooManyRequests}) },
			ask:    upload,
			want:   "App Store Connect didn't answer " + uploads + ": The request rate limit has been reached.: We've received too many requests for this API. Please wait and try again or slow down your request rate.; no network fails the same way",
		},
		{
			name:   "nothing answering",
			breaks: (*asctest.Server).Close,
			ask:    app,
			want:   askedApp + "it didn't answer within 60 seconds; no network fails the same way",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newServer(t)
				s.AddApp("com.example.ferry", "1234567890")
				tt.breaks(s)

				err := tt.ask(t.Context(), newClient(s))

				refusedWith(t, err, tt.want, fix)
				if !errors.Is(err, asc.ErrUnanswered) {
					t.Errorf("App() error = %v, want it to match ErrUnanswered", err)
				}
			})
		})
	}
}

func TestClient_TheRunsEndIsntUnanswered(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newServer(t)
		s.Close()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		_, err := newClient(s).App(ctx, "com.example.ferry")

		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, asc.ErrUnanswered) {
			t.Errorf("App() once the run's context ended = %v, want the context's error, not ErrUnanswered", err)
		}
	})
}

func TestClient_ARefusalFailsAtOnce(t *testing.T) {
	t.Parallel()
	const asked = "App Store Connect refused " + uploads + ": "
	tests := []struct {
		name     string
		answer   asctest.Answer
		other    bool
		wantWhat string
		wantFix  string
	}{
		{
			name: "a key Apple doesn't take", other: true,
			wantWhat: asked + "Authentication credentials are missing or invalid.: the key didn't sign it",
			wantFix:  tokenFix,
		},
		{
			name: "a key without the access", answer: asctest.Answer{Status: http.StatusForbidden},
			wantWhat: asked + "This request is forbidden for security reasons: The API key in use does not allow this request",
			wantFix:  keyFix,
		},
		{
			name: "agreements missing or expired", answer: asctest.Answer{Status: http.StatusForbidden, Code: "FORBIDDEN.REQUIRED_AGREEMENTS_MISSING_OR_EXPIRED"},
			wantWhat: asked + "A required agreement is missing or has expired.: This request requires an in-effect agreement that has not been signed or has expired.",
			wantFix:  "accept the agreements in App Store Connect, Business",
		},
		{
			name: "nothing there", answer: asctest.Answer{Status: http.StatusNotFound},
			wantWhat: asked + "The specified resource does not exist: The path provided does not match a defined resource type.",
		},
		{
			name: "a question Apple can't read", answer: asctest.Answer{Status: http.StatusBadRequest},
			wantWhat: asked + "A parameter has an invalid value: The value provided is not valid for this parameter.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			s.Process(ferry, tt.answer)
			c := newClient(s)
			if tt.other {
				_, c.Key = newKey(t)
			}

			err := upload(t.Context(), c)

			refusedWith(t, err, tt.wantWhat, tt.wantFix)
			if errors.Is(err, asc.ErrUnanswered) || failure.ExitCode(err) != 1 {
				t.Errorf("a refusal = %v, exit %d, want a failure, exit 1, never asked again", err, failure.ExitCode(err))
			}
		})
	}
}

func TestClient_AStaleTokenIsTheClocksToPutRight(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.Clock = func() time.Time { return now.Add(time.Hour) }

	err := upload(t.Context(), newClient(s))

	refusedWith(t, err, "App Store Connect refused "+uploads+": Authentication credentials are missing or invalid.: it isn't live at "+
		itoa(now.Add(time.Hour).Unix())+": issued "+itoa(now.Unix())+", expiring "+itoa(now.Add(20*time.Minute).Unix()), tokenFix)
}

func TestClient_ReadsEachUploadAndWhatItsChecksFound(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	errs := []asc.Issue{{Code: "90161", Description: "Invalid Provisioning Profile. The provisioning profile included in the bundle com.example.ferry [Payload/Ferry.app] is invalid."}}
	warnings := []asc.Issue{{Code: "90683", Description: "Missing purpose string in Info.plist. Your app's code references one or more APIs that access sensitive user data."}}
	s.Process(ferry, asctest.Answer{Uploads: []asctest.Upload{
		{ID: "upload-1", State: asc.UploadStateAwaitingUpload, Created: "2026-11-26T09:40:00Z"},
		{ID: "upload-2", State: asc.UploadStateFailed, Errors: errs, Warnings: warnings, Created: "2026-11-26T01:45:00.000-08:00"},
		{ID: "upload-3", State: asc.UploadStateProcessing},
	}})

	got, err := newClient(s).Uploads(t.Context(), ferry)

	want := []asc.Upload{
		{ID: "upload-1", State: asc.UploadStateAwaitingUpload, Created: time.Date(2026, 11, 26, 9, 40, 0, 0, time.UTC)},
		{ID: "upload-2", State: asc.UploadStateFailed, Errors: errs, Warnings: warnings, Created: time.Date(2026, 11, 26, 9, 45, 0, 0, time.UTC)},
		{ID: "upload-3", State: asc.UploadStateProcessing},
	}
	if err != nil || !slices.EqualFunc(got, want, sameUpload) {
		t.Errorf("Uploads() = %+v, %v, want %+v", got, err, want)
	}
	if !slices.Equal(s.Paths(), []string{uploads}) {
		t.Errorf("Uploads() asked %q, want %q", s.Paths(), uploads)
	}
}

func sameUpload(a, b asc.Upload) bool {
	return a.ID == b.ID && a.State == b.State && a.Created.Equal(b.Created) && slices.Equal(a.Errors, b.Errors) && slices.Equal(a.Warnings, b.Warnings)
}

func TestUploadState_DocumentedAreApplesFour(t *testing.T) {
	t.Parallel()
	tests := []struct {
		state      asc.UploadState
		documented bool
		received   bool
	}{
		{state: asc.UploadStateAwaitingUpload, documented: true},
		{state: asc.UploadStateProcessing, documented: true, received: true},
		{state: asc.UploadStateComplete, documented: true, received: true},
		{state: asc.UploadStateFailed, documented: true},
		{state: "VALIDATING"},
		{state: ""},
	}
	for _, tt := range tests {
		t.Run(string(tt.state), func(t *testing.T) {
			t.Parallel()
			if got := tt.state.Documented(); got != tt.documented {
				t.Errorf("%q.Documented() = %v, want %v", tt.state, got, tt.documented)
			}
			if got := tt.state.Received(); got != tt.received {
				t.Errorf("%q.Received() = %v, want %v", tt.state, got, tt.received)
			}
		})
	}
}

func TestLeading_IsTheUploadFurthestOnThenTheNewest(t *testing.T) {
	t.Parallel()
	older, newer := time.Date(2026, 11, 26, 9, 40, 0, 0, time.UTC), time.Date(2026, 11, 26, 9, 45, 0, 0, time.UTC)
	tests := []struct {
		name    string
		uploads []asc.Upload
		want    asc.Upload
		found   bool
	}{
		{name: "none", found: false},
		{
			name:    "a complete upload beside a newer duplicate refused",
			uploads: []asc.Upload{{State: asc.UploadStateComplete, Created: older}, {State: asc.UploadStateFailed, Created: newer}},
			want:    asc.Upload{State: asc.UploadStateComplete, Created: older}, found: true,
		},
		{
			name:    "processing ahead of one never finished",
			uploads: []asc.Upload{{State: asc.UploadStateAwaitingUpload, Created: newer}, {State: asc.UploadStateProcessing, Created: older}},
			want:    asc.Upload{State: asc.UploadStateProcessing, Created: older}, found: true,
		},
		{
			name:    "one never finished ahead of one refused",
			uploads: []asc.Upload{{State: asc.UploadStateFailed, Created: newer}, {State: asc.UploadStateAwaitingUpload, Created: older}},
			want:    asc.Upload{State: asc.UploadStateAwaitingUpload, Created: older}, found: true,
		},
		{
			name:    "a state Apple adds ahead of one never finished",
			uploads: []asc.Upload{{State: asc.UploadStateAwaitingUpload, Created: newer}, {State: "VALIDATING", Created: older}},
			want:    asc.Upload{State: "VALIDATING", Created: older}, found: true,
		},
		{
			name:    "the newer of two refused, listed last",
			uploads: []asc.Upload{{State: asc.UploadStateFailed, Created: older}, {State: asc.UploadStateFailed, Created: newer, Errors: []asc.Issue{{Code: "90161"}}}},
			want:    asc.Upload{State: asc.UploadStateFailed, Created: newer, Errors: []asc.Issue{{Code: "90161"}}}, found: true,
		},
		{
			name:    "the newer of two refused, listed first",
			uploads: []asc.Upload{{State: asc.UploadStateFailed, Created: newer, Errors: []asc.Issue{{Code: "90161"}}}, {State: asc.UploadStateFailed, Created: older}},
			want:    asc.Upload{State: asc.UploadStateFailed, Created: newer, Errors: []asc.Issue{{Code: "90161"}}}, found: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, found := asc.Leading(tt.uploads)
			if found != tt.found || !sameUpload(got, tt.want) {
				t.Errorf("Leading() = %+v, %v, want %+v, %v", got, found, tt.want, tt.found)
			}
		})
	}
}

func TestClient_ReadsTheNewestUploadListedFirstOrLast(t *testing.T) {
	t.Parallel()
	issues := []asc.Issue{{Code: "90161", Description: "Invalid Provisioning Profile."}}
	older := asctest.Upload{ID: "upload-1", State: asc.UploadStateFailed, Created: "2026-11-26T09:40:00Z"}
	newer := asctest.Upload{ID: "upload-2", State: asc.UploadStateFailed, Errors: issues, Created: "2026-11-26T01:45:00.000-08:00"}
	tests := []struct {
		name    string
		uploads []asctest.Upload
	}{
		{name: "listed last", uploads: []asctest.Upload{older, newer}},
		{name: "listed first", uploads: []asctest.Upload{newer, older}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t)
			s.Process(ferry, asctest.Answer{Uploads: tt.uploads})

			uploads, err := newClient(s).Uploads(t.Context(), ferry)
			got, _ := asc.Leading(uploads)

			if err != nil || !slices.Equal(got.Errors, issues) {
				t.Errorf("the leading upload of two refused = %+v, %v, want the newest, whose errors are %+v", got, err, issues)
			}
		})
	}
}

func TestClient_ReadsABuildsProcessing(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.Process(ferry, asctest.Answer{Uploads: []asctest.Upload{{ID: "upload-1", State: asc.UploadStateComplete}}, Build: asc.ProcessingStateValid})
	c := newClient(s)

	if _, err := c.Uploads(t.Context(), ferry); err != nil {
		t.Fatalf("Uploads() error = %v", err)
	}
	got, err := c.Processing(t.Context(), ferry)

	if err != nil || got != asc.ProcessingStateValid {
		t.Errorf("Processing() = %q, %v, want VALID", got, err)
	}
	if s.Paths()[1] != builds {
		t.Errorf("Processing() asked %q, want %q", s.Paths()[1], builds)
	}
}

func TestClient_WhatIsntListedYetIsNone(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	c := newClient(s)

	uploads, uploadErr := c.Uploads(t.Context(), ferry)
	build, buildErr := c.Processing(t.Context(), ferry)

	if len(uploads) != 0 || uploadErr != nil || build != "" || buildErr != nil {
		t.Errorf("an upload and build not listed = %+v, %v and %q, %v, want neither", uploads, uploadErr, build, buildErr)
	}
}

func TestClient_AnotherPlatformsBuildIsntThisOnes(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.Process(ferry, asctest.Answer{Uploads: []asctest.Upload{{ID: "upload-1", State: asc.UploadStateComplete}}})
	mac := ferry
	mac.Platform = asc.PlatformMacOS

	uploads, err := newClient(s).Uploads(t.Context(), mac)

	if err != nil || len(uploads) != 0 {
		t.Errorf("Uploads() of the Mac's build, where only iOS's is listed = %+v, %v, want none", uploads, err)
	}
}

func TestPlatformOf_NamesEachSDKsPlatform(t *testing.T) {
	t.Parallel()
	tests := []struct {
		sdk   string
		want  asc.Platform
		found bool
	}{
		{sdk: "iphoneos", want: asc.PlatformIOS, found: true},
		{sdk: "macosx", want: asc.PlatformMacOS, found: true},
		{sdk: "appletvos", want: asc.PlatformTVOS, found: true},
		{sdk: "xros", want: asc.PlatformVisionOS, found: true},
		{sdk: "watchos"},
		{sdk: "iphonesimulator"},
		{sdk: ""},
	}
	for _, tt := range tests {
		t.Run(tt.sdk, func(t *testing.T) {
			t.Parallel()
			if got, found := asc.PlatformOf(tt.sdk); got != tt.want || found != tt.found {
				t.Errorf("PlatformOf(%q) = %q, %v, want %q, %v", tt.sdk, got, found, tt.want, tt.found)
			}
		})
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func refusedWith(t *testing.T, err error, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure", err)
	}
	if e.What != what || e.Fix != fix {
		t.Errorf("refused\n%q, fix %q\nwant\n%q, fix %q", e.What, e.Fix, what, fix)
	}
}
