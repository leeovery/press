package release_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/release"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/work"
)

const (
	kit2 = `schema = 2
name = "kit"

[binary]
kind = "go"
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -o {out} ./cmd/kit"
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"

[output.formula]
`
	kit1 = `name = "kit"

[binary]
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -o {out} ./cmd/kit"
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"

[tap]
kind = "formula"
`
	sitrep2 = `schema = 2
name = "sitrep"

[[app]]
path = "SitRep.app"
identifier = "com.example.sitrep"
build = ["make app"]

[package]
name = "SitRep-{version}.zip"

[output.cask]
`
)

const (
	kitTemplatePath = "packaging/homebrew/kit.rb"
	kitTemplate     = `class Kit < Formula
  desc "Set up a Mac from a config repository, and keep it that way"
  homepage "https://github.com/example/kit"
  version "{{version}}"

  on_arm do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_arm64.tar.gz"
    sha256 "{{sha256_darwin_arm64}}"
  end
  on_intel do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_amd64.tar.gz"
    sha256 "{{sha256_darwin_amd64}}"
  end
end
`
	sitrepTemplate = `cask "sitrep" do
  version "{{version}}"
  sha256 "{{sha256}}"

  url "https://github.com/example/sitrep/releases/download/v#{version}/SitRep-#{version}.zip"
  app "SitRep.app"
end
`
)

// keptRelease is version 1.2.3 of a project, kept on a fake Mac, for the tap
// to be told of.
type keptRelease struct {
	m    *fakemac.Mac
	j    *job.Job
	said *bytes.Buffer
	kept string
}

// newRelease is version 1.2.3 of project, kept with HEAD's commit, which
// holds project's config and files, and an archive of each name it ships.
// The account's tap is the fake Mac's, which holds a README alone.
func newRelease(t *testing.T, project string, files map[string]string) *keptRelease {
	t.Helper()
	m := fakemac.New(t, t.TempDir())
	m.Repo.Track(".press.toml", project)
	for path, text := range files {
		m.Repo.Track(path, text)
	}
	p, err := config.LoadProject(".press.toml", []byte(project))
	if err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(t.TempDir(), p.Name, "1.2.3")
	write(t, filepath.Join(kept, "commit"), fakemac.Commit+"\n")
	for _, a := range p.Archives("1.2.3") {
		write(t, filepath.Join(kept, a.Name), "the archive "+a.Name+"\n")
	}
	said := &bytes.Buffer{}
	j := &job.Job{
		Project: p,
		Account: config.Account{Path: "/Users/someone/.config/press/account.toml", Team: fakemac.Team, Tap: accountTap(m)},
		Machine: config.Machine{Cache: filepath.Join(m.Home, "cache")},
		Repo:    gitrepo.New(m, m.Repo.Root),
		Runner:  m,
		Finder:  m,
		Log:     logs.New(said, time.UTC),
		Getenv:  func(string) string { return "" },
		Zone:    time.UTC,
		Now:     time.Now,
		Dir:     m.Repo.Root,
		PID:     4242,
		Alive:   func(int) bool { return false },
		Holds:   &work.Holds{},
		Version: "1.2.3",
		Tag:     "v1.2.3",
	}
	return &keptRelease{m: m, j: j, said: said, kept: kept}
}

// sum is the sha256 of the archive name kept.
func (r *keptRelease) sum(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.kept, name))
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// kitFormula is template filled as the release fills it.
func (r *keptRelease) kitFormula(t *testing.T, template string) string {
	t.Helper()
	return strings.NewReplacer(
		"{{version}}", "1.2.3",
		"{{sha256_darwin_arm64}}", r.sum(t, "kit_1.2.3_darwin_arm64.tar.gz"),
		"{{sha256_darwin_amd64}}", r.sum(t, "kit_1.2.3_darwin_amd64.tar.gz"),
	).Replace(template)
}

// tapFile is the file at path on the tap's tip, "" for none.
func (r *keptRelease) tapFile(path string) string {
	text, _ := r.m.Tap.File(path)
	return text
}

// tapHolds has another release push text to path in the tap.
func (r *keptRelease) tapHolds(path, text string) {
	r.m.Tap.Commit("Update "+path, map[string]string{path: text})
}

// clone is press's clone of the tap.
func (r *keptRelease) clone() string { return filepath.Join(r.j.Machine.Cache, "taps", "homebrew-tap") }

func (r *keptRelease) saidLines() []string {
	return strings.Split(strings.TrimRight(r.said.String(), "\n"), "\n")
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// untold opens what press says of a failure once the release is uploaded.
const untold = "the release is uploaded, but the tap isn't told: "

// checkFailure checks err is a failure of kind, what and fix.
func checkFailure(t *testing.T, err error, kind failure.Kind, what, fix string) {
	t.Helper()
	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("error = %v, want a failure: %s", err, what)
	}
	if e.Kind != kind || e.What != what || e.Fix != fix {
		t.Errorf("error = %s %q, fix %q;\nwant %s %q, fix %q", e.Kind, e.What, e.Fix, kind, what, fix)
	}
}

