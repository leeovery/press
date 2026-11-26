// Package asctest is an App Store Connect for tests: an in-memory httptest
// server answering the API calls press makes from what a test tells it,
// each token checked as Apple checks it, against a key it makes and writes
// for the test. Tests alone import it.
package asctest

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/press/internal/asc"
	"github.com/leeovery/press/internal/config"
)

// The made-up key App Store Connect takes tokens signed by.
const (
	KeyID  = "KEY1234567"
	Issuer = "00000000-0000-0000-0000-000000000000"
)

// Server is a simulated App Store Connect.
type Server struct {
	// Base is the API's address, as asc.Client's Base takes it; HTTP is a
	// client that reaches it.
	Base string
	HTTP *http.Client
	// Key is the team key it takes tokens signed by, its .p8 written in a
	// folder of the test's; Public checks a token's signature.
	Key    config.ASCKey
	Public *ecdsa.PublicKey
	// Clock is the time a token must be live at, from when it was issued
	// until it expires: time.Now, unless a test sets the clock its run
	// issues tokens by.
	Clock func() time.Time

	t   testing.TB
	srv *httptest.Server

	mu         sync.Mutex // guards what follows
	apps       map[string]string
	processing map[asc.Build][]Answer
	asked      map[asc.Build]int
	down       int
	tokens     []string
	paths      []string
}

// Answer is how Apple's processing of a build stands when it's asked.
type Answer struct {
	// Uploads are the build's uploads, in the order App Store Connect lists
	// them, none where none is listed yet.
	Uploads []Upload
	// Build is the build's processing state, "" where none is listed yet.
	Build asc.ProcessingState
	// Status, where it's set, refuses the asking of the build upload with
	// that HTTP status, as Apple does: 503 a server that's down, 429 too many
	// questions, 401 a key it doesn't take, 403 one whose access doesn't
	// reach the app. Code, where it's set, is the refusal's code, where it
	// isn't the status's usual one.
	Status int
	Code   string
}

// Upload is an upload of a build, as App Store Connect lists it: its ID,
// which an upload keeps from one answer to the next; its state and what
// Apple's checks of it found; and when it was made, as the API writes it,
// RFC 3339, "" where it doesn't say.
type Upload struct {
	ID               string
	State            asc.UploadState
	Errors, Warnings []asc.Issue
	Created          string
}

// refusal is an error as the API refuses a question with it.
type refusal struct{ code, title, detail string }

// refusals are the errors Apple's API refuses a question with, by status.
var refusals = map[int]refusal{
	http.StatusBadRequest:         {"PARAMETER_ERROR.INVALID", "A parameter has an invalid value", "The value provided is not valid for this parameter."},
	http.StatusUnauthorized:       {"NOT_AUTHORIZED", "Authentication credentials are missing or invalid.", "Provide a properly configured and signed bearer token, and make sure that it has not expired."},
	http.StatusForbidden:          {"FORBIDDEN_ERROR", "This request is forbidden for security reasons", "The API key in use does not allow this request"},
	http.StatusNotFound:           {"NOT_FOUND", "The specified resource does not exist", "The path provided does not match a defined resource type."},
	http.StatusTooManyRequests:    {"RATE_LIMIT_EXCEEDED", "The request rate limit has been reached.", "We've received too many requests for this API. Please wait and try again or slow down your request rate."},
	http.StatusServiceUnavailable: {"SERVICE_UNAVAILABLE", "The service is unavailable.", "Try again later."},
}

// coded are the errors Apple's API refuses a question with, by their code,
// where it isn't their status's usual one.
var coded = map[string]refusal{
	"FORBIDDEN.REQUIRED_AGREEMENTS_MISSING_OR_EXPIRED": {"FORBIDDEN.REQUIRED_AGREEMENTS_MISSING_OR_EXPIRED", "A required agreement is missing or has expired.", "This request requires an in-effect agreement that has not been signed or has expired."},
}

