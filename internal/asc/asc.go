// Package asc is App Store Connect's API, asked in-process with a token the
// team key signs: the app a bundle ID names, and how Apple's processing of
// a build uploaded stands. The token lives in a request's header alone,
// never in a log, an error or a command.
package asc

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/format"
)

// answerWait is how long App Store Connect has to answer a question.
const answerWait = 60 * time.Second

// maxAnswer is the most of an answer press reads.
const maxAnswer = 4 << 20

// ErrUnanswered is App Store Connect not answering a question: no answer,
// none in time, a server's error, a limit on how often it's asked, or an
// answer that can't be read. A wait on Apple's processing asks it again; a
// question App Store Connect refuses is never asked again.
var ErrUnanswered = errors.New("App Store Connect didn't answer")

// keyAccess is where a team's App Store Connect keys, and their access, are
// seen to.
const keyAccess = "https://appstoreconnect.apple.com/access/integrations/api"

// Client asks App Store Connect's API at Base, through HTTP, signed in with
// Key. Its token is made once and reused, so one Client serves a run.
type Client struct {
	Key  config.ASCKey
	HTTP *http.Client
	// Base is the API's address, ending /v1/.
	Base string
	// Fix is what puts the key right on this Mac, said with any failure
	// reading it or signing in with it.
	Fix string
	// Now is the clock a token is issued by.
	Now func() time.Time

	mu    sync.Mutex // guards token and made
	token string
	made  time.Time
}

// resource is one of what an answer lists: its id and its attributes.
type resource[A any] struct {
	ID         string `json:"id"`
	Attributes A      `json:"attributes"`
}

// answer is an answer's list of resources, nil where it lists nothing.
type answer[A any] struct {
	Data *[]resource[A] `json:"data"`
}

// apiError is one of the errors an answer refusing a question gives.
type apiError struct {
	Code   string `json:"code"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// apiErrors are the errors an answer refusing a question gives.
type apiErrors struct {
	Errors []apiError `json:"errors"`
}

// agreementsMissing is the code of a refusal of a team that hasn't
// accepted Apple's agreements, or whose agreements have expired.
const agreementsMissing = "FORBIDDEN.REQUIRED_AGREEMENTS_MISSING_OR_EXPIRED"

// list asks App Store Connect for path, below its Base, and is what its
// answer lists.
func list[A any](ctx context.Context, c *Client, path string) ([]resource[A], error) {
	body, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	var a answer[A]
	if err := json.Unmarshal(body, &a); err != nil {
		return nil, c.unanswered(path, "its answer can't be read: "+err.Error())
	}
	if a.Data == nil {
		return nil, c.unanswered(path, "its answer lists nothing: "+clip(body))
	}
	return *a.Data, nil
}

// get is App Store Connect's answer to a GET of path, below its Base, asked
// with the token in its header, within a minute.
func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	token, err := c.Token(c.Now())
	if err != nil {
		return nil, err
	}
	asking, cancel := context.WithTimeout(ctx, answerWait)
	defer cancel()
	req, err := http.NewRequestWithContext(asking, http.MethodGet, c.Base+path, nil)
	if err != nil {
		return nil, fmt.Errorf("ask App Store Connect for %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, c.doFailed(ctx, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return nil, c.doFailed(ctx, path, err)
	}
	if resp.StatusCode/100 == 2 {
		return body, nil
	}
	errs := errorsOf(body)
	if resp.StatusCode/100 == 5 || resp.StatusCode == http.StatusTooManyRequests {
		return nil, c.unanswered(path, refusal(resp.Status, errs))
	}
	return nil, failure.Fail(fmt.Sprintf("App Store Connect refused %s: %s", path, refusal(resp.Status, errs)), c.refusalFix(resp.StatusCode, errs))
}

// refusalFix is how to put right App Store Connect refusing a question
// with status, for errs: one asked again is refused again. A team's
// agreements missing or expired are accepted again; a key it doesn't take,
// or a token, which it takes only while it's live by the Mac's clock, is
// the key's or the clock's to put right; a key whose access doesn't reach
// what's asked, the key's.
func (c *Client) refusalFix(status int, errs []apiError) string {
	key := ""
	switch {
	case status == http.StatusForbidden && slices.ContainsFunc(errs, func(e apiError) bool { return e.Code == agreementsMissing }):
		return "accept the agreements in App Store Connect, Business"
	case status == http.StatusUnauthorized:
		key = fmt.Sprintf("App Store Connect takes the key %s only while it's active, and with access to the team's apps, and its tokens only while they're live by this Mac's clock: see to the key at %s, and check the clock is right", c.Key.KeyID, keyAccess)
	case status == http.StatusForbidden:
		key = fmt.Sprintf("App Store Connect takes the key %s only while it's active, and with access to the team's apps: see to it at %s", c.Key.KeyID, keyAccess)
	default:
		return ""
	}
	if c.Fix == "" {
		return key
	}
	return key + ". " + c.Fix
}

// doFailed is err, met asking for path: the run's end, where it ended, else
// App Store Connect not answering.
func (c *Client) doFailed(ctx context.Context, path string, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("ask App Store Connect for %s: %w", path, ctxErr)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return c.unanswered(path, "it didn't answer within "+format.Seconds(answerWait))
	}
	if u, isURL := errors.AsType[*url.Error](err); isURL {
		err = u.Err
	}
	return c.unanswered(path, err.Error())
}

// unanswered is App Store Connect not answering path, for why.
func (c *Client) unanswered(path, why string) error {
	return &failure.Error{
		What: fmt.Sprintf("App Store Connect didn't answer %s: %s; no network fails the same way", path, why),
		Fix:  c.Fix,
		Err:  ErrUnanswered,
	}
}

// errorsOf are the errors an answer's body gives, none where it gives none
// that can be read.
func errorsOf(body []byte) []apiError {
	var a apiErrors
	if err := json.Unmarshal(body, &a); err != nil {
		return nil
	}
	return a.Errors
}

// refusal is why an answer with status refused a question: Apple's errors,
// errs, where it gives any, else the status.
func refusal(status string, errs []apiError) string {
	if len(errs) == 0 {
		return status
	}
	var said []string
	for _, e := range errs {
		said = append(said, e.Title+": "+e.Detail)
	}
	return strings.Join(said, "; ")
}

// clip is body as an error says it: on one line, and no longer than a line
// can hold.
func clip(body []byte) string {
	const most = 200
	compact := jsontext.Value(slices.Clone(body))
	if err := compact.Compact(); err != nil {
		compact = jsontext.Value(strings.Join(strings.Fields(string(body)), " "))
	}
	if runes := []rune(string(compact)); len(runes) > most {
		return string(runes[:most]) + "…"
	}
	return string(compact)
}

// App is the App Store Connect ID of the app whose bundle ID is bundle.
func (c *Client) App(ctx context.Context, bundle string) (string, error) {
	type app struct {
		BundleID string `json:"bundleId"`
	}
	path := "apps?filter[bundleId]=" + url.QueryEscape(bundle) + "&fields[apps]=bundleId"
	apps, err := list[app](ctx, c, path)
	if err != nil {
		return "", err
	}
	for _, a := range apps {
		if a.Attributes.BundleID == bundle {
			return a.ID, nil
		}
	}
	return "", failure.Fail("App Store Connect has no app with the bundle ID "+bundle, "add it at https://appstoreconnect.apple.com/apps, then run press again")
}