// pushes are the git pushes run.
func pushes(m *fakemac.Mac) [][]string {
	return slices.DeleteFunc(m.Argvs("git"), func(argv []string) bool { return argv[1] != "push" })
}

func TestTap_PushesTheFormulaFilledFromTheRelease(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	before := r.m.Tap.Tip()

	err := r.tell(t.Context(), t)

	if err != nil {
		t.Fatalf("Tap() error = %v", err)
	}
	tip := r.m.Tap.Tip()
	if got, want := tip.Files["Formula/kit.rb"], r.kitFormula(t, kitTemplate); got != want {
		t.Errorf("the tap's Formula/kit.rb =\n%s\nwant\n%s", got, want)
	}
	if tip.Message != "Update kit formula to 1.2.3" || tip.Parent != before.ID || tip.Files["README.md"] == "" {
		t.Errorf("the tap's tip is %q on %s, want kit's formula committed on the tap as it was", tip.Message, tip.Parent)
	}
	if want := []string{"Pushed Formula/kit.rb at 1.2.3 to the tap, " + r.m.Tap.URL + "."}; !slices.Equal(r.saidLines(), want) {
		t.Errorf("Tap() said %q, want %q", r.saidLines(), want)
	}
	if gh := r.m.Argvs("gh"); len(gh) != 0 {
		t.Errorf("Tap() ran %q, want no gh: the tap is pushed, never dispatched", gh)
	}
}

func TestTap_ACaskTakesOneSum(t *testing.T) {
	t.Parallel()
	r := newRelease(t, sitrep2, map[string]string{"packaging/homebrew/sitrep.rb": sitrepTemplate})
	want := strings.NewReplacer("{{version}}", "1.2.3", "{{sha256}}", r.sum(t, "SitRep-1.2.3.zip")).Replace(sitrepTemplate)

	err := r.tell(t.Context(), t)

	if got := r.tapFile("Casks/sitrep.rb"); err != nil || got != want {
		t.Errorf("Tap() = %v, the tap's Casks/sitrep.rb =\n%s\nwant\n%s", err, got, want)
	}
	if msg := r.m.Tap.Tip().Message; msg != "Update sitrep cask to 1.2.3" {
		t.Errorf("the tap's tip is %q, want %q", msg, "Update sitrep cask to 1.2.3")
	}
}

func TestTap_PushesToThePathTheAccountsTapGives(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.Account.Tap.Formula = "Formula/k/{token}.rb"

	err := r.tell(t.Context(), t)

	if got := r.tapFile("Formula/k/kit.rb"); err != nil || got != r.kitFormula(t, kitTemplate) {
		t.Errorf("Tap() = %v, the tap's Formula/k/kit.rb =\n%s\nwant the formula", err, got)
	}
}

func TestTap_RendersTheTemplateOfTheCommitKept(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	older := strings.Replace(kitTemplate, "and keep it that way", "as it was then", 1)
	built := r.m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit2, kitTemplatePath: older})
	write(t, filepath.Join(r.kept, "commit"), built+"\n")

	err := r.tell(t.Context(), t)

	if got, want := r.tapFile("Formula/kit.rb"), r.kitFormula(t, older); err != nil || got != want {
		t.Errorf("Tap() = %v, the tap's Formula/kit.rb =\n%s\nwant the template of the commit kept:\n%s", err, got, want)
	}
}

func TestTap_ANewerVersionInTheTapLeavesIt(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	newer := strings.Replace(r.kitFormula(t, kitTemplate), `version "1.2.3"`, `version "1.3.0"`, 1)
	r.tapHolds("Formula/kit.rb", newer)
	commits := len(r.m.Tap.Commits)

	err := r.tell(t.Context(), t)

	if err != nil {
		t.Fatalf("Tap() error = %v, want none: a later release moved the tap on", err)
	}
	want := []string{"The tap's Formula/kit.rb holds 1.3.0, newer than 1.2.3: a later release superseded this one, so the tap stays on 1.3.0."}
	if !slices.Equal(r.saidLines(), want) {
		t.Errorf("Tap() said %q, want %q", r.saidLines(), want)
	}
	if r.tapFile("Formula/kit.rb") != newer || len(r.m.Tap.Commits) != commits || len(pushes(r.m)) != 0 {
		t.Errorf("Tap() pushed %d times, the tap's Formula/kit.rb\n%s\nwant it left at 1.3.0, nothing pushed", len(pushes(r.m)), r.tapFile("Formula/kit.rb"))
	}
}

