package release_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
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
	"github.com/leeovery/press/internal/shell"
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
// GitHub names its tag the latest release.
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
		Account: config.Account{
			Path: "/Users/someone/.config/press/account.toml", Team: fakemac.Team,
			Tap: &config.Tap{Repo: tapRepo, Workflow: "write-formula.yml", Event: "write-formula"},
		},
		Repo:    gitrepo.New(m, m.Repo.Root),
		Runner:  m,
		Finder:  m,
		Log:     logs.New(said, time.UTC),
		Getenv:  func(string) string { return "" },
		Zone:    time.UTC,
		Now:     time.Now,
		Dir:     m.Repo.Root,
		Version: "1.2.3",
		Tag:     "v1.2.3",
	}
	latestIs(m, "v1.2.3")
	return &keptRelease{m: m, j: j, said: said, kept: kept}
}

// latestIs has GitHub name tag the latest release.
func latestIs(m *fakemac.Mac, tag string) {
	m.On(fakemac.Argv("gh", "release", "view"), fakemac.Gives(runner.Result{Stdout: tag + "\n"}))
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

// body is the dispatch's body kept beside the release.
func (r *keptRelease) body() string { return filepath.Join(r.kept, "tap.json") }

// resend is the command that sends the dispatch again.
func (r *keptRelease) resend() string {
	return shell.Join([]string{"gh", "api", "repos/" + tapRepo + "/dispatches", "--method", "POST", "--input", r.body()})
}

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

func runList() []string {
	return []string{"gh", "run", "list", "-R", tapRepo, "--workflow", "write-formula.yml", "--event", "repository_dispatch", "--limit", "20", "--json", "databaseId,displayTitle"}
}

func runView(id string) []string {
	return []string{"gh", "run", "view", id, "-R", tapRepo, "--json", "status,conclusion"}
}

func TestTell_SendsTheFormulaAndWatchesItsRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Takes = 3
		start := time.Now()

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil {
			t.Fatalf("Tell() error = %v", err)
		}
		if got, want := r.m.Tap.Files["Formula/kit.rb"], r.kitFormula(t, kitTemplate); got != want {
			t.Errorf("the tap's Formula/kit.rb =\n%s\nwant\n%s", got, want)
		}
		want := [][]string{
			{"gh", "release", "view", "--json", "tagName", "--jq", ".tagName"},
			runList(),
			{"gh", "api", "repos/example/homebrew-tools/dispatches", "--method", "POST", "--input", r.body()},
			runList(),
			runView("7001"), runView("7001"), runView("7001"), runView("7001"),
		}
		if got := r.m.Argvs("gh"); !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("gh ran\n%q\nwant\n%q", got, want)
		}
		if got := time.Since(start); got != 30*time.Second {
			t.Errorf("Tell() took %v, want 30s: three looks at the run in progress, 10s apart", got)
		}
		if got, want := r.saidLines()[1], "The tap is on 1.2.3: https://github.com/example/homebrew-tools/actions/runs/7001"; got != want {
			t.Errorf("Tell() said %q last, want %q", got, want)
		}
	})
}

func TestTell_FindsItsRunByTitleAmongOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		older := &fakemac.TapRun{ID: 6990, Title: "Write formula kit v1.2.3 (aaaaaaaa)", Status: "completed", Conclusion: "success"}
		r.m.Tap.Runs = []*fakemac.TapRun{older}
		r.m.Tap.Late = 2
		r.m.On(fakemac.Argv("gh", "api", "repos/example/homebrew-tools/dispatches"), func(c runner.Command) runner.Result {
			r.m.Tap.Runs = append(r.m.Tap.Runs, &fakemac.TapRun{ID: 7001, Title: "Write formula mint v0.3.0 (bbbbbbbb)", Status: "queued"})
			res := r.m.Simulate(c)
			// The run an earlier send of the same tap.json started bears its title.
			older.Title = r.m.Tap.Runs[len(r.m.Tap.Runs)-1].Title
			return res
		})
		start := time.Now()

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil {
			t.Fatalf("Tell() error = %v", err)
		}
		var viewed []string
		for _, argv := range r.m.Argvs("gh") {
			if argv[1] == "run" && argv[2] == "view" {
				viewed = append(viewed, argv[3])
			}
		}
		if want := []string{"7002"}; !slices.Equal(viewed, want) {
			t.Errorf("Tell() watched runs %v, want %v: its own, the neighbour's and the older resend's passed over", viewed, want)
		}
		if got := time.Since(start); got != 4*time.Second {
			t.Errorf("Tell() took %v, want 4s: its run listed on the third look, 2s apart", got)
		}
	})
}

