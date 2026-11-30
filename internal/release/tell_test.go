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

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/logs"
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

func TestTell_PushesTheFormulaFilledFromTheRelease(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	before := r.m.Tap.Tip()

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if err != nil {
		t.Fatalf("Tell() error = %v", err)
	}
	tip := r.m.Tap.Tip()
	if got, want := tip.Files["Formula/kit.rb"], r.kitFormula(t, kitTemplate); got != want {
		t.Errorf("the tap's Formula/kit.rb =\n%s\nwant\n%s", got, want)
	}
	if tip.Message != "Update kit formula to 1.2.3" || tip.Parent != before.ID || tip.Files["README.md"] == "" {
		t.Errorf("the tap's tip is %q on %s, want kit's formula committed on the tap as it was", tip.Message, tip.Parent)
	}
	if want := []string{"Pushed Formula/kit.rb at 1.2.3 to the tap, " + r.m.Tap.URL + "."}; !slices.Equal(r.saidLines(), want) {
		t.Errorf("Tell() said %q, want %q", r.saidLines(), want)
	}
	if gh := r.m.Argvs("gh"); len(gh) != 0 {
		t.Errorf("Tell() ran %q, want no gh: the tap is pushed, never dispatched", gh)
	}
}

func TestTell_ACaskTakesOneSum(t *testing.T) {
	t.Parallel()
	r := newRelease(t, sitrep2, map[string]string{"packaging/homebrew/sitrep.rb": sitrepTemplate})
	want := strings.NewReplacer("{{version}}", "1.2.3", "{{sha256}}", r.sum(t, "SitRep-1.2.3.zip")).Replace(sitrepTemplate)

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if got := r.tapFile("Casks/sitrep.rb"); err != nil || got != want {
		t.Errorf("Tell() = %v, the tap's Casks/sitrep.rb =\n%s\nwant\n%s", err, got, want)
	}
	if msg := r.m.Tap.Tip().Message; msg != "Update sitrep cask to 1.2.3" {
		t.Errorf("the tap's tip is %q, want %q", msg, "Update sitrep cask to 1.2.3")
	}
}

func TestTell_PushesToThePathTheAccountsTapGives(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.Account.Tap.Formula = "Formula/k/{token}.rb"

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if got := r.tapFile("Formula/k/kit.rb"); err != nil || got != r.kitFormula(t, kitTemplate) {
		t.Errorf("Tell() = %v, the tap's Formula/k/kit.rb =\n%s\nwant the formula", err, got)
	}
}

func TestTell_RendersTheTemplateOfTheCommitKept(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	older := strings.Replace(kitTemplate, "and keep it that way", "as it was then", 1)
	built := r.m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit2, kitTemplatePath: older})
	write(t, filepath.Join(r.kept, "commit"), built+"\n")

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if got, want := r.tapFile("Formula/kit.rb"), r.kitFormula(t, older); err != nil || got != want {
		t.Errorf("Tell() = %v, the tap's Formula/kit.rb =\n%s\nwant the template of the commit kept:\n%s", err, got, want)
	}
}

func TestTell_ANewerVersionInTheTapLeavesIt(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	newer := strings.Replace(r.kitFormula(t, kitTemplate), `version "1.2.3"`, `version "1.3.0"`, 1)
	r.tapHolds("Formula/kit.rb", newer)
	commits := len(r.m.Tap.Commits)

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if err != nil {
		t.Fatalf("Tell() error = %v, want none: a later release moved the tap on", err)
	}
	want := []string{"The tap's Formula/kit.rb holds 1.3.0, newer than 1.2.3: a later release superseded this one, so the tap stays on 1.3.0."}
	if !slices.Equal(r.saidLines(), want) {
		t.Errorf("Tell() said %q, want %q", r.saidLines(), want)
	}
	if r.tapFile("Formula/kit.rb") != newer || len(r.m.Tap.Commits) != commits || len(pushes(r.m)) != 0 {
		t.Errorf("Tell() pushed %d times, the tap's Formula/kit.rb\n%s\nwant it left at 1.3.0, nothing pushed", len(pushes(r.m)), r.tapFile("Formula/kit.rb"))
	}
}

func TestTell_ANewerReleaseLandingAsItPushesLeavesTheTap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		newer := strings.Replace(r.kitFormula(t, kitTemplate), `version "1.2.3"`, `version "1.3.0"`, 1)
		var once sync.Once
		r.m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
			once.Do(func() { r.tapHolds("Formula/kit.rb", newer) })
			return r.m.Simulate(c)
		})

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil || r.tapFile("Formula/kit.rb") != newer || len(pushes(r.m)) != 1 {
			t.Errorf("Tell() = %v, pushing %d times, the tap's Formula/kit.rb\n%s\nwant the push not redone over 1.3.0, which landed first", err, len(pushes(r.m)), r.tapFile("Formula/kit.rb"))
		}
	})
}