func TestTap_ANewerReleaseLandingAsItPushesLeavesTheTap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		newer := strings.Replace(r.kitFormula(t, kitTemplate), `version "1.2.3"`, `version "1.3.0"`, 1)
		var once sync.Once
		r.m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
			once.Do(func() { r.tapHolds("Formula/kit.rb", newer) })
			return r.m.Simulate(c)
		})

		err := r.tell(t.Context(), t)

		if err != nil || r.tapFile("Formula/kit.rb") != newer || len(pushes(r.m)) != 1 {
			t.Errorf("Tap() = %v, pushing %d times, the tap's Formula/kit.rb\n%s\nwant the push not redone over 1.3.0, which landed first", err, len(pushes(r.m)), r.tapFile("Formula/kit.rb"))
		}
	})
}

func TestTap_ATapThatHoldsTheFileAlreadyIsLeft(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.tapHolds("Formula/kit.rb", r.kitFormula(t, kitTemplate))

	err := r.tell(t.Context(), t)

	want := []string{"The tap, " + r.m.Tap.URL + ", holds Formula/kit.rb at 1.2.3 already."}
	if err != nil || !slices.Equal(r.saidLines(), want) || len(pushes(r.m)) != 0 {
		t.Errorf("Tap() = %v, saying %q, pushing %d times; want %q, nothing pushed", err, r.saidLines(), len(pushes(r.m)), want)
	}
}

func TestTap_APrereleaseLeavesTheTap(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.Version, r.j.Tag = "1.2.3-rc.1", "v1.2.3-rc.1"

	err := r.tell(t.Context(), t)

	want := []string{"1.2.3-rc.1 is a pre-release, so the tap isn't told: it stays on the latest release."}
	if err != nil || !slices.Equal(r.saidLines(), want) {
		t.Errorf("Tap() = %v, saying %q, want %q", err, r.saidLines(), want)
	}
	if ran := r.m.Commands(); len(ran) != 0 {
		t.Errorf("Tap() of a pre-release ran %d commands, want none: the tap isn't cloned", len(ran))
	}
}

func TestTap_TheTokenInTheOtherFolderIsRefused(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.tapHolds("Casks/kit.rb", "cask \"kit\" do\nend\n")

	err := r.tell(t.Context(), t)

	checkFailure(t, err, failure.KindFailed,
		untold+"the tap's Casks/kit.rb is in the way: the tap holds kit as a cask, so it can't take it as a formula too",
		"remove Casks/kit.rb from the tap, if kit is no longer a cask; then press tap 1.2.3, run again, tells the tap")
	if _, found := r.m.Tap.File("Formula/kit.rb"); found {
		t.Error("Tap() pushed kit's formula beside its cask")
	}
}

// v1Formula is the tap's formula of kit at 1.2.2, as schema 1 projects'
// formulas are.
const v1Formula = `class Kit < Formula
  desc "Set up a Mac from a config repository, and keep it that way"
  homepage "https://github.com/example/kit"
  version "1.2.2"

  on_arm do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_arm64.tar.gz"
    sha256 "1111111111111111111111111111111111111111111111111111111111111111"
  end
  on_intel do
    url "https://github.com/example/kit/releases/download/v#{version}/kit_#{version}_darwin_amd64.tar.gz"
    sha256 "2222222222222222222222222222222222222222222222222222222222222222"
  end
end
`

// patchedV1 is v1Formula as kit's schema 1 release of 1.2.3 patches it.
func (r *keptRelease) patchedV1(t *testing.T) string {
	t.Helper()
	return strings.NewReplacer(
		`version "1.2.2"`, `version "1.2.3"`,
		strings.Repeat("1", 64), r.sum(t, "kit_1.2.3_darwin_arm64.tar.gz"),
		strings.Repeat("2", 64), r.sum(t, "kit_1.2.3_darwin_amd64.tar.gz"),
	).Replace(v1Formula)
}

func TestTap_PatchesASchema1TagsFileFromTheClone(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit1, nil)
	r.tapHolds("Formula/kit.rb", v1Formula)

	err := r.tell(t.Context(), t)

	if got, want := r.tapFile("Formula/kit.rb"), r.patchedV1(t); err != nil || got != want {
		t.Errorf("Tap() = %v, the tap's Formula/kit.rb =\n%s\nwant\n%s", err, got, want)
	}
	if gh := r.m.Argvs("gh"); len(gh) != 0 {
		t.Errorf("Tap() ran %q, want the tap's file read from press's clone, not from GitHub", gh)
	}
}