func TestTell_AFailedRunSaysHowToSendItAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Files["Casks/kit.rb"] = "cask \"kit\" do\nend\n"

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		checkFailure(t, err, failure.KindFailed,
			"example/homebrew-tools's run failed (failure), at https://github.com/example/homebrew-tools/actions/runs/7001; the release is uploaded",
			"send it again: "+r.resend())
		if code := failure.ExitCode(err); code != 1 {
			t.Errorf("ExitCode(Tell()) = %d, want 1", code)
		}
	})
}

func TestTell_ASupersededReleaseSaysSoAndLeavesTheTap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		newer := strings.Replace(r.kitFormula(t, kitTemplate), `version "1.2.3"`, `version "1.3.0"`, 1)
		r.m.Tap.Files["Formula/kit.rb"] = newer

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil {
			t.Fatalf("Tell() error = %v, want none: a later release moved the tap on", err)
		}
		want := "The tap's Formula/kit.rb holds 1.3.0, newer than 1.2.3: a later release superseded this one, so the tap stays on 1.3.0: https://github.com/example/homebrew-tools/actions/runs/7001"
		if got := r.saidLines()[1]; got != want {
			t.Errorf("Tell() said %q last, want %q", got, want)
		}
		if got := r.m.Tap.Files["Formula/kit.rb"]; got != newer {
			t.Errorf("the tap's Formula/kit.rb =\n%s\nwant it left at 1.3.0", got)
		}
	})
}

func TestTell_ASupersededRunsLogIsAskedAgainUntilGitHubHasIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Files["Formula/kit.rb"] = strings.Replace(r.kitFormula(t, kitTemplate), `version "1.2.3"`, `version "1.3.0"`, 1)
		var asks atomic.Int32
		r.m.On(fakemac.Argv("gh", "run", "view", "7001", "-R", tapRepo, "--log-failed"), func(c runner.Command) runner.Result {
			if asks.Add(1) < 3 {
				return runner.Result{}
			}
			return r.m.Simulate(c)
		})
		start := time.Now()

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil || !strings.HasPrefix(r.saidLines()[1], "The tap's Formula/kit.rb holds 1.3.0, newer than 1.2.3") {
			t.Errorf("Tell() error = %v, said %q; want the release superseded once the log comes", err, r.saidLines())
		}
		if got := time.Since(start); got != 6*time.Second {
			t.Errorf("Tell() took %v, want 6s: the log asked three times, 3s apart", got)
		}
	})
}

func TestTell_AFailedRunWhoseLogNeverComesFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Files["Formula/kit.rb"] = strings.Replace(r.kitFormula(t, kitTemplate), `version "1.2.3"`, `version "1.3.0"`, 1)
		r.m.On(fakemac.Argv("gh", "run", "view", "7001", "-R", tapRepo, "--log-failed"), fakemac.Gives(runner.Result{Code: 1, Stderr: "HTTP 502\n"}))

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		checkFailure(t, err, failure.KindFailed,
			"example/homebrew-tools's run failed (failure), at https://github.com/example/homebrew-tools/actions/runs/7001; the release is uploaded",
			"send it again: "+r.resend())
		if asks := len(slices.DeleteFunc(r.m.Argvs("gh"), func(argv []string) bool { return !slices.Contains(argv, "--log-failed") })); asks != 3 {
			t.Errorf("Tell() asked for the log %d times, want 3", asks)
		}
	})
}

// interruptOn has the nth command prefix matches end the run, as Ctrl-C
// does while it runs, and is the run's context.
func interruptOn(t *testing.T, r *keptRelease, nth int32, prefix ...string) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	var seen atomic.Int32
	r.m.On(fakemac.Argv(prefix...), func(c runner.Command) runner.Result {
		if seen.Add(1) == nth {
			cancel()
			return runner.Result{Code: -1, Stderr: "context canceled"}
		}
		return r.m.Simulate(c)
	})
	return ctx
}

