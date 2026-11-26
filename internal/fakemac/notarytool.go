package fakemac

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leeovery/press/internal/runner"
)

// The App Store Connect key a new Mac's Apple knows, made up as every value
// here is.
const (
	KeyID  = "KEY1234567"
	Issuer = "00000000-0000-0000-0000-000000000000"
)

// Notary is Apple's notary service, as notarytool reaches it, and what
// Gatekeeper and stapler learn of it.
type Notary struct {
	// KeyID and Issuer name the App Store Connect key notarytool signs in
	// with, its .p8 any file at the path given.
	KeyID  string `json:"keyID"`
	Issuer string `json:"issuer"`
	// Takes is how long Apple takes to answer a submission once it's sent.
	// A wait sleeps until Apple answers, or its --timeout runs out, so a test
	// with a wait to sleep runs in a synctest bubble. It's a test's setting,
	// which no run changes, so the Mac's state leaves it out.
	Takes time.Duration `json:"-"`
	// Submissions are those Apple was sent, in order.
	Submissions []Submission `json:"submissions"`
}

// Submission is one sent to Apple: its ID, when it was sent, and Apple's
// verdict once it answers: Accepted, notarising each signature it holds, by
// its token, or Invalid, for its Issues.
type Submission struct {
	ID        string        `json:"id"`
	Sent      time.Time     `json:"sent"`
	Status    string        `json:"status"`
	Issues    []NotaryIssue `json:"issues"`
	Notarised []string      `json:"notarised"`
}

// NotaryIssue is what Apple's log says is wrong with a code object in a
// submission, by its path in the zip.
type NotaryIssue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func newNotary() *Notary { return &Notary{KeyID: KeyID, Issuer: Issuer} }

// Accept has Apple notarise the code at each path as it's signed now, as an
// accepted submission holding it would.
func (n *Notary) Accept(paths ...string) error {
	s := Submission{ID: submissionID(len(n.Submissions) + 1), Sent: time.Now(), Status: "Accepted"}
	for _, path := range paths {
		b, err := ReadBuilt(path)
		if err != nil {
			return err
		}
		if b.Signature == nil {
			return errors.New("fakemac: Apple notarises nothing unsigned, as " + path + " is")
		}
		s.Notarised = append(s.Notarised, b.Signature.Token)
	}
	n.Submissions = append(n.Submissions, s)
	return nil
}

// notarised reports whether Apple notarised the signature whose token is
// token.
func (n *Notary) notarised(token string) bool {
	return token != "" && slices.ContainsFunc(n.Submissions, func(s Submission) bool {
		return s.Status == "Accepted" && slices.Contains(s.Notarised, token)
	})
}

// submissionID is the nth submission's ID.
func submissionID(n int) string { return fmt.Sprintf("11111111-2222-3333-4444-%012d", n) }

// notarytool simulates xcrun notarytool as press runs it, each verb signed
// in with the App Store Connect key alone: history; submit, which Apple
// judges as it's sent; wait, which sleeps until Apple answers or its
// --timeout runs out; and log. A keychain profile, or any flag press
// doesn't give, fails the test.
func (m *Mac) notarytool(c runner.Command) runner.Result {
	call, read := readNotary(c.Args[1:])
	if !read {
		return m.unexpected(c)
	}
	n := m.Notary
	if refused := n.signIn(call.flags); refused != nil {
		return *refused
	}
	switch call.verb {
	case "submit":
		return m.submit(call.subject)
	case "wait":
		return n.wait(call.subject, call.flags["--timeout"])
	case "log":
		return n.log(call.subject)
	}
	return ok(fmt.Sprintf("Successfully received submission history.\n  %d submissions\n", len(n.Submissions)))
}

// notaryCall is a notarytool command line, read: its verb, the zip or
// submission it's of, and its flags, a bare one's value "".
type notaryCall struct {
	verb, subject string
	flags         map[string]string
}

// notaryFlags are the flags press gives each verb, sorted: the key's, and
// each verb's own.
func notaryFlags() map[string][]string {
	return map[string][]string{
		"history": {"--issuer", "--key", "--key-id"},
		"submit":  {"--issuer", "--key", "--key-id", "--no-wait", "--output-format"},
		"wait":    {"--issuer", "--key", "--key-id", "--output-format", "--timeout"},
		"log":     {"--issuer", "--key", "--key-id"},
	}
}

