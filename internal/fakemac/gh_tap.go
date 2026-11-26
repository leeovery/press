package fakemac

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/tap"
)

// Tap is the Homebrew tap on GitHub: its files on main, its write-formula
// workflow's runs, and what was dispatched to it. A dispatch of Event starts
// a run, titled as the workflow's run-name titles it, which gh run view
// finds in progress Takes times, then ends as scripts/write-formula would on
// the tap as it is then: writing the file sent, or refusing it.
type Tap struct {
	// Repo is the tap, as owner/name; Workflow its workflow's file; Event
	// the dispatch's event type that starts it.
	Repo, Workflow, Event string
	// Files are the tap's files on main, by path.
	Files map[string]string
	// Runs are the workflow's runs, oldest first.
	Runs []*TapRun
	// Sent are the dispatches' bodies, as sent.
	Sent []string
	// Takes is how many times gh run view finds a run dispatched still in
	// progress before it ends.
	Takes int
	// Late is how many times gh run list misses a run dispatched before it
	// shows.
	Late int
}

// TapRun is a run of the tap's workflow.
type TapRun struct {
	ID    int64
	Title string
	// Status and Conclusion are as GitHub words them: queued or completed,
	// and success or failure once completed.
	Status, Conclusion string
	// Log is what its failed step said, once it fails.
	Log string

	sent        sentPayload
	takes, late int
}

// sentPayload is a dispatch's client_payload, as write-formula.yml hands it
// to scripts/write-formula through the environment.
type sentPayload struct {
	Tool          string `json:"tool"`
	Kind          string `json:"kind"`
	Version       string `json:"version"`
	Content       string `json:"content"`
	ContentSHA256 string `json:"content_sha256"`
	Dispatch      string `json:"dispatch"`
	DryRun        bool   `json:"dry_run"`
}

func newTap() *Tap {
	return &Tap{Repo: "example/homebrew-tools", Workflow: "write-formula.yml", Event: "write-formula", Files: map[string]string{}}
}

// ghTap simulates gh api's dispatches and contents, and gh run, on the tap.
func (m *Mac) ghTap(c runner.Command) runner.Result {
	args := c.Args
	switch {
	case args[0] == "api" && strings.HasSuffix(args[1], "/dispatches"):
		return m.Tap.dispatch(m, args)
	case args[0] == "api" && strings.Contains(args[1], "/contents/"):
		return m.Tap.contents(m, args)
	case args[0] == "api":
		return m.Tap.repo(m, args)
	case len(args) > 1 && args[1] == "list":
		return m.Tap.list(m, c)
	case len(args) > 1 && args[1] == "view":
		return m.Tap.view(m, c)
	}
	return m.unexpected(c)
}

// tapNotFound is gh api's answer for what GitHub hasn't got, or won't show gh's token.
func tapNotFound() runner.Result {
	return runner.Result{Code: 1, Stdout: `{"message":"Not Found","status":"404"}`, Stderr: "gh: Not Found (HTTP 404)\n"}
}