func TestTap_APushRedoneAfterARejectionPatchesTheFreshFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit1, nil)
		r.tapHolds("Formula/kit.rb", v1Formula)
		freshened := strings.Replace(v1Formula, `  desc "Set up a Mac from a config repository, and keep it that way"`, `  desc "Set up a Mac, and keep it that way"`, 1)
		var once sync.Once
		r.m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
			once.Do(func() { r.tapHolds("Formula/kit.rb", freshened) })
			return r.m.Simulate(c)
		})

		err := r.tell(t.Context(), t)

		want := strings.Replace(r.patchedV1(t), `  desc "Set up a Mac from a config repository, and keep it that way"`, `  desc "Set up a Mac, and keep it that way"`, 1)
		if got := r.tapFile("Formula/kit.rb"); err != nil || got != want {
			t.Errorf("Tap() = %v, the tap's Formula/kit.rb =\n%s\nwant the fresh file patched:\n%s", err, got, want)
		}
	})
}

func TestTap_AFailureSaysTheReleaseIsUploadedAndHowToFinish(t *testing.T) {
	t.Parallel()
	const (
		again   = "press tap 1.2.3, run again, tells the tap"
		schema2 = "or ship the next version on schema 2, with a template (https://github.com/leeovery/press/blob/main/docs/homebrew.md)"
	)
	tests := []struct {
		name     string
		project  string
		tapFile  string
		push     runner.Result
		fetch    runner.Result
		wantWhat string
		wantFix  string
	}{
		{
			name:    "a fetch failing",
			project: kit2,
			fetch:   runner.Result{Code: 128, Stderr: "git@github.com: Permission denied (publickey).\n"},
			wantWhat: untold + "git can't fetch the tap, git@github.com:example/homebrew-tap.git: the tap's host took none of the keys ssh offered: " +
				"either the one it knows needs its passphrase, which ssh can't ask for, as press gives it no terminal, or it knows none of them: " +
				"git@github.com: Permission denied (publickey).",
			wantFix: "load the key into the agent, as ssh-add --apple-use-keychain ~/.ssh/<key> does, " +
				"or add this Mac's key to the account that can push to the tap; then " + again,
		},
		{
			name:     "a push a hook refuses",
			project:  kit2,
			push:     runner.Result{Code: 1, Stdout: "To git@github.com:example/homebrew-tap.git\n!\tHEAD:refs/heads/main\t[remote rejected] (protected branch hook declined)\n"},
			wantWhat: untold + "git can't push to the tap, git@github.com:example/homebrew-tap.git: To git@github.com:example/homebrew-tap.git\n!\tHEAD:refs/heads/main\t[remote rejected] (protected branch hook declined)",
			wantFix:  again,
		},
		{
			name:     "a schema 1 tag whose tap has no file to patch",
			project:  kit1,
			wantWhat: untold + "the tap, git@github.com:example/homebrew-tap.git, has no Formula/kit.rb for press to patch",
			wantFix:  "add Formula/kit.rb to the tap by hand, then run press tap 1.2.3, which patches it; " + schema2,
		},
		{
			name:     "a schema 1 tap file of another shape",
			project:  kit1,
			tapFile:  strings.Replace(v1Formula, "  homepage", "  version \"1.2.1\"\n  homepage", 1),
			wantWhat: untold + `the tap's Formula/kit.rb doesn't patch: it has 2 lines '  version "…"', not one`,
			wantFix:  "put Formula/kit.rb right in the tap by hand, then run press tap 1.2.3, which patches it; " + schema2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRelease(t, tt.project, map[string]string{kitTemplatePath: kitTemplate})
			if tt.tapFile != "" {
				r.tapHolds("Formula/kit.rb", tt.tapFile)
			}
			if tt.fetch.Code != 0 {
				r.m.On(fakemac.Argv("git", "fetch"), fakemac.Gives(tt.fetch))
			}
			if tt.push.Code != 0 {
				r.m.On(fakemac.Argv("git", "push"), fakemac.Gives(tt.push))
			}

			err := r.tell(t.Context(), t)

			checkFailure(t, err, failure.KindFailed, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestTap_AnotherReleaseHoldingTheCloneSaysHowToFinish(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	write(t, r.clone()+".lock", "77")
	r.j.Alive = func(pid int) bool { return pid == 77 }

	err := r.tell(t.Context(), t)

	checkFailure(t, err, failure.KindFailed,
		untold+"another press run, process 77, holds "+r.clone(),
		"run again once it ends; then press tap 1.2.3, run again, tells the tap")
	for _, c := range r.m.Commands() {
		if c.Dir == r.clone() || slices.Contains(c.Args, "clone") {
			t.Errorf("Tap() with the clone held ran %s in %s, want the clone untouched", c, c.Dir)
		}
	}
}

func TestTap_AnInterruptSaysTheReleaseIsUploaded(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r.m.On(fakemac.Argv("git", "push"), func(runner.Command) runner.Result {
		cancel()
		return runner.Result{Code: -1, Stderr: "context canceled"}
	})

	err := r.tell(ctx, t)

	checkFailure(t, err, failure.KindInterrupted, untold+"press was interrupted", "press tap 1.2.3, run again, tells the tap")
	if code := failure.ExitCode(err); code != 130 {
		t.Errorf("ExitCode(Tap()) = %d, want 130", code)
	}
}

func TestTap_ReadsNoMintVariable(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	var asked []string
	var mu sync.Mutex
	r.j.Getenv = func(name string) string {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, name)
		return map[string]string{"MINT_NEW_VERSION": "1.2.3", "MINT_VERSION_TAG": "v1.2.3"}[name]
	}

	err := r.tell(t.Context(), t)

	if err != nil || r.tapFile("Formula/kit.rb") == "" {
		t.Fatalf("Tap() = %v, want the formula pushed", err)
	}
	if slices.ContainsFunc(asked, func(name string) bool { return strings.HasPrefix(name, "MINT_") }) {
		t.Errorf("Tap() read %q, want no MINT_ variable", asked)
	}
}

func TestTap_DryRunShowsTheDiffAndPushesNothing(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.DryRun = true
	commits := len(r.m.Tap.Commits)

	err := r.tell(t.Context(), t)

	if err != nil {
		t.Fatalf("Tap() error = %v", err)
	}
	formula := r.kitFormula(t, kitTemplate)
	want := []string{
		"Would push Formula/kit.rb at 1.2.3 to the tap, " + r.m.Tap.URL + ", changing:",
		"    diff --git a/Formula/kit.rb b/Formula/kit.rb",
		"    new file mode 100644",
		"    --- /dev/null",
		"    +++ b/Formula/kit.rb",
		"    @@ -0,0 +1,14 @@",
	}
	for line := range strings.Lines(formula) {
		want = append(want, "    +"+strings.TrimRight(line, "\n"))
	}
	if got := r.saidLines(); !slices.Equal(got, want) {
		t.Errorf("Tap() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(r.m.Tap.Commits) != commits || len(pushes(r.m)) != 0 {
		t.Errorf("Tap() under --dry-run pushed %d times, want nothing pushed", len(pushes(r.m)))
	}
	if _, err := os.Stat(filepath.Join(r.clone(), "Formula", "kit.rb")); !os.IsNotExist(err) {
		t.Errorf("Tap() under --dry-run left Formula/kit.rb in the clone: %v; want the clone reset to the tap", err)
	}
	if got := r.m.Run(t.Context(), cloneGit(r, "diff", "--cached", "--quiet")); !got.OK() {
		t.Errorf("git diff --cached --quiet in the clone after --dry-run = %+v, want nothing staged", got)
	}
}

// cloneGit is git with args on press's clone of the tap, as press runs it.
func cloneGit(r *keptRelease, args ...string) runner.Command {
	return runner.Command{Name: "git", Args: args, Dir: r.clone(), Env: []string{"GIT_DIR=" + filepath.Join(r.clone(), ".git"), "GIT_WORK_TREE=" + r.clone()}}
}

func TestTap_HoldsTheCloneWhileItPushes(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	var held string
	r.m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
		data, err := os.ReadFile(r.clone() + ".lock")
		held = fmt.Sprintf("%s, %v", data, err)
		return r.m.Simulate(c)
	})

	if err := r.tell(t.Context(), t); err != nil {
		t.Fatalf("Tap() error = %v", err)
	}

	if want := "4242, <nil>"; held != want {
		t.Errorf("as Tap() pushed, %s.lock held %s; want it held by this run, %s", r.clone(), held, want)
	}
	if _, err := os.Stat(r.clone() + ".lock"); !os.IsNotExist(err) {
		t.Errorf("Tap() left %s.lock once it ended: %v; want the clone let go", r.clone(), err)
	}
}

func removeKept(t *testing.T, r *keptRelease, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(r.kept, name)); err != nil {
		t.Fatal(err)
	}
}

func TestTap_ADryRunFillsAMissingArchivesSumWithAPlaceholder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		project string
		tapFile string
	}{
		{name: "a template rendered", project: kit2},
		{name: "the tap's file patched", project: kit1, tapFile: v1Formula},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRelease(t, tt.project, map[string]string{kitTemplatePath: kitTemplate})
			if tt.tapFile != "" {
				r.tapHolds("Formula/kit.rb", tt.tapFile)
			}
			removeKept(t, r, "kit_1.2.3_darwin_amd64.tar.gz")
			r.j.DryRun = true

			err := r.tell(t.Context(), t)

			if err != nil || !slices.Contains(r.saidLines(), `    +    sha256 "<sha256>"`) {
				t.Errorf("Tap() error = %v, said\n%s\nwant the missing archive's sum said as <sha256>", err, strings.Join(r.saidLines(), "\n"))
			}
			if len(pushes(r.m)) != 0 {
				t.Errorf("Tap() under --dry-run pushed %d times, want none", len(pushes(r.m)))
			}
		})
	}
}

