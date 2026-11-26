package notary_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/leeovery/press/internal/notary"
)

// notarytoolSeeds are what notarytool prints to stdout with
// --output-format json, and what it prints where it gives no JSON.
func notarytoolSeeds() []string {
	return []string{
		`{"id":"11111111-2222-3333-4444-000000000001","message":"Successfully uploaded file","path":"/Users/someone/notarise.zip"}`,
		`{"id":"11111111-2222-3333-4444-000000000001","message":"Processing complete","status":"Accepted"}`,
		`{"id":"11111111-2222-3333-4444-000000000001","message":"Processing complete","status":"Invalid"}`,
		"Error: HTTP status code: 401. Unable to authenticate. Invalid issuer, key id, or private key.",
		"",
	}
}

func FuzzSubmissionID(f *testing.F) {
	for _, seed := range notarytoolSeeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, out string) {
		id := notary.SubmissionID(out)
		if id == "" {
			return
		}
		again, err := json.Marshal(map[string]string{"id": id})
		if err != nil || notary.SubmissionID(string(again)) != id {
			t.Errorf("SubmissionID(%q) = %q, which reads back from %s as %q, %v", out, id, again, notary.SubmissionID(string(again)), err)
		}
	})
}

func FuzzAnsweredStatus(f *testing.F) {
	for _, seed := range notarytoolSeeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, out string) {
		status := notary.AnsweredStatus(out)
		if status == "" {
			return
		}
		again, err := json.Marshal(map[string]notary.Status{"status": status})
		if err != nil || notary.AnsweredStatus(string(again)) != status {
			t.Errorf("AnsweredStatus(%q) = %q, which reads back from %s as %q, %v", out, status, again, notary.AnsweredStatus(string(again)), err)
		}
	})
}
