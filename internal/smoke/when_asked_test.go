//go:build smoke

package smoke_test

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/smoke"
	"github.com/leeovery/press/internal/tap"
	"github.com/leeovery/press/internal/work"
)

// These tests run only when asked: each reaches more of the world than a
// release needs, or another project's checkout.

func TestSmoke_ARefusalShowsApplesLog(t *testing.T) {
	m := realMac(t)
	m.optIn(t, "SMOKE_REFUSAL")
	m.clearsWork(t, m.fixture, m.project.Name)
	m.pressOK(t, m.fixture, "build", version)

	res := m.pressIn(t, m.fixture, m.env, "notarise")

	if res.Code != 1 {
		t.Fatalf("press notarise of an unsigned build exited %d, want 1", res.Code)
	}
	if apple := "is not signed with a valid Developer ID certificate"; !strings.Contains(res.Both(), apple) {
		t.Errorf("press notarise of an unsigned build doesn't show Apple's log, which says the binary %s", apple)
	}
}

// run is a run of a tap's workflow, as gh run list gives it.
type run struct {
	ID    int64  `json:"databaseId"`
	Title string `json:"displayTitle"`
}

func TestSmoke_TapDispatchRoundTrip(t *testing.T) {
	m := realMac(t)
	m.optIn(t, "SMOKE_TAP")
	if m.account.Tap == nil {
		t.Fatalf("%s has no [tap] to send the formula to", m.account.Path)
	}
	to := *m.account.Tap
	if to.Event != "write-formula" {
		t.Fatalf("%s sends the tap event %s, and the smoke test sends only write-formula, whose dry run writes nothing", m.account.Path, to.Event)
	}
	m.kept(t)
	formula := shownFormula(t, m, m.pressOK(t, m.fixture, "upload", version, "--dry-run"))
	payload := tap.Payload{Tool: "smoke", Kind: formulaKind, Version: version, Content: formula, Dispatch: tap.NewDispatch(), DryRun: true}
	body, err := payload.JSON(to.Event)
	if err != nil {
		t.Fatal(err)
	}
	dispatch := filepath.Join(m.scratch(t), "dispatch.json")
	if err := os.WriteFile(dispatch, body, 0o600); err != nil {
		t.Fatal(err)
	}
	before := newestRun(t, m, to)

	m.run(t, runner.Command{Name: "gh", Args: []string{"api", "repos/" + to.Repo + "/dispatches", "--method", "POST", "--input", dispatch}})

	id := findRun(t, m, to, before, payload.RunTitle())
	every(t, 10*time.Second, 15*time.Minute, "watch the tap's run "+strconv.FormatInt(id, 10), func() (bool, error) {
		return runSucceeded(t, m, to, id)
	})
}

// runs are the latest runs of the tap's workflow that a dispatch started.
func runs(t *testing.T, m *mac, to config.Tap) []run {
	t.Helper()
	out := m.run(t, runner.Command{Name: "gh", Args: []string{
		"run", "list", "-R", to.Repo, "--workflow", to.Workflow, "--event", "repository_dispatch",
		"--limit", "20", "--json", "databaseId,displayTitle",
	}}).Stdout
	var found []run
	if err := json.Unmarshal([]byte(out), &found); err != nil {
		t.Fatalf("read gh run list's runs: %v", err)
	}
	return found
}

// newestRun is the ID of the newest run of the tap's workflow, 0 for none.
func newestRun(t *testing.T, m *mac, to config.Tap) int64 {
	t.Helper()
	var newest int64
	for _, r := range runs(t, m, to) {
		newest = max(newest, r.ID)
	}
	return newest
}

// findRun is the ID of the run newer than after whose title is exactly
// title, waiting a minute at most for it to start.
func findRun(t *testing.T, m *mac, to config.Tap, after int64, title string) int64 {
	t.Helper()
	var id int64
	every(t, 2*time.Second, time.Minute, "find the tap's run "+title, func() (bool, error) {
		for _, r := range runs(t, m, to) {
			if r.ID > after && r.Title == title {
				id = r.ID
				return true, nil
			}
		}
		return false, nil
	})
	return id
}