// readNotary reads args, notarytool's verb and what follows it, and whether
// they're as press gives them: each flag its verb takes, JSON asked for
// where it's asked, and a subject for each verb but history.
func readNotary(args []string) (notaryCall, bool) {
	if len(args) == 0 {
		return notaryCall{}, false
	}
	call := notaryCall{verb: args[0], flags: map[string]string{}}
	want, known := notaryFlags()[call.verb]
	for i := 1; known && i < len(args); i++ {
		switch a := args[i]; {
		case a == "--no-wait":
			call.flags[a] = ""
		case strings.HasPrefix(a, "--") && i+1 < len(args):
			call.flags[a] = args[i+1]
			i++
		case !strings.HasPrefix(a, "--") && call.subject == "":
			call.subject = a
		default:
			return notaryCall{}, false
		}
	}
	format, asked := call.flags["--output-format"]
	return call, known && slices.Equal(slices.Sorted(maps.Keys(call.flags)), want) &&
		(call.subject == "") == (call.verb == "history") && (!asked || format == "json")
}

// signIn is Apple's refusal of the key flags name, nil where it signs in:
// its .p8 there, and its ID and issuer Apple's.
func (n *Notary) signIn(flags map[string]string) *runner.Result {
	key := flags["--key"]
	if info, err := os.Stat(key); err != nil || !info.Mode().IsRegular() {
		refused := failed(1, fmt.Sprintf("Error: The file “%s” couldn’t be opened because there is no such file.", filepath.Base(key)))
		return &refused
	}
	if flags["--key-id"] != n.KeyID || flags["--issuer"] != n.Issuer {
		refused := failed(1, "Error: HTTP status code: 401. Unable to authenticate. Invalid issuer, key id, or private key.")
		return &refused
	}
	return nil
}

// submit sends the zip at zip, as ditto made it, to Apple, which judges
// what it holds at once and answers once Takes has passed.
func (m *Mac) submit(zip string) runner.Result {
	n := m.Notary
	number := len(n.Submissions) + 1
	opened := filepath.Join(m.Home, "fakenotary", strconv.Itoa(number))
	if err := m.unpack(zip, opened); err != nil {
		return failed(1, "Error: "+err.Error())
	}
	issues, notarised, err := judge(opened, filepath.Base(zip))
	if err != nil {
		return failed(1, err.Error())
	}
	s := Submission{ID: submissionID(number), Sent: time.Now(), Status: "Accepted", Notarised: notarised}
	if len(issues) > 0 {
		s.Status, s.Issues, s.Notarised = "Invalid", issues, nil
	}
	n.Submissions = append(n.Submissions, s)
	return answer(map[string]string{"id": s.ID, "message": "Successfully uploaded file", "path": zip})
}

// judge is what Apple's notary service finds wrong with each code object in
// the folder opened, a zip named zip opened, and the signatures it would
// notarise: every bundle, and every binary but a bundle's main executable,
// which its bundle's signature covers, must verify, signed by a Developer
// ID with a secure timestamp and the hardened runtime, and not debuggable.
func judge(opened, zip string) ([]NotaryIssue, []string, error) {
	var issues []NotaryIssue
	var notarised []string
	err := filepath.WalkDir(opened, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		isCode, err := judgedAsCode(path, d)
		if err != nil || !isCode {
			return err
		}
		rel, err := filepath.Rel(opened, path)
		if err != nil {
			return err
		}
		why, token, err := notaryFault(path)
		switch {
		case err != nil:
			return err
		case why != "":
			issues = append(issues, NotaryIssue{Path: filepath.Join(zip, rel), Message: why})
		default:
			notarised = append(notarised, token)
		}
		return nil
	})
	return issues, notarised, err
}

// judgedAsCode reports whether Apple judges what's at path, d, as code of its
// own: a bundle, or a binary that's no bundle's main executable.
func judgedAsCode(path string, d fs.DirEntry) (bool, error) {
	if d.IsDir() {
		_, isBundle, err := bundleAt(path)
		return isBundle, err
	}
	if !d.Type().IsRegular() {
		return false, nil
	}
	b, err := ReadBuilt(path)
	if err != nil || !b.isCode() {
		return false, err
	}
	isMain, err := isMainExecutable(path)
	return !isMain, err
}