func TestTell_AnInterruptBeforeTheDispatchSaysTheTapWasntTold(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		project string
		nth     int32
		argv    []string
	}{
		{name: "reading the tap's file", project: kit1, nth: 1, argv: []string{"gh", "api", "repos/example/homebrew-tools/contents/Formula/kit.rb"}},
		{name: "asking for the latest release", project: kit2, nth: 1, argv: []string{"gh", "release", "view"}},
		{name: "listing the runs", project: kit2, nth: 1, argv: runList()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRelease(t, tt.project, map[string]string{kitTemplatePath: kitTemplate})
			r.m.Tap.Files["Formula/kit.rb"] = v1Formula
			ctx := interruptOn(t, r, tt.nth, tt.argv...)

			err := release.Tell(ctx, r.j, told(t, r.kept))

			checkFailure(t, err, failure.KindInterrupted, "interrupted before the tap was told; the release is uploaded", "run press upload 1.2.3 again")
			if code := failure.ExitCode(err); code != 130 || len(r.m.Tap.Sent) != 0 {
				t.Errorf("ExitCode(Tell()) = %d, %d sent; want 130, nothing sent", code, len(r.m.Tap.Sent))
			}
		})
	}
}

func TestTell_AnInterruptAfterTheDispatchSaysItWent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		tapFiles map[string]string
		nth      int32
		argv     []string
	}{
		{name: "finding its run", nth: 2, argv: runList()},
		{name: "watching it", nth: 1, argv: runView("7001")},
		{name: "reading its failed log", tapFiles: map[string]string{"Casks/kit.rb": "cask \"kit\" do\nend\n"}, nth: 1, argv: []string{"gh", "run", "view", "7001", "-R", tapRepo, "--log-failed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
			maps.Copy(r.m.Tap.Files, tt.tapFiles)
			ctx := interruptOn(t, r, tt.nth, tt.argv...)

			err := release.Tell(ctx, r.j, told(t, r.kept))

			checkWent(t, r, err)
		})
	}
}

func TestTell_AnInterruptWaitingOnTheRunSaysItWent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Takes = 1000
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			time.Sleep(5 * time.Minute)
			cancel()
		}()

		err := release.Tell(ctx, r.j, told(t, r.kept))

		checkWent(t, r, err)
	})
}

// checkWent checks err is an interrupt once the dispatch went, saying how
// to tell whether its run moved the tap.
func checkWent(t *testing.T, r *keptRelease, err error) {
	t.Helper()
	title := "Write formula kit v1.2.3 (" + dispatchOf(t, r.body()) + ")"
	checkFailure(t, err, failure.KindInterrupted,
		"interrupted once example/homebrew-tools was sent the dispatch, whose run may yet move the tap; the release is uploaded",
		`look for a run titled "`+title+`" in example/homebrew-tools's runs (gh run list -R example/homebrew-tools --workflow write-formula.yml), and if there's none, send it: `+r.resend())
	if code := failure.ExitCode(err); code != 130 || len(r.m.Tap.Sent) != 1 {
		t.Errorf("ExitCode(Tell()) = %d, %d sent; want 130, one sent", code, len(r.m.Tap.Sent))
	}
}

func TestTell_AnInterruptedDispatchSaysItMayHaveGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		r.m.On(fakemac.Argv("gh", "api", "repos/example/homebrew-tools/dispatches"), func(runner.Command) runner.Result {
			cancel()
			return runner.Result{Code: -1, Stderr: "context canceled"}
		})

		err := release.Tell(ctx, r.j, told(t, r.kept))

		title := "Write formula kit v1.2.3 (" + dispatchOf(t, r.body()) + ")"
		checkFailure(t, err, failure.KindInterrupted,
			"interrupted sending example/homebrew-tools the dispatch, which may or may not have gone; the release is uploaded",
			`look for a run titled "`+title+`" in example/homebrew-tools's runs (gh run list -R example/homebrew-tools --workflow write-formula.yml), and if there's none, send it: `+r.resend())
		if code := failure.ExitCode(err); code != 130 {
			t.Errorf("ExitCode(Tell()) = %d, want 130", code)
		}
	})
}