func TestTell_ATapThatHoldsTheFileAlreadyIsLeft(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.tapHolds("Formula/kit.rb", r.kitFormula(t, kitTemplate))

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	want := []string{"The tap, " + r.m.Tap.URL + ", holds Formula/kit.rb at 1.2.3 already."}
	if err != nil || !slices.Equal(r.saidLines(), want) || len(pushes(r.m)) != 0 {
		t.Errorf("Tell() = %v, saying %q, pushing %d times; want %q, nothing pushed", err, r.saidLines(), len(pushes(r.m)), want)
	}
}

func TestTell_APrereleaseLeavesTheTap(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.Version, r.j.Tag = "1.2.3-rc.1", "v1.2.3-rc.1"

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	want := []string{"1.2.3-rc.1 is a pre-release, so the tap isn't told: it stays on the latest release."}
	if err != nil || !slices.Equal(r.saidLines(), want) {
		t.Errorf("Tell() = %v, saying %q, want %q", err, r.saidLines(), want)
	}
	if ran := r.m.Commands(); len(ran) != 0 {
		t.Errorf("Tell() of a pre-release ran %d commands, want none: the tap isn't cloned", len(ran))
	}
}

func TestTell_TheTokenInTheOtherFolderIsRefused(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.tapHolds("Casks/kit.rb", "cask \"kit\" do\nend\n")

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	checkFailure(t, err, failure.KindFailed,
		untold+"the tap's Casks/kit.rb is in the way: the tap holds kit as a cask, so it can't take it as a formula too",
		"remove Casks/kit.rb from the tap, if kit is no longer a cask; then run press upload 1.2.3 again")
	if _, found := r.m.Tap.File("Formula/kit.rb"); found {
		t.Error("Tell() pushed kit's formula beside its cask")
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

func TestTell_PatchesASchema1TagsFileFromTheClone(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit1, nil)
	r.tapHolds("Formula/kit.rb", v1Formula)

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if got, want := r.tapFile("Formula/kit.rb"), r.patchedV1(t); err != nil || got != want {
		t.Errorf("Tell() = %v, the tap's Formula/kit.rb =\n%s\nwant\n%s", err, got, want)
	}
	if gh := r.m.Argvs("gh"); len(gh) != 0 {
		t.Errorf("Tell() ran %q, want the tap's file read from press's clone, not from GitHub", gh)
	}
}

func TestTell_APushRedoneAfterARejectionPatchesTheFreshFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit1, nil)
		r.tapHolds("Formula/kit.rb", v1Formula)
		freshened := strings.Replace(v1Formula, `  desc "Set up a Mac from a config repository, and keep it that way"`, `  desc "Set up a Mac, and keep it that way"`, 1)
		var once sync.Once
		r.m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
			once.Do(func() { r.tapHolds("Formula/kit.rb", freshened) })
			return r.m.Simulate(c)
		})

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		want := strings.Replace(r.patchedV1(t), `  desc "Set up a Mac from a config repository, and keep it that way"`, `  desc "Set up a Mac, and keep it that way"`, 1)
		if got := r.tapFile("Formula/kit.rb"); err != nil || got != want {
			t.Errorf("Tell() = %v, the tap's Formula/kit.rb =\n%s\nwant the fresh file patched:\n%s", err, got, want)
		}
	})
}

func TestTell_AFailureSaysTheReleaseIsUploadedAndHowToFinish(t *testing.T) {
	t.Parallel()
	const (
		again   = "run press upload 1.2.3 again"
		schema2 = "or ship the next version on schema 2, with a template (docs/phase-2-plan.md §2.4, §2.6)"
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
			wantFix:  "add Formula/kit.rb to the tap by hand, then run press upload 1.2.3 again, which patches it; " + schema2,
		},
		{
			name:     "a schema 1 tap file of another shape",
			project:  kit1,
			tapFile:  strings.Replace(v1Formula, "  homepage", "  version \"1.2.1\"\n  homepage", 1),
			wantWhat: untold + `the tap's Formula/kit.rb doesn't patch: it has 2 lines '  version "…"', not one`,
			wantFix:  "put Formula/kit.rb right in the tap by hand, then run press upload 1.2.3 again, which patches it; " + schema2,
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

			err := release.Tell(t.Context(), r.j, told(t, r.kept))

			checkFailure(t, err, failure.KindFailed, tt.wantWhat, tt.wantFix)
		})
	}
}

func TestTell_AnotherReleaseHoldingTheCloneSaysHowToFinish(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	write(t, r.clone()+".lock", "77")
	r.j.Alive = func(pid int) bool { return pid == 77 }

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	checkFailure(t, err, failure.KindFailed,
		untold+"another press run, process 77, holds "+r.clone(),
		"run again once it ends; then run press upload 1.2.3 again")
	for _, c := range r.m.Commands() {
		if c.Dir == r.clone() || slices.Contains(c.Args, "clone") {
			t.Errorf("Tell() with the clone held ran %s in %s, want the clone untouched", c, c.Dir)
		}
	}
}