// notaryFault is what Apple's log says is wrong with the code at path, in Apple's
// words, "" where nothing is, and its signature's token.
func notaryFault(path string) (string, string, error) {
	broken, err := verifying{strict: true}.fault(path)
	if err != nil {
		return "", "", err
	}
	b, err := ReadBuilt(path)
	if err != nil {
		return "", "", err
	}
	sig := b.Signature
	switch {
	case sig == nil:
		return "The binary is not signed.", "", nil
	case broken != "":
		return "The signature of the binary is invalid.", "", nil
	case !isDeveloperID(sig.Authority):
		return "The binary is not signed with a valid Developer ID certificate.", "", nil
	case !sig.Timestamp:
		return "The signature does not include a secure timestamp.", "", nil
	case !sig.Runtime:
		return "The executable does not have the hardened runtime enabled.", "", nil
	case debuggable(sig.Entitlements):
		return "The executable requests the com.apple.security.get-task-allow entitlement.", "", nil
	}
	return "", sig.Token, nil
}

// debuggable reports whether entitlements, codesign's XML of a signature's,
// let a debugger attach, which Apple notarises nothing with.
func debuggable(entitlements string) bool {
	if entitlements == "" {
		return false
	}
	v, err := readXML(entitlements)
	return err == nil && v.dict["com.apple.security.get-task-allow"].kind == "true"
}

// isDeveloperID reports whether authority, an identity's name, is a
// Developer ID Application identity's, which Apple notarises.
func isDeveloperID(authority string) bool {
	return strings.HasPrefix(authority, "Developer ID Application: ")
}

// find is the submission id, and whether Apple has it.
func (n *Notary) find(id string) (Submission, bool) {
	i := slices.IndexFunc(n.Submissions, func(s Submission) bool { return s.ID == id })
	if i < 0 {
		return Submission{}, false
	}
	return n.Submissions[i], true
}

// wait waits on Apple's answer to the submission id: until Apple answers,
// or for seconds, notarytool's --timeout, at most, then giving no answer.
func (n *Notary) wait(id, seconds string) runner.Result {
	s, found := n.find(id)
	limit, err := strconv.Atoi(seconds)
	switch {
	case !found:
		return failed(1, "Error: Submission not found: "+id)
	case err != nil:
		return failed(64, "Error: The value '"+seconds+"' is invalid for '--timeout <timeout>'")
	}
	remaining := time.Until(s.Sent.Add(n.Takes))
	if remaining > time.Duration(limit)*time.Second {
		time.Sleep(time.Duration(limit) * time.Second)
		return failed(1, fmt.Sprintf("Error: Timeout of %d seconds reached while waiting on submission %s.", limit, id))
	}
	time.Sleep(max(remaining, 0))
	return answer(map[string]string{"id": id, "message": "Processing complete", "status": s.Status})
}

// log is Apple's log of the submission id, once Apple has answered it.
func (n *Notary) log(id string) runner.Result {
	s, found := n.find(id)
	switch {
	case !found:
		return failed(1, "Error: Submission not found: "+id)
	case time.Now().Before(s.Sent.Add(n.Takes)):
		return failed(1, "Error: Submission log is not yet available or submission does not exist.")
	}
	type issue struct {
		Severity string `json:"severity"`
		Path     string `json:"path"`
		Message  string `json:"message"`
	}
	summary := "Ready for distribution"
	var issues []issue
	for _, i := range s.Issues {
		summary = "Archive contains critical validation errors"
		issues = append(issues, issue{Severity: "error", Path: i.Path, Message: i.Message})
	}
	return answer(struct {
		JobID   string  `json:"jobId"`
		Status  string  `json:"status"`
		Summary string  `json:"statusSummary"`
		Issues  []issue `json:"issues"`
	}{s.ID, s.Status, summary, issues})
}

// answer is a run that printed v as notarytool prints its JSON.
func answer(v any) runner.Result {
	data, err := json.Marshal(v, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return failed(1, "fakemac: "+err.Error())
	}
	return ok(string(data) + "\n")
}