// dispatch reads the body gh api --input names and, for the workflow's
// event, starts its run.
func (tp *Tap) dispatch(m *Mac, args []string) runner.Result {
	want := []string{"api", "repos/" + tp.Repo + "/dispatches", "--method", "POST", "--input", flag(args, "--input")}
	if !slices.Equal(args, want) {
		if strings.HasPrefix(args[1], "repos/"+tp.Repo+"/") {
			return m.unexpected(runner.Command{Name: "gh", Args: args})
		}
		return tapNotFound()
	}
	body, err := os.ReadFile(flag(args, "--input"))
	if err != nil {
		return failed(1, "open "+flag(args, "--input")+": no such file or directory")
	}
	var sent struct {
		EventType     string      `json:"event_type"`
		ClientPayload sentPayload `json:"client_payload"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		return failed(1, "gh: Problems parsing JSON (HTTP 400)")
	}
	tp.Sent = append(tp.Sent, string(body))
	if sent.EventType != tp.Event {
		return ok("")
	}
	p := sent.ClientPayload
	tp.Runs = append(tp.Runs, &TapRun{
		ID:     tp.nextID(),
		Title:  fmt.Sprintf("Write %s %s v%s (%s)", p.Kind, p.Tool, p.Version, p.Dispatch),
		Status: "queued",
		sent:   p,
		takes:  tp.Takes,
		late:   tp.Late,
	})
	return ok("")
}

func (tp *Tap) nextID() int64 {
	var newest int64 = 7000
	for _, r := range tp.Runs {
		newest = max(newest, r.ID)
	}
	return newest + 1
}

// contents is gh api repos/<repo>/contents/<path> --jq .content: the file's
// base64 in lines of 60, as GitHub sends it.
func (tp *Tap) contents(m *Mac, args []string) runner.Result {
	if !slices.Equal(args[2:], []string{"--jq", ".content"}) {
		return m.unexpected(runner.Command{Name: "gh", Args: args})
	}
	path, found := strings.CutPrefix(args[1], "repos/"+tp.Repo+"/contents/")
	if !found {
		return tapNotFound()
	}
	text, found := tp.Files[path]
	if !found {
		return tapNotFound()
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	var lines strings.Builder
	for len(encoded) > 60 {
		lines.WriteString(encoded[:60] + "\n")
		encoded = encoded[60:]
	}
	lines.WriteString(encoded + "\n")
	return ok(lines.String())
}

// repo is gh api repos/<repo> --silent: the tap read, and any other
// repository not found, as one gh's token can't see isn't. --silent prints
// GitHub's body neither way.
func (tp *Tap) repo(m *Mac, args []string) runner.Result {
	if !slices.Equal(args[2:], []string{"--silent"}) {
		return m.unexpected(runner.Command{Name: "gh", Args: args})
	}
	if args[1] != "repos/"+tp.Repo {
		return failed(1, "gh: Not Found (HTTP 404)\n")
	}
	return ok("")
}

// list is gh run list of the workflow's dispatched runs, newest first.
func (tp *Tap) list(m *Mac, c runner.Command) runner.Result {
	want := []string{"run", "list", "-R", tp.Repo, "--workflow", flag(c.Args, "--workflow"), "--event", "repository_dispatch", "--limit", "20", "--json", "databaseId,displayTitle"}
	if !slices.Equal(c.Args, want) {
		return m.unexpected(c)
	}
	if flag(c.Args, "--workflow") != tp.Workflow {
		return failed(1, "could not find any workflows named "+flag(c.Args, "--workflow"))
	}
	type listed struct {
		DatabaseID   int64  `json:"databaseId"`
		DisplayTitle string `json:"displayTitle"`
	}
	runs := []listed{}
	for _, r := range slices.Backward(tp.Runs) {
		if r.late > 0 {
			r.late--
			continue
		}
		if len(runs) < 20 {
			runs = append(runs, listed{DatabaseID: r.ID, DisplayTitle: r.Title})
		}
	}
	data, err := json.Marshal(runs)
	if err != nil {
		m.t.Fatalf("fakemac: gh run list: %v", err)
	}
	return ok(string(data) + "\n")
}

// view is gh run view of a run: how it stands, ending it once its takes are
// done, or its failed step's log.
func (tp *Tap) view(m *Mac, c runner.Command) runner.Result {
	if len(c.Args) < 5 || flag(c.Args, "-R") != tp.Repo {
		return m.unexpected(c)
	}
	id, err := strconv.ParseInt(c.Args[2], 10, 64)
	i := slices.IndexFunc(tp.Runs, func(r *TapRun) bool { return r.ID == id })
	if err != nil || i < 0 {
		return failed(1, "could not find any workflow run with ID "+c.Args[2])
	}
	r := tp.Runs[i]
	switch rest := c.Args[3:]; {
	case slices.Equal(rest, []string{"-R", tp.Repo, "--json", "status,conclusion"}):
		tp.advance(r)
		return ok(fmt.Sprintf(`{"conclusion":%q,"status":%q}`+"\n", r.Conclusion, r.Status))
	case slices.Equal(rest, []string{"-R", tp.Repo, "--log-failed"}):
		if r.Conclusion != "failure" {
			return failed(1, "run "+c.Args[2]+" has no failed steps")
		}
		return ok(r.Log)
	}
	return m.unexpected(c)
}

// advance moves a run on by one look at it: in progress until its takes are
// done, then ended as the workflow ends it.
func (tp *Tap) advance(r *TapRun) {
	if r.Status == "completed" {
		return
	}
	if r.takes > 0 {
		r.takes--
		r.Status = "in_progress"
		return
	}
	r.Status, r.Conclusion = "completed", "success"
	if refusal := tp.write(r.sent); refusal != "" {
		r.Conclusion = "failure"
		r.Log = "write\tCheck and write\t2026-11-26T10:00:00.0000000Z write-formula: " + refusal + "\n"
	}
}

// The payload's rules, as scripts/write-formula has them.
var (
	tapToolRule    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	tapVersionRule = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	tapSumRule     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// write is scripts/write-formula on the tap as it is now: the file sent
// written, but on a dry run, or why it was refused, worded as the script
// words it. It doesn't model ruby -c.
func (tp *Tap) write(p sentPayload) (refusal string) {
	if refusal := checkSentFields(p); refusal != "" {
		return refusal
	}
	content, refusal := checkSentContent(p)
	if refusal != "" {
		return refusal
	}
	file, other, otherKind := "Formula/"+p.Tool+".rb", "Casks/"+p.Tool+".rb", "cask"
	if p.Kind == "cask" {
		file, other, otherKind = other, file, "formula"
	}
	if _, found := tp.Files[other]; found {
		return fmt.Sprintf("%s is in the way: the tap holds %s as a %s, so it can't take it as a %s too.", other, p.Tool, otherKind, p.Kind)
	}
	if current := tapVersionOf(tp.Files[file]); current != "" && newerTapVersion(current, p.Version) {
		return fmt.Sprintf("%s holds %s, newer than %s: the tap never goes back a version.", file, current, p.Version)
	}
	if !p.DryRun {
		tp.Files[file] = content
	}
	return ""
}

// checkSentFields checks a payload's fields as scripts/write-formula does.
func checkSentFields(p sentPayload) (refusal string) {
	switch {
	case !tapToolRule.MatchString(p.Tool):
		return fmt.Sprintf("the tool %q isn't a tap name: lower-case letters, digits and dashes, starting with a letter or digit.", p.Tool)
	case p.Kind != "formula" && p.Kind != "cask":
		return fmt.Sprintf("the kind %q is neither formula nor cask.", p.Kind)
	case !tapVersionRule.MatchString(p.Version):
		return fmt.Sprintf("the version %q isn't X.Y.Z: the tap takes no pre-release.", p.Version)
	case !tapSumRule.MatchString(p.ContentSHA256):
		return fmt.Sprintf("the content's sha256 %q isn't 64 lower-case hex digits.", p.ContentSHA256)
	}
	return ""
}

// checkSentContent decodes a payload's content and checks it as
// scripts/write-formula does.
func checkSentContent(p sentPayload) (content, refusal string) {
	data, err := base64.StdEncoding.DecodeString(p.Content)
	if err != nil {
		return "", "the content isn't valid base64."
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != p.ContentSHA256 {
		return "", fmt.Sprintf("the content's sha256 is %s, not the %s sent with it.", got, p.ContentSHA256)
	}
	lines := strings.Split(string(data), "\n")
	if !slices.Contains(lines, `  version "`+p.Version+`"`) {
		return "", fmt.Sprintf(`the %s has no line 'version "%s"' for the version sent.`, p.Kind, p.Version)
	}
	if p.Kind == "cask" && !slices.Contains(lines, `cask "`+p.Tool+`" do`) {
		return "", fmt.Sprintf(`the cask has no line 'cask "%s" do' for the tool %s.`, p.Tool, p.Tool)
	}
	if p.Kind == "formula" {
		if class, ok := tap.FormulaClass(p.Tool); !ok || !slices.Contains(lines, "class "+class+" < Formula") {
			return "", fmt.Sprintf("the formula has no line 'class %s < Formula' for the tool %s.", class, p.Tool)
		}
	}
	return string(data), ""
}

// tapVersionOf is the version a tap file holds, "" for none.
func tapVersionOf(file string) string {
	for line := range strings.Lines(file) {
		if v, found := strings.CutPrefix(strings.TrimRight(line, "\n"), `  version "`); found && strings.HasSuffix(v, `"`) {
			return strings.TrimSuffix(v, `"`)
		}
	}
	return ""
}

// newerTapVersion reports whether X.Y.Z version a is newer than b, as sort -V
// orders them.
func newerTapVersion(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(as), len(bs)) {
		x, _ := strconv.Atoi(as[i])
		y, _ := strconv.Atoi(bs[i])
		if x != y {
			return x > y
		}
	}
	return len(as) > len(bs)
}