func TestTap_ADryRunsFailureIsItsOwn(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.DryRun = true
	r.m.On(fakemac.Argv("git", "fetch"), fakemac.Gives(runner.Result{Code: 128, Stderr: "fatal: unable to access the tap\n"}))

	err := r.tell(t.Context(), t)

	checkFailure(t, err, failure.KindFailed, "git can't fetch the tap, git@github.com:example/homebrew-tap.git: fatal: unable to access the tap",
		"should git say the clone itself is broken, remove "+r.clone()+", and press clones the tap again")
}

func TestTap_RefusesAProjectShippingNoFormulaOrCask(t *testing.T) {
	t.Parallel()
	r := newRelease(t, strings.TrimSuffix(kit2, "[output.formula]\n"), nil)

	err := r.tell(t.Context(), t)

	checkFailure(t, err, failure.KindFailed, "kit ships no formula or cask, so press has nothing to push to the tap", "")
	if len(r.m.Commands()) != 0 {
		t.Errorf("Tap() of a project shipping no formula ran %d commands, want none", len(r.m.Commands()))
	}
}

// tell has the tap block push the release kept, handed on as github-release
// hands what it published.
func (r *keptRelease) tell(ctx context.Context, t *testing.T) error {
	t.Helper()
	published, err := release.Kept(r.kept)
	if err != nil {
		t.Fatal(err)
	}
	r.j.Published = &published
	return release.Tap(ctx, r.j)
}

