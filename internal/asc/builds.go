package asc

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"
	"time"
)

// Platform is a platform App Store Connect files builds under.
type Platform string

// The platforms App Store Connect files builds under.
const (
	PlatformIOS      Platform = "IOS"
	PlatformMacOS    Platform = "MAC_OS"
	PlatformTVOS     Platform = "TV_OS"
	PlatformVisionOS Platform = "VISION_OS"
)

// PlatformOf is the platform of an app built with the SDK sdk, as Xcode
// names a platform's SDK, iphoneos; false for one App Store Connect files
// no builds under.
func PlatformOf(sdk string) (Platform, bool) {
	p, found := map[string]Platform{
		"iphoneos":  PlatformIOS,
		"macosx":    PlatformMacOS,
		"appletvos": PlatformTVOS,
		"xros":      PlatformVisionOS,
	}[sdk]
	return p, found
}

// Build names a build of an app: its App Store Connect ID, the version
// short, its build number, and its platform.
type Build struct {
	App, Short, Number string
	Platform           Platform
}

// UploadState is where App Store Connect's handling of a build upload
// stands. It's Apple's vocabulary, so a state it adds is taken as it comes.
type UploadState string

// The upload states Apple has.
const (
	// UploadStateAwaitingUpload is an upload started and never finished:
	// Apple doesn't have the binary.
	UploadStateAwaitingUpload UploadState = "AWAITING_UPLOAD"
	// UploadStateProcessing is an upload Apple has, and is checking.
	UploadStateProcessing UploadState = "PROCESSING"
	// UploadStateComplete is an upload Apple has taken: its build is
	// processed next.
	UploadStateComplete UploadState = "COMPLETE"
	// UploadStateFailed is an upload Apple refused.
	UploadStateFailed UploadState = "FAILED"
)

// Documented reports whether s is one of the four states Apple documents an
// upload in; press acts exactly on those alone.
func (s UploadState) Documented() bool {
	switch s {
	case UploadStateAwaitingUpload, UploadStateProcessing, UploadStateComplete, UploadStateFailed:
		return true
	}
	return false
}

// Received reports whether s is an upload whose binary Apple has: one
// complete, or processing.
func (s UploadState) Received() bool {
	return s == UploadStateComplete || s == UploadStateProcessing
}

// ProcessingState is where Apple's processing of a build stands. It's
// Apple's vocabulary, so a state it adds is taken as it comes.
type ProcessingState string

// The processing states press acts on.
const (
	// ProcessingStateValid is a build processed, on TestFlight.
	ProcessingStateValid ProcessingState = "VALID"
	// ProcessingStateInvalid and ProcessingStateFailed are a build Apple
	// refused once it was uploaded.
	ProcessingStateInvalid ProcessingState = "INVALID"
	ProcessingStateFailed  ProcessingState = "FAILED"
)

// Refused reports whether s is a build Apple refused; any state Apple adds
// is taken as one it hasn't.
func (s ProcessingState) Refused() bool {
	return s == ProcessingStateInvalid || s == ProcessingStateFailed
}

// Upload is a build upload as App Store Connect lists it: its ID, its
// state, what Apple's checks of it found, and when it was made, the zero
// time where Apple doesn't say.
type Upload struct {
	ID               string
	State            UploadState
	Errors, Warnings []Issue
	Created          time.Time
}

// Issue is one of what Apple's checks of an upload found: its code, said as
// ITMS-<code>, and what it says.
type Issue struct {
	Code, Description string
}

// Leading is the upload of uploads that says how Apple's handling of their
// build stands, and whether there's one: the one furthest on, COMPLETE,
// then PROCESSING, then AWAITING_UPLOAD, then FAILED, and the newest of
// those. A complete upload beside a duplicate Apple refused is the build
// Apple has.
func Leading(uploads []Upload) (Upload, bool) {
	var lead Upload
	found := false
	for _, u := range uploads {
		if !found || ahead(u, lead) {
			lead, found = u, true
		}
	}
	return lead, found
}

// ahead reports whether a says more of how its build stands than b: it's
// further on, or as far and newer.
func ahead(a, b Upload) bool {
	if ra, rb := rank(a.State), rank(b.State); ra != rb {
		return ra < rb
	}
	return a.Created.After(b.Created)
}