// runSucceeded reports whether the tap's run id has finished, failing where
// it finished other than in success.
func runSucceeded(t *testing.T, m *mac, to config.Tap, id int64) (bool, error) {
	t.Helper()
	out := m.run(t, runner.Command{Name: "gh", Args: []string{"run", "view", strconv.FormatInt(id, 10), "-R", to.Repo, "--json", "status,conclusion"}}).Stdout
	var state struct {
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	}
	if err := json.Unmarshal([]byte(out), &state); err != nil {
		return false, err
	}
	switch {
	case state.Status != "completed":
		return false, nil
	case state.Conclusion != "success":
		return false, fmt.Errorf("the tap's run %d ended in %s: gh run view %d -R %s --log-failed shows why", id, state.Conclusion, id, to.Repo)
	}
	return true, nil
}

func TestSmoke_AppStoreCheckAndBuild(t *testing.T) {
	m := realMac(t)
	repo := m.expand(m.optIn(t, "SMOKE_APPSTORE"))
	p := loadProject(t, filepath.Join(repo, ".press.toml"), readFile(t, filepath.Join(repo, ".press.toml")))
	if p.Route() != config.RouteAppStore {
		t.Fatalf("%s isn't an App Store project", repo)
	}
	m.clearsWork(t, repo, p.Name)

	m.pressOK(t, repo, "check")
	m.pressOK(t, repo, "build")

	dist := work.New(m.cache, p.Name).Dist
	archived := filepath.Join(dist, p.Name+".xcarchive")
	if _, err := os.Stat(archived); err != nil {
		t.Fatalf("press build left no archive: %v", err)
	}
	one(t, filepath.Join(dist, "*.ipa"))
	signedByTheDevelopmentIdentity(t, m, archived)
}

// signedByTheDevelopmentIdentity fails unless the app in the archive at
// archived is signed with the signing keychain's one Apple Development
// identity: its leaf certificate's SHA-1, as codesign extracts it, is the
// one security find-identity lists.
func signedByTheDevelopmentIdentity(t *testing.T, m *mac, archived string) {
	t.Helper()
	app := one(t, filepath.Join(archived, "Products", "Applications", "*.app"))
	certs := filepath.Join(m.scratch(t), "cert")
	m.run(t, runner.Command{Name: "codesign", Args: []string{"-d", "--extract-certificates=" + certs, app}})
	leaf, err := os.ReadFile(certs + "0")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(leaf)
	want := oneIdentity(t, m, m.account.Development)
	if got := strings.ToUpper(hex.EncodeToString(sum[:])); got != want.SHA1 {
		t.Errorf("%s is signed by the certificate %s, not the signing keychain's %s, %s", app, got, want.Name, want.SHA1)
	}
}

// one is the one path pattern matches, failing the test where it matches
// none or several.
func one(t *testing.T, pattern string) string {
	t.Helper()
	matched, err := filepath.Glob(pattern)
	if err != nil || len(matched) != 1 {
		t.Fatalf("%s matches %q (%v), want one", pattern, matched, err)
	}
	return matched[0]
}

func TestSmoke_V1Sweep(t *testing.T) {
	m := realMac(t)
	m.optIn(t, "SMOKE_SWEEP")

	for _, repo := range smoke.Projects(m.getenv("SMOKE_PROJECTS"), m.home) {
		t.Run(filepath.Base(repo), func(t *testing.T) {
			buildsItsLatestRelease(t, m, repo)
		})
	}
}

// buildsItsLatestRelease fails unless the checkout's press builds the
// project in repo's latest release tag, from that tag's own config; a tag
// from before the project had one is skipped.
func buildsItsLatestRelease(t *testing.T, m *mac, repo string) {
	t.Helper()
	tags := m.run(t, runner.Command{Name: "git", Args: []string{
		"-C", repo, "-c", "versionsort.suffix=-", "tag", "--list", "v[0-9]*", "--sort=-v:refname",
	}}).Stdout
	tag, err := smoke.LatestRelease(tags)
	if err != nil {
		t.Fatalf("%s: %v", repo, err)
	}
	if m.run(t, runner.Command{Name: "git", Args: []string{"-C", repo, "ls-tree", "--name-only", tag, "--", ".press.toml"}}).Stdout == "" {
		t.Skipf("%s: %s holds no .press.toml, so its first release through press is still to come", repo, tag)
	}
	source := tag + ":.press.toml"
	p := loadProject(t, source, m.run(t, runner.Command{Name: "git", Args: []string{"-C", repo, "show", source}}).Stdout)
	m.clearsWork(t, repo, p.Name)

	m.pressOK(t, repo, "build", strings.TrimPrefix(tag, "v"), tag)
}

// loadProject is the project config text, read from source, as press reads
// it.
func loadProject(t *testing.T, source, text string) config.Project {
	t.Helper()
	p, err := config.LoadProject(source, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return p
}