// dispatchOf is the dispatch part of the body kept at path.
func dispatchOf(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		ClientPayload struct {
			Dispatch string `json:"dispatch"`
		} `json:"client_payload"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	return body.ClientPayload.Dispatch
}

func TestTell_AFailureBeforeAnythingIsSentSaysToUploadAgain(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit1, map[string]string{kitTemplatePath: kitTemplate})

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	checkFailure(t, err, failure.KindFailed,
		"example/homebrew-tools has no Formula/kit.rb for press to patch; the release is uploaded",
		"move kit to schema 2, with the tap's file as its template (docs/phase-2-plan.md §2.4, §2.6); then run press upload 1.2.3 again")
	if len(r.m.Tap.Sent) != 0 {
		t.Errorf("Tell() sent %d dispatches, want none", len(r.m.Tap.Sent))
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
				r.m.Tap.Files["Formula/kit.rb"] = tt.tapFile
			}
			removeKept(t, r, "kit_1.2.3_darwin_amd64.tar.gz")
			r.j.DryRun = true

			err := release.Tell(t.Context(), r.j, told(t, r.kept))

			if err != nil || !slices.Contains(r.saidLines(), `        sha256 "<sha256>"`) {
				t.Errorf("Tell() error = %v, said\n%s\nwant the missing archive's sum said as <sha256>", err, strings.Join(r.saidLines(), "\n"))
			}
			if len(r.m.Tap.Sent) != 0 {
				t.Errorf("Tell() sent %d dispatches, want none", len(r.m.Tap.Sent))
			}
		})
	}
}

func TestTell_ARunGhCantReadSaysSo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.On(fakemac.Argv("gh", "run", "view"), fakemac.Gives(runner.Result{Code: 1, Stderr: "HTTP 502: Bad Gateway\n"}))
		start := time.Now()

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		checkFailure(t, err, failure.KindFailed,
			"gh can't read example/homebrew-tools's run 7001: HTTP 502: Bad Gateway, at https://github.com/example/homebrew-tools/actions/runs/7001; the release is uploaded",
			"send it again: "+r.resend())
		if got := time.Since(start); got != time.Minute {
			t.Errorf("Tell() gave up after %v, want 1m0s of gh failing to read the run", got)
		}
	})
}

func TestTell_StillGoingAfter15MinutesIsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Takes = 1000
		start := time.Now()

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		checkFailure(t, err, failure.KindWaiting,
			"example/homebrew-tools's run is still going after 15 minutes, at https://github.com/example/homebrew-tools/actions/runs/7001; the release is uploaded, and the tap moves once the run ends",
			"gh run watch 7001 -R example/homebrew-tools follows it; should it fail, send it again: "+r.resend())
		if code := failure.ExitCode(err); code != 4 {
			t.Errorf("ExitCode(Tell()) = %d, want 4", code)
		}
		if got := time.Since(start); got != 15*time.Minute {
			t.Errorf("Tell() waited %v, want 15m0s", got)
		}
	})
}

func TestTell_WaitsByTheJobsClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Takes = 1000
		start := time.Now()
		read := 0
		r.j.Now = func() time.Time {
			read++
			if read == 1 {
				return start
			}
			return start.Add(15 * time.Minute)
		}

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if e, ok := errors.AsType[*failure.Error](err); !ok || e.Kind != failure.KindWaiting {
			t.Fatalf("Tell() = %v, want the wait run out", err)
		}
		if got := time.Since(start); got != 0 {
			t.Errorf("Tell() waited %v, want none: the job's clock says 15 minutes have gone once it sends", got)
		}
	})
}

func TestTell_ARunGhStopsReadingAsTheWaitEndsFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		r.m.Tap.Takes = 1000
		var views atomic.Int32
		r.m.On(fakemac.Argv("gh", "run", "view"), func(c runner.Command) runner.Result {
			if views.Add(1) > 88 {
				return runner.Result{Code: 1, Stderr: "HTTP 502: Bad Gateway\n"}
			}
			return r.m.Simulate(c)
		})

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		checkFailure(t, err, failure.KindFailed,
			"gh can't read example/homebrew-tools's run, at https://github.com/example/homebrew-tools/actions/runs/7001, which may still end and move the tap; the release is uploaded",
			"send it again: "+r.resend())
	})
}

func TestTell_OnlyTheLatestReleaseThatIsntAPrereleaseMovesTheTap(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		version, tag string
		latest       string
		underMint    bool
		wantAsks     int
		wantSaid     string
	}{
		{
			name: "a pre-release", version: "1.2.3-rc.1", tag: "v1.2.3-rc.1", latest: "v1.2.2", wantAsks: 0,
			wantSaid: "1.2.3-rc.1 is a pre-release, so the tap isn't told: it stays on the latest release.",
		},
		{
			name: "a release older than the latest", version: "1.2.3", tag: "v1.2.3", latest: "v1.3.0", wantAsks: 1,
			wantSaid: "v1.2.3 isn't the latest release: v1.3.0, newer, is, so the tap isn't told, and stays on it.",
		},
		{
			name: "a release older than the latest, under mint, asked once", version: "1.2.3", tag: "v1.2.3", latest: "v1.3.0", underMint: true, wantAsks: 1,
			wantSaid: "v1.2.3 isn't the latest release: v1.3.0, newer, is, so the tap isn't told, and stays on it.",
		},
		{
			name: "a release by hand, another named the latest", version: "1.2.3", tag: "v1.2.3", latest: "v1.2.2", wantAsks: 1,
			wantSaid: "v1.2.3 isn't the latest release, v1.2.2 is, so the tap isn't told.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
			latestIs(r.m, tt.latest)
			r.j.Version, r.j.Tag, r.j.UnderMint = tt.version, tt.tag, tt.underMint

			err := release.Tell(t.Context(), r.j, told(t, r.kept))

			if err != nil {
				t.Fatalf("Tell() error = %v", err)
			}
			if got := r.saidLines(); !slices.Equal(got, []string{tt.wantSaid}) {
				t.Errorf("Tell() said %q, want %q", got, tt.wantSaid)
			}
			if asks := len(r.m.Argvs("gh")); asks != tt.wantAsks || len(r.m.Tap.Sent) != 0 {
				t.Errorf("Tell() ran gh %d times and sent %d dispatches, want %d asks and nothing sent", asks, len(r.m.Tap.Sent), tt.wantAsks)
			}
		})
	}
}

func TestTell_UnderMintTheLatestIsAskedAgainThenFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		latestIs(r.m, "v1.2.2")
		r.j.UnderMint = true
		start := time.Now()

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		checkFailure(t, err, failure.KindFailed,
			"GitHub names v1.2.2 the latest release, not v1.2.3, just made, so the tap wasn't told; the release is uploaded",
			"once GitHub names v1.2.3 the latest, send it: "+r.resend())
		if asks, waited := len(r.m.Argvs("gh")), time.Since(start); asks != 5 || waited != 12*time.Second {
			t.Errorf("Tell() asked %d times over %v, want 5 asks, 3s apart, over 12s", asks, waited)
		}
		if _, err := os.Stat(r.body()); err != nil || len(r.m.Tap.Sent) != 0 {
			t.Errorf("Tell() left the dispatch's body: %v, and sent %d; want it kept to send, and nothing sent", err, len(r.m.Tap.Sent))
		}
	})
}

func TestTell_UnderMintALatestReleaseNamedLateStillMovesTheTap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		var asks atomic.Int32
		r.m.On(fakemac.Argv("gh", "release", "view"), func(runner.Command) runner.Result {
			if asks.Add(1) < 3 {
				return runner.Result{Stdout: "v1.2.2\n"}
			}
			return runner.Result{Stdout: "v1.2.3\n"}
		})
		r.j.UnderMint = true

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil || r.m.Tap.Files["Formula/kit.rb"] == "" {
			t.Errorf("Tell() error = %v, and the tap holds %q; want the formula written once GitHub names the tag the latest", err, r.m.Tap.Files["Formula/kit.rb"])
		}
	})
}

func TestTell_ACaskTakesOneSum(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, sitrep2, map[string]string{"packaging/homebrew/sitrep.rb": sitrepTemplate})
		want := strings.NewReplacer("{{version}}", "1.2.3", "{{sha256}}", r.sum(t, "SitRep-1.2.3.zip")).Replace(sitrepTemplate)

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil {
			t.Fatalf("Tell() error = %v", err)
		}
		if got := r.m.Tap.Files["Casks/sitrep.rb"]; got != want {
			t.Errorf("the tap's Casks/sitrep.rb =\n%s\nwant\n%s", got, want)
		}
	})
}

func TestTell_DryRunSendsNothing(t *testing.T) {
	t.Parallel()
	r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
	r.j.DryRun = true
	formula := r.kitFormula(t, kitTemplate)

	err := release.Tell(t.Context(), r.j, told(t, r.kept))

	if err != nil {
		t.Fatalf("Tell() error = %v", err)
	}
	want := []string{"Would send example/homebrew-tools Formula/kit.rb for 1.2.3, if v1.2.3 is the latest release, reading:"}
	for line := range strings.Lines(formula) {
		want = append(want, "    "+strings.TrimRight(line, "\n"))
	}
	if got := r.saidLines(); !slices.Equal(got, want) {
		t.Errorf("Tell() said\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if gh := r.m.Argvs("gh"); len(gh) != 0 {
		t.Errorf("Tell() ran %q, want no gh at all", gh)
	}
	if _, err := os.Stat(r.body()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Tell() wrote %s: %v; want nothing written", r.body(), err)
	}
}

func TestTell_WritesThePayloadBesideTheKeptRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})

		if err := release.Tell(t.Context(), r.j, told(t, r.kept)); err != nil {
			t.Fatalf("Tell() error = %v", err)
		}

		data, err := os.ReadFile(r.body())
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			EventType     string `json:"event_type"`
			ClientPayload struct {
				Tool          string `json:"tool"`
				Kind          string `json:"kind"`
				Version       string `json:"version"`
				Content       string `json:"content"`
				ContentSHA256 string `json:"content_sha256"`
				Dispatch      string `json:"dispatch"`
				DryRun        bool   `json:"dry_run"`
			} `json:"client_payload"`
		}
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatalf("%s doesn't decode: %v", r.body(), err)
		}
		p := body.ClientPayload
		content, err := base64.StdEncoding.DecodeString(p.Content)
		sum := sha256.Sum256(content)
		if err != nil || string(content) != r.kitFormula(t, kitTemplate) || p.ContentSHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("tap.json's content = %q (%v), sum %s; want the formula rendered, and its sum", content, err, p.ContentSHA256)
		}
		if body.EventType != "write-formula" || p.Tool != "kit" || p.Kind != "formula" || p.Version != "1.2.3" || p.DryRun ||
			!regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(p.Dispatch) {
			t.Errorf("tap.json = %s, want event write-formula, kit's formula at 1.2.3, a dispatch of 8 hex digits, no dry run", data)
		}
		if len(r.m.Tap.Sent) != 1 || r.m.Tap.Sent[0] != string(data) {
			t.Errorf("Tell() sent %q, want tap.json as it is kept", r.m.Tap.Sent)
		}
		if got, want := r.m.Tap.Runs[0].Title, "Write formula kit v1.2.3 ("+p.Dispatch+")"; got != want {
			t.Errorf("the run's title = %q, want %q", got, want)
		}
	})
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

func TestTell_PatchesAV1ProjectsFormula(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit1, nil)
		r.m.Tap.Files["Formula/kit.rb"] = v1Formula
		want := strings.NewReplacer(
			`version "1.2.2"`, `version "1.2.3"`,
			strings.Repeat("1", 64), r.sum(t, "kit_1.2.3_darwin_arm64.tar.gz"),
			strings.Repeat("2", 64), r.sum(t, "kit_1.2.3_darwin_amd64.tar.gz"),
		).Replace(v1Formula)

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil {
			t.Fatalf("Tell() error = %v", err)
		}
		if got := r.m.Tap.Files["Formula/kit.rb"]; got != want {
			t.Errorf("the tap's Formula/kit.rb =\n%s\nwant\n%s", got, want)
		}
		if first, want := r.m.Argvs("gh")[0], []string{"gh", "api", "repos/example/homebrew-tools/contents/Formula/kit.rb", "--jq", ".content"}; !slices.Equal(first, want) {
			t.Errorf("Tell() first ran %q, want %q", first, want)
		}
	})
}

func TestTell_RendersTheTemplateOfTheCommitKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelease(t, kit2, map[string]string{kitTemplatePath: kitTemplate})
		older := strings.Replace(kitTemplate, "and keep it that way", "as it was then", 1)
		built := r.m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{".press.toml": kit2, kitTemplatePath: older})
		write(t, filepath.Join(r.kept, "commit"), built+"\n")

		err := release.Tell(t.Context(), r.j, told(t, r.kept))

		if err != nil {
			t.Fatalf("Tell() error = %v", err)
		}
		if got, want := r.m.Tap.Files["Formula/kit.rb"], r.kitFormula(t, older); got != want {
			t.Errorf("the tap's Formula/kit.rb =\n%s\nwant the template of the commit kept:\n%s", got, want)
		}
	})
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