// New is an App Store Connect for tb, its key's .p8 written in a temporary
// folder of tb's.
func New(tb testing.TB) *Server {
	tb.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	s := &Server{
		Key:        config.ASCKey{KeyID: KeyID, Issuer: Issuer, Path: writeKey(tb, key)},
		Public:     &key.PublicKey,
		Clock:      time.Now,
		t:          tb,
		apps:       map[string]string{},
		processing: map[asc.Build][]Answer{},
		asked:      map[asc.Build]int{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/apps", s.serveApps)
	mux.HandleFunc("GET /v1/apps/{id}/buildUploads", s.serveUploads)
	mux.HandleFunc("GET /v1/builds", s.serveBuilds)
	mux.HandleFunc("/", s.serveUnexpected)
	s.srv = httptest.NewTestServer(tb, s.guard(mux))
	s.HTTP = s.srv.Client()
	s.Base = s.srv.URL + "/v1/"
	return s
}

// writeKey writes key as App Store Connect gives a key, a PKCS#8 .p8.
func writeKey(tb testing.TB, key *ecdsa.PrivateKey) string {
	tb.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		tb.Fatal(err)
	}
	path := filepath.Join(tb.TempDir(), "AuthKey_"+KeyID+".p8")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		tb.Fatal(err)
	}
	return path
}

// AddApp adds the app whose bundle ID is bundle, its App Store Connect ID
// id.
func (s *Server) AddApp(bundle, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apps[bundle] = id
}

// Process has App Store Connect answer each asking of how b's upload
// stands with the next of answers, and the last again once they're all
// given; and each asking of how b's processing stands with the answer taken
// last.
func (s *Server) Process(b asc.Build, answers ...Answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processing[b] = slices.Clone(answers)
}

// Down refuses the next n questions, as a server that's down does.
func (s *Server) Down(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = n
}

// Close stops the server, so nothing answers.
func (s *Server) Close() { s.srv.Close() }

// Tokens are the tokens each question was asked with, in order.
func (s *Server) Tokens() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.tokens)
}

// Paths are the questions asked, each below Base, in order.
func (s *Server) Paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.paths)
}

// guard notes each question, then refuses it where its token isn't one
// Apple takes, or the server is down; else answers it with next.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		s.paths = append(s.paths, strings.TrimPrefix(r.URL.Path, "/v1/")+"?"+r.URL.RawQuery)
		s.tokens = append(s.tokens, token)
		down := s.down > 0
		if down {
			s.down--
		}
		s.mu.Unlock()
		if err := s.check(token); err != nil {
			refuse(w, http.StatusUnauthorized, refusal{"NOT_AUTHORIZED", refusals[http.StatusUnauthorized].title, err.Error()})
			return
		}
		if down {
			refuse(w, http.StatusServiceUnavailable, refusals[http.StatusServiceUnavailable])
			return
		}
		next.ServeHTTP(w, r)
	})
}

// check refuses token where Apple would: not an ES256 JWT of the key, the
// issuer and the audience, each named as Apple names it; living longer than
// 20 minutes; or not live by Clock.
func (s *Server) check(token string) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("not a JWT")
	}
	type header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	var head header
	if err := decode(parts[0], &head); err != nil || head != (header{Alg: "ES256", Kid: KeyID, Typ: "JWT"}) {
		return fmt.Errorf("its header is %+v", head)
	}
	var claims struct {
		Iss string `json:"iss"`
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
		Aud string `json:"aud"`
	}
	if err := decode(parts[1], &claims); err != nil || claims.Iss != Issuer || claims.Aud != "appstoreconnect-v1" {
		return fmt.Errorf("its claims are %+v", claims)
	}
	if life := claims.Exp - claims.Iat; life <= 0 || life > int64(asc.TokenLife/time.Second) {
		return fmt.Errorf("it lives %d seconds", life)
	}
	if now := s.Clock().Unix(); now < claims.Iat || now >= claims.Exp {
		return fmt.Errorf("it isn't live at %d: issued %d, expiring %d", now, claims.Iat, claims.Exp)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return errors.New("its signature isn't r and s, 32 bytes each")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(s.Public, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return errors.New("the key didn't sign it")
	}
	return nil
}