// published is an upload of 1.2.3 of releaseKit, as uploadJob readies one,
// whose commits each hold kit's template, as the kept release's commit and
// the tag's do.
func published(t *testing.T, m *fakemac.Mac) (*job.Job, *bytes.Buffer) {
	t.Helper()
	m.Repo.Track(kitTemplatePath, kitTemplate)
	j, said := uploadJob(t, m, releaseKit)
	m.Repo.Commits[tagCommit][kitTemplatePath] = kitTemplate
	return j, said
}

// formulaSumming is kitTemplate filled with sum's sums of each archive.
func formulaSumming(t *testing.T, sum func(name string) string) string {
	t.Helper()
	return strings.NewReplacer(
		"{{version}}", "1.2.3",
		"{{sha256_darwin_arm64}}", sum("kit_1.2.3_darwin_arm64.tar.gz"),
		"{{sha256_darwin_amd64}}", sum("kit_1.2.3_darwin_amd64.tar.gz"),
	).Replace(kitTemplate)
}

func TestTap_TakesTheSumsGitHubReleasePublished(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := published(t, m)
	m.Releases.Make("v1.2.3")
	served := publish(t, m, j, "built elsewhere")
	keepRelease(t, j, fakemac.Commit, "built here")

	if err := release.Upload(t.Context(), j, (&rebuilder{t: t}).rebuild); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if err := release.Tap(t.Context(), j); err != nil {
		t.Fatalf("Tap() error = %v", err)
	}

	want := formulaSumming(t, func(name string) string { return served[name] })
	if got, _ := m.Tap.File("Formula/kit.rb"); got != want {
		t.Errorf("Tap() after github-release pushed\n%s\nwant the sums v1.2.3 serves, not what's kept:\n%s", got, want)
	}
}

// servedSums are sums the release serves of each archive, by name.
func servedSums(served map[string]string) func(name string) string {
	return func(name string) string { return served[name] }
}

func TestTap_AloneTellsTheTapWhatGitHubServes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// builtBy is who built what's kept, "" for nothing kept.
		builtBy  string
		wantSaid []string
	}{
		{name: "what's kept, served", builtBy: "built elsewhere"},
		{
			name:    "what's kept isn't what's served",
			builtBy: "built here",
			wantSaid: []string{
				"kit_1.2.3_darwin_arm64.tar.gz kept in %s isn't the one v1.2.3 serves, by its sum: the tap is told the one served, and nothing is replaced.",
				"kit_1.2.3_darwin_amd64.tar.gz kept in %s isn't the one v1.2.3 serves, by its sum: the tap is told the one served, and nothing is replaced.",
			},
		},
		{name: "nothing kept"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, said := published(t, m)
			j.Command = "tap"
			m.Releases.Make("v1.2.3")
			served := publish(t, m, j, "built elsewhere")
			if tt.builtBy != "" {
				keepRelease(t, j, fakemac.Commit, tt.builtBy)
			}

			if err := release.Tap(t.Context(), j); err != nil {
				t.Fatalf("Tap() error = %v", err)
			}

			if got, want := tapFile(m), formulaSumming(t, servedSums(served)); got != want {
				t.Errorf("Tap() alone pushed\n%s\nwant the sums v1.2.3 serves:\n%s", got, want)
			}
			want := make([]string, len(tt.wantSaid))
			for i, line := range tt.wantSaid {
				want[i] = fmt.Sprintf(line, j.Work.Kept("1.2.3"))
			}
			want = append(want, "Pushed Formula/kit.rb at 1.2.3 to the tap, "+m.Tap.URL+".")
			if got := lines(said); !slices.Equal(got, want) {
				t.Errorf("Tap() alone said %q, want %q", got, want)
			}
			if got := uploaded(m); len(got) != 0 {
				t.Errorf("Tap() alone uploaded %q, want nothing", got)
			}
		})
	}
}

