//go:build smoke

package smoke_test

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/smoke"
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

func TestSmoke_TapDryRunAgainstTheRealTap(t *testing.T) {
	m := realMac(t)
	m.optIn(t, "SMOKE_TAP")
	real := config.Dir(m.getenv, m.home)
	account, err := config.LoadAccount(real, m.home)
	if err != nil {
		t.Fatal(err)
	}
	if account.Tap == nil {
		t.Fatalf("%s has no [tap] to diff the formula against", account.Path)
	}
	to := *account.Tap
	dir := filepath.Join(m.scratch(t), "config")
	if err := smoke.WriteConfig(real, dir, m.home, smoke.Config{Folders: smoke.Folders{Cache: m.cache, Logs: m.logs}}); err != nil {
		t.Fatal(err)
	}
	kept := m.kept(t)
	tip := m.tapTip(t, to.URL)
	args := []string{"tap", version, "--dry-run"}

	res := passes(t, m.pressIn(t, m.fixture, smoke.Env(m.environ, dir), args...), args)

	if formula, want := shownFormula(t, res, to.URL, to.File(config.TapKindFormula, m.project.Name)), filledFormula(t, m, kept); formula != want {
		t.Errorf("press tap --dry-run against %s shows the formula\n%s\nwant it filled from the kept sums, as\n%s", to.URL, formula, want)
	}
	if got := m.tapTip(t, to.URL); got != tip {
		t.Errorf("press tap --dry-run moved %s from %s to %s, and a dry run pushes nothing", to.URL, tip, got)
	}
}

func TestSmoke_AppStoreCheckAndArchive(t *testing.T) {
	m := realMac(t)
	repo := m.expand(m.optIn(t, "SMOKE_APPSTORE"))
	p := loadProject(t, filepath.Join(repo, ".press.toml"), readFile(t, filepath.Join(repo, ".press.toml")))
	if p.Route() != config.RouteAppStore {
		t.Fatalf("%s isn't an App Store project", repo)
	}
	m.clearsWork(t, repo, p.Name)

	m.pressOK(t, repo, "check")
	m.pressOK(t, repo, "archive")

	dist := work.New(m.cache, p.Name).Dist
	archived := filepath.Join(dist, p.Name+".xcarchive")
	if _, err := os.Stat(archived); err != nil {
		t.Fatalf("press archive left no archive: %v", err)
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

func TestSmoke_Sweep(t *testing.T) {
	m := realMac(t)
	m.optIn(t, "SMOKE_SWEEP")

	for _, repo := range smoke.Projects(m.getenv("SMOKE_PROJECTS"), m.home) {
		t.Run(filepath.Base(repo), func(t *testing.T) {
			buildsItsLatestRelease(t, m, repo)
		})
	}
}

// buildsItsLatestRelease fails unless the checkout's press builds the
// project in repo's latest release tag, from that tag's own config, with
// its route's block, build or archive; a tag from before the project had
// one, or whose config is older than schema 2, is skipped.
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
	text := m.run(t, runner.Command{Name: "git", Args: []string{"-C", repo, "show", source}}).Stdout
	if smoke.BeforeSchema2(text) {
		t.Skipf("%s: %s's .press.toml is older than schema 2, so its first release on schema 2 is still to come", repo, tag)
	}
	p := loadProject(t, source, text)
	m.clearsWork(t, repo, p.Name)

	block := config.BlockBuild
	if p.Route() == config.RouteAppStore {
		block = config.BlockArchive
	}
	m.pressOK(t, repo, string(block), strings.TrimPrefix(tag, "v"), tag)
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