func TestTell_AnInterruptSaysTheReleaseIsUploaded(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r.m.On(fakemac.Argv("git", "push"), func(runner.Command) runner.Result {
		cancel()
		return runner.Result{Code: -1, Stderr: "context canceled"}
	})

	err := release.Tell(ctx, r.j, told(t, r.kept))

	checkFailure(t, err, failure.KindInterrupted, untold+"press was interrupted", "run press upload 1.2.3 again")
	if code := failure.ExitCode(err); code != 130 {
		t.Errorf("ExitCode(Tell()) = %d, want 130", code)
	}
}

func TestTell_ReadsNoMintVariable(t *testing.T) {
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

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if err != nil || r.tapFile("Formula/kit.rb") == "" {
		t.Fatalf("Tell() = %v, want the formula pushed", err)
	}
	if slices.ContainsFunc(asked, func(name string) bool { return strings.HasPrefix(name, "MINT_") }) {
		t.Errorf("Tell() read %q, want no MINT_ variable", asked)
	}
}

func TestTell_DryRunShowsTheDiffAndPushesNothing(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.DryRun = true
	commits := len(r.m.Tap.Commits)

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if err != nil {
		t.Fatalf("Tell() error = %v", err)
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
		t.Errorf("Tell() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(r.m.Tap.Commits) != commits || len(pushes(r.m)) != 0 {
		t.Errorf("Tell() under --dry-run pushed %d times, want nothing pushed", len(pushes(r.m)))
	}
	if _, err := os.Stat(filepath.Join(r.clone(), "Formula", "kit.rb")); !os.IsNotExist(err) {
		t.Errorf("Tell() under --dry-run left Formula/kit.rb in the clone: %v; want the clone reset to the tap", err)
	}
	if got := r.m.Run(t.Context(), cloneGit(r, "diff", "--cached", "--quiet")); !got.OK() {
		t.Errorf("git diff --cached --quiet in the clone after --dry-run = %+v, want nothing staged", got)
	}
}

// cloneGit is git with args on press's clone of the tap, as press runs it.
func cloneGit(r *keptRelease, args ...string) runner.Command {
	return runner.Command{Name: "git", Args: args, Dir: r.clone(), Env: []string{"GIT_DIR=" + filepath.Join(r.clone(), ".git"), "GIT_WORK_TREE=" + r.clone()}}
}

func TestTell_HoldsTheCloneWhileItPushes(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	var held string
	r.m.On(fakemac.Argv("git", "push"), func(c runner.Command) runner.Result {
		data, err := os.ReadFile(r.clone() + ".lock")
		held = fmt.Sprintf("%s, %v", data, err)
		return r.m.Simulate(c)
	})

	if err := release.Tell(t.Context(), r.j, told(t, r.kept)); err != nil {
		t.Fatalf("Tell() error = %v", err)
	}

	if want := "4242, <nil>"; held != want {
		t.Errorf("as Tell() pushed, %s.lock held %s; want it held by this run, %s", r.clone(), held, want)
	}
	if _, err := os.Stat(r.clone() + ".lock"); !os.IsNotExist(err) {
		t.Errorf("Tell() left %s.lock once it ended: %v; want the clone let go", r.clone(), err)
	}
}

func removeKept(t *testing.T, r *keptRelease, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(r.kept, name)); err != nil {
		t.Fatal(err)
	}
}

func TestTell_ADryRunFillsAMissingArchivesSumWithAPlaceholder(t *testing.T) {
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

			err := release.Tell(t.Context(), r.j, told(t, r.kept))

			if err != nil || !slices.Contains(r.saidLines(), `    +    sha256 "<sha256>"`) {
				t.Errorf("Tell() error = %v, said\n%s\nwant the missing archive's sum said as <sha256>", err, strings.Join(r.saidLines(), "\n"))
			}
			if len(pushes(r.m)) != 0 {
				t.Errorf("Tell() under --dry-run pushed %d times, want none", len(pushes(r.m)))
			}
		})
	}
}

func TestTell_ADryRunsFailureIsItsOwn(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.DryRun = true
	r.m.On(fakemac.Argv("git", "fetch"), fakemac.Gives(runner.Result{Code: 128, Stderr: "fatal: unable to access the tap\n"}))

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	checkFailure(t, err, failure.KindFailed, "git can't fetch the tap, git@github.com:example/homebrew-tap.git: fatal: unable to access the tap",
		"should git say the clone itself is broken, remove "+r.clone()+", and press clones the tap again")
}

func TestTell_NothingToTellWithoutATapOutput(t *testing.T) {
	t.Parallel()
	r := newRelease(t, strings.TrimSuffix(kit2, "[output.formula]\n"), nil)

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if err != nil || len(r.m.Commands()) != 0 || r.said.Len() != 0 {
		t.Errorf("Tell() error = %v, ran %d commands, said %q; want nothing done", err, len(r.m.Commands()), r.said)
	}
}

// told is the release kept in kept, as the tap is told of it.
func told(t *testing.T, kept string) release.Told {
	t.Helper()
	r, err := release.Kept(kept)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