// tapFile is the tap's formula for kit, "" for none.
func tapFile(m *fakemac.Mac) string {
	text, _ := m.Tap.File("Formula/kit.rb")
	return text
}

func TestTap_AloneRefusesAReleaseNotServingEveryFile(t *testing.T) {
	t.Parallel()
	const (
		checksums = "kit_1.2.3_checksums.txt"
		arm       = "kit_1.2.3_darwin_arm64.tar.gz"
		amd       = "kit_1.2.3_darwin_amd64.tar.gz"
		uploads   = "press run publish 1.2.3 uploads the release and tells the tap"
	)
	pointless := ", so the tap isn't told: the formula would point at files GitHub doesn't have"
	tests := []struct {
		name string
		// leaveOut are the files the release doesn't serve; unfinished the
		// one it lists as an upload never finished, "" for none.
		leaveOut          []string
		unfinished        string
		wantWhat, wantFix string
	}{
		{
			name: "an empty release", leaveOut: []string{checksums, arm, amd},
			wantWhat: "v1.2.3 doesn't serve " + checksums + ", " + arm + ", " + amd + pointless, wantFix: uploads,
		},
		{name: "an archive left out", leaveOut: []string{amd}, wantWhat: "v1.2.3 doesn't serve " + amd + pointless, wantFix: uploads},
		{
			name: "the checksums alone left out", leaveOut: []string{checksums},
			wantWhat: "v1.2.3 doesn't serve " + checksums + ", so its upload is unfinished, and the tap isn't told", wantFix: uploads,
		},
		{
			name: "an upload never finished", unfinished: arm,
			wantWhat: "v1.2.3 lists " + arm + " as open, an upload never finished",
			wantFix:  "where it's to go, gh release delete-asset v1.2.3 " + arm + " -R example/example, then " + uploads,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := published(t, m)
			j.Command = "tap"
			keepRelease(t, j, fakemac.Commit, "built")
			m.Releases.Make("v1.2.3")
			publish(t, m, j, "built", tt.leaveOut...)
			if tt.unfinished != "" {
				m.Releases.Unfinished = map[string]map[string]bool{"v1.2.3": {tt.unfinished: true}}
			}
			tip := m.Tap.Tip()

			err := release.Tap(t.Context(), j)

			checkFailure(t, err, failure.KindFailed, tt.wantWhat, tt.wantFix)
			if got := m.Tap.Tip(); got.ID != tip.ID || len(pushes(m)) != 0 {
				t.Errorf("Tap() of %s moved the tap to %q", tt.name, got.Message)
			}
			for _, argv := range m.Argvs("gh") {
				if argv[1] == "release" && argv[2] == "download" {
					t.Errorf("Tap() of %s ran %q, want nothing downloaded", tt.name, argv)
				}
			}
		})
	}
}

func TestTap_AloneRefusesAReleaseWhoseArchivesArentWhatItsChecksumsList(t *testing.T) {
	t.Parallel()
	const arm = "kit_1.2.3_darwin_arm64.tar.gz"
	m := fakemac.New(t, t.TempDir())
	j, _ := published(t, m)
	j.Command = "tap"
	m.Releases.Make("v1.2.3")
	publish(t, m, j, "built")
	m.Releases.Put("v1.2.3", arm, []byte("another build "+arm+"\n"))
	tip := m.Tap.Tip()

	err := release.Tap(t.Context(), j)

	checkFailure(t, err, failure.KindFailed,
		"v1.2.3 serves "+arm+", and it isn't what its kit_1.2.3_checksums.txt lists: one of them is cut short, or of another build",
		"where it's to go, gh release delete-asset v1.2.3 "+arm+" -R example/example, then press run publish 1.2.3 uploads the release and tells the tap")
	if got := m.Tap.Tip(); got.ID != tip.ID || len(pushes(m)) != 0 {
		t.Errorf("Tap() of a release whose archives disagree with its checksums moved the tap to %q", got.Message)
	}
}