// rank orders upload states by how far on Apple's handling of a build is,
// the furthest first. A state Apple adds is taken as an upload Apple may
// have, so ahead of one it doesn't.
func rank(s UploadState) int {
	switch s {
	case UploadStateComplete:
		return 0
	case UploadStateProcessing:
		return 1
	case UploadStateAwaitingUpload:
		return 3
	case UploadStateFailed:
		return 4
	}
	return 2
}

// uploadAttributes are a build upload's attributes, as the API lists them.
type uploadAttributes struct {
	Version string `json:"cfBundleVersion"`
	Short   string `json:"cfBundleShortVersionString"`
	// Created is when the upload was made, as RFC 3339 has it.
	Created string `json:"createdDate"`
	State   struct {
		State    string      `json:"state"`
		Errors   []issueWire `json:"errors"`
		Warnings []issueWire `json:"warnings"`
	} `json:"state"`
}

// issueWire is an issue as the API lists it: its code a string or a number.
type issueWire struct {
	Code        jsontext.Value `json:"code"`
	Description string         `json:"description"`
}

// Uploads are the uploads of b, as App Store Connect lists them: an upload
// sent again is listed beside the one before.
func (c *Client) Uploads(ctx context.Context, b Build) ([]Upload, error) {
	path := "apps/" + url.PathEscape(b.App) + "/buildUploads?filter[cfBundleVersion]=" + url.QueryEscape(b.Number) +
		"&filter[cfBundleShortVersionString]=" + url.QueryEscape(b.Short) +
		"&filter[platform]=" + url.QueryEscape(string(b.Platform)) +
		"&fields[buildUploads]=cfBundleVersion,cfBundleShortVersionString,createdDate,state&limit=200"
	listed, err := list[uploadAttributes](ctx, c, path)
	if err != nil {
		return nil, err
	}
	var uploads []Upload
	for _, u := range listed {
		if a := u.Attributes; a.Version == b.Number && a.Short == b.Short {
			uploads = append(uploads, uploadOf(u.ID, a))
		}
	}
	return uploads, nil
}

// uploadOf is the Upload id, as the API's attributes a say it.
func uploadOf(id string, a uploadAttributes) Upload {
	created, err := time.Parse(time.RFC3339, a.Created)
	if err != nil {
		created = time.Time{}
	}
	return Upload{
		ID:     id,
		State:  UploadState(a.State.State),
		Errors: issuesOf(a.State.Errors), Warnings: issuesOf(a.State.Warnings),
		Created: created,
	}
}

func issuesOf(wire []issueWire) []Issue {
	var issues []Issue
	for _, w := range wire {
		issues = append(issues, Issue{Code: codeOf(w.Code), Description: w.Description})
	}
	return issues
}

// codeOf is an issue's code as its text: a string's, else the value as the
// API wrote it, "?" where it gave none.
func codeOf(v jsontext.Value) string {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return cmp.Or(s, "?")
	}
	if len(v) == 0 || string(v) == "null" {
		return "?"
	}
	return string(v)
}

// buildAttributes are a build's attributes, as the API lists them.
type buildAttributes struct {
	Version         string `json:"version"`
	ProcessingState string `json:"processingState"`
}

// Processing is where Apple's processing of b stands, "" where App Store
// Connect lists no such build yet.
func (c *Client) Processing(ctx context.Context, b Build) (ProcessingState, error) {
	path := "builds?filter[app]=" + url.QueryEscape(b.App) + "&filter[version]=" + url.QueryEscape(b.Number) +
		"&filter[preReleaseVersion.version]=" + url.QueryEscape(b.Short) +
		"&filter[preReleaseVersion.platform]=" + url.QueryEscape(string(b.Platform)) +
		"&fields[builds]=version,processingState&limit=200"
	builds, err := list[buildAttributes](ctx, c, path)
	if err != nil {
		return "", err
	}
	for _, found := range builds {
		if found.Attributes.Version == b.Number {
			return ProcessingState(found.Attributes.ProcessingState), nil
		}
	}
	return "", nil
}