// decode reads a JWT's part, base64url JSON, into v, its names matched
// exactly.
func decode(part string, v any) error {
	data, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func (s *Server) serveApps(w http.ResponseWriter, r *http.Request) {
	bundle := r.URL.Query().Get("filter[bundleId]")
	s.mu.Lock()
	id, found := s.apps[bundle]
	s.mu.Unlock()
	var data []any
	if found {
		data = append(data, map[string]any{"type": "apps", "id": id, "attributes": map[string]any{"bundleId": bundle}})
	}
	list(w, data)
}

func (s *Server) serveUploads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	b := asc.Build{
		App: r.PathValue("id"), Short: q.Get("filter[cfBundleShortVersionString]"), Number: q.Get("filter[cfBundleVersion]"),
		Platform: s.platform(r, "filter[platform]"),
	}
	s.mu.Lock()
	a, found := s.next(b)
	s.mu.Unlock()
	if a.Status != 0 {
		refuse(w, a.Status, cmp.Or(coded[a.Code], refusals[a.Status]))
		return
	}
	var data []any
	if found {
		for _, u := range a.Uploads {
			data = append(data, upload(b, u))
		}
	}
	list(w, data)
}

// platform is the platform the question r asks after, as its filter names
// it, which Apple's lists of uploads and builds must name: one that doesn't
// is a test's failure.
func (s *Server) platform(r *http.Request, filter string) asc.Platform {
	p := r.URL.Query().Get(filter)
	if p == "" {
		s.t.Errorf("asctest: %s names no platform, by %s", r.URL.RequestURI(), filter)
	}
	return asc.Platform(p)
}

// upload is u, an upload of b, as the API lists it.
func upload(b asc.Build, u Upload) any {
	attributes := map[string]any{
		"cfBundleVersion": b.Number, "cfBundleShortVersionString": b.Short,
		"state": map[string]any{"state": u.State, "errors": issues(u.Errors), "warnings": issues(u.Warnings)},
	}
	if u.Created != "" {
		attributes["createdDate"] = u.Created
	}
	return map[string]any{"type": "buildUploads", "id": u.ID, "attributes": attributes}
}

func (s *Server) serveBuilds(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	b := asc.Build{
		App: q.Get("filter[app]"), Short: q.Get("filter[preReleaseVersion.version]"), Number: q.Get("filter[version]"),
		Platform: s.platform(r, "filter[preReleaseVersion.platform]"),
	}
	s.mu.Lock()
	a, found := s.current(b)
	s.mu.Unlock()
	var data []any
	if found && a.Build != "" {
		attributes := map[string]any{"version": b.Number, "processingState": a.Build}
		data = append(data, map[string]any{"type": "builds", "id": "build-" + b.Number, "attributes": attributes})
	}
	list(w, data)
}

// next is how b's processing stands as its upload is asked after: the next
// answer; and whether it's being processed.
func (s *Server) next(b asc.Build) (Answer, bool) {
	if len(s.processing[b]) > 0 {
		s.asked[b]++
	}
	return s.current(b)
}

// current is how b's processing stands: the answer taken last, or the first
// where none is; and whether it's being processed.
func (s *Server) current(b asc.Build) (Answer, bool) {
	answers := s.processing[b]
	if len(answers) == 0 {
		return Answer{}, false
	}
	return answers[min(max(s.asked[b], 1), len(answers))-1], true
}

func (s *Server) serveUnexpected(w http.ResponseWriter, r *http.Request) {
	s.t.Errorf("asctest: unexpected question %s %s", r.Method, r.URL.RequestURI())
	refuse(w, http.StatusNotFound, refusals[http.StatusNotFound])
}

func issues(list []asc.Issue) []any {
	out := []any{}
	for _, i := range list {
		out = append(out, map[string]any{"code": i.Code, "description": i.Description})
	}
	return out
}

// list answers with data, as the API lists resources.
func list(w http.ResponseWriter, data []any) {
	if data == nil {
		data = []any{}
	}
	write(w, http.StatusOK, map[string]any{"data": data})
}

// refuse answers with status and the error r, as the API refuses a
// question.
func refuse(w http.ResponseWriter, status int, r refusal) {
	write(w, status, map[string]any{"errors": []any{map[string]any{"status": fmt.Sprint(status), "code": r.code, "title": r.title, "detail": r.detail}}})
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, body, json.Deterministic(true))
}