func TestTap_AloneRefusesAReleaseNotOnGitHub(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		tagged   bool
		wantWhat string
		wantFix  string
	}{
		{
			name: "tagged, with no GitHub release", tagged: true,
			wantWhat: "gh finds no GitHub release v1.2.3, which the release tool makes as it tags",
			wantFix:  "make it, as gh release create v1.2.3 --verify-tag -R example/example, then press run publish 1.2.3 uploads the release and tells the tap; if GitHub has it already, gh auth status says whether gh is signed in",
		},
		{
			name:     "untagged",
			wantWhat: "no tag v1.2.3: press publishes a tagged release",
			wantFix:  "fetch the tags (git fetch --tags), or name a version that's tagged; a release tagged before .press.toml's tag pattern changed publishes from a checkout of its tag",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := published(t, m)
			j.Command = "tap"
			keepRelease(t, j, fakemac.Commit, "built")
			if !tt.tagged {
				delete(m.Repo.Tags, "v1.2.3")
			}
			tip := m.Tap.Tip()

			err := release.Tap(t.Context(), j)

			checkFailure(t, err, failure.KindFailed, tt.wantWhat, tt.wantFix)
			if got := m.Tap.Tip(); got.ID != tip.ID {
				t.Errorf("Tap() of a release not on GitHub moved the tap to %q", got.Message)
			}
		})
	}
}

func TestTap_AloneFixesSayToPublishFirst(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		process process.Process
		want    string
	}{
		{name: "a workflow publishing and tapping", process: goTool(), want: "press run publish 1.2.3 uploads the release and tells the tap"},
		{
			name: "a workflow publishing, the tap in another",
			process: process.Process{Workflows: []process.Workflow{
				goTool().Workflows[0],
				{Name: "upload", Blocks: []config.Block{config.BlockGitHubRelease}},
				{Name: "announce", Blocks: []config.Block{config.BlockTap}},
			}},
			want: "press run upload 1.2.3 uploads the release, then press tap 1.2.3 tells the tap",
		},
		{name: "no process", want: "press github-release 1.2.3 uploads the release, then press tap 1.2.3 tells the tap"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := published(t, m)
			j.Command, j.Process = "tap", tt.process
			m.Releases.Make("v1.2.3")

			err := release.Tap(t.Context(), j)

			checkFailure(t, err, failure.KindFailed,
				"v1.2.3 doesn't serve kit_1.2.3_checksums.txt, kit_1.2.3_darwin_arm64.tar.gz, kit_1.2.3_darwin_amd64.tar.gz, so the tap isn't told: the formula would point at files GitHub doesn't have",
				tt.want)
		})
	}
}

func TestTap_ADryRunBeforeTheReleaseTakesWhatsKept(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := published(t, m)
	j.Command, j.DryRun = "tap", true
	keepRelease(t, j, fakemac.Commit, "built")
	commits := len(m.Tap.Commits)

	if err := release.Tap(t.Context(), j); err != nil {
		t.Fatalf("Tap() error = %v", err)
	}

	if got := lines(said); got[0] != "v1.2.3 has no GitHub release, so this says only what press would push once it is." || !strings.HasPrefix(got[1], "Would push Formula/kit.rb at 1.2.3") {
		t.Errorf("Tap() under --dry-run said %q, want what it would push once the release is made", got)
	}
	kept := j.Work.Kept("1.2.3")
	sha := func(name string) string {
		sum, err := archive.SHA256(filepath.Join(kept, name))
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	if want := "    +    sha256 \"" + sha("kit_1.2.3_darwin_arm64.tar.gz") + "\""; !slices.Contains(lines(said), want) {
		t.Errorf("Tap() under --dry-run said\n%s\nwant the kept arm64 sum, %q", said, want)
	}
	if len(m.Tap.Commits) != commits || len(pushes(m)) != 0 {
		t.Errorf("Tap() under --dry-run pushed %d times, want nothing pushed", len(pushes(m)))
	}
}

func TestTap_ADryRunBeforeTheReleaseOfATagNothingKeptFitsSaysPublishingBuildsItAgain(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := published(t, m)
	j.Command, j.DryRun = "tap", true
	elsewhere := m.Repo.Child(fakemac.Commit, strings.Repeat("c", 40), map[string]string{})
	keepRelease(t, j, elsewhere, "built")

	if err := release.Tap(t.Context(), j); err != nil {
		t.Fatalf("Tap() error = %v", err)
	}

	want := []string{
		"v1.2.3 has no GitHub release, so this says only what press would push once it is.",
		"Nothing kept fits v1.2.3, as " + elsewhere + ", the commit built, isn't under v1.2.3: publishing builds it again, and the tap would be told that build's sums.",
	}
	if got := lines(said); !slices.Equal(got[:2], want) || !slices.Contains(got, `    +    sha256 "<sha256>"`) {
		t.Errorf("Tap() under --dry-run said\n%s\nwant first\n%s\nthen the formula, its sums unknown", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(pushes(m)) != 0 {
		t.Errorf("Tap() under --dry-run pushed %d times, want none", len(pushes(m)))
	}
}
