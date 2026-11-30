package cli_test

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/cli"
	"github.com/leeovery/press/internal/failure"
)

// verbs are press's verbs, each with arguments it takes.
var verbs = []string{
	"check", "run", "build", "sign", "notarise", "staple", "verify", "package", "sum", "keep",
	"archive", "github-release", "tap", "testflight", "agent", "version",
}

// readsNoConfig are the verbs that run on a Mac with no config.
var readsNoConfig = map[string]bool{"agent": true, "version": true}

func TestRun_HelpGoesToStdoutAndExits0(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
	}{
		{name: "bare", args: nil},
		{name: "--help", args: []string{"--help"}},
		{name: "-h", args: []string{"-h"}},
		{name: "help", args: []string{"help"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := run(t.Context(), t, tt.args...)

			if code != 0 || !strings.HasPrefix(stdout, "press builds, signs, notarises and ships") || stderr != "" {
				t.Errorf("press %q = %d, stdout %q, stderr %q, want 0 and press's help on stdout alone", tt.args, code, stdout, stderr)
			}
		})
	}
}

func TestRun_AVerbsHelpGoesToStdoutAndExits0(t *testing.T) {
	t.Parallel()
	for _, verb := range verbs {
		for _, args := range [][]string{{verb, "--help"}, {verb, "-h"}, {"help", verb}} {
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				t.Parallel()

				code, stdout, stderr := run(t.Context(), t, args...)

				if code != 0 || !strings.HasPrefix(stdout, "Usage: press "+verb) || stderr != "" {
					t.Errorf("press %q = %d, stdout %q, stderr %q, want 0 and %s's help on stdout alone", args, code, stdout, stderr, verb)
				}
			})
		}
	}
}

func TestRun_AnUnknownVerbIsUsageExit2WithHelpOnStderr(t *testing.T) {
	t.Parallel()

	code, stdout, stderr := run(t.Context(), t, "relase", "1.2.3")

	if code != 2 || stdout != "" {
		t.Errorf("press relase = %d, stdout %q, want 2 and nothing on stdout", code, stdout)
	}
	first, help, _ := strings.Cut(stderr, "\n\n")
	if want := `press: press has no verb "relase"`; first != want {
		t.Errorf("press relase said %q first, want %q", first, want)
	}
	if !strings.HasPrefix(help, "press builds, signs, notarises and ships") {
		t.Errorf("press relase said %q after its error, want press's help", help)
	}
}

func TestRun_AVerbsUsageErrorIsFollowedByItsHelp(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "an unknown flag", args: []string{"sign", "--force"}, want: "press: unknown flag: --force\n\n" + verbHelp(t, "sign")},
		{name: "a flag of another verb", args: []string{"tap", "--dev"}, want: "press: unknown flag: --dev\n\n" + verbHelp(t, "tap")},
		{name: "run with no workflow", args: []string{"run"}, want: "press: press run takes a workflow to run, as press run prepare 1.2.3\n\n" + verbHelp(t, "run")},
		{name: "run with too much", args: []string{"run", "prepare", "1.2.3", "v1.2.3", "extra"}, want: "press: press run takes a workflow, a version and a ref at most\n\n" + verbHelp(t, "run")},
		{name: "a publishing block given a ref", args: []string{"testflight", "1.2.3", "v1.2.3"}, want: "press: press testflight takes a version at most\n\n" + verbHelp(t, "testflight")},
		{name: "too many arguments", args: []string{"build", "1.2.3", "v1.2.3", "extra"}, want: "press: press build takes a version and a ref at most\n\n" + verbHelp(t, "build")},
		{name: "an argument to a step", args: []string{"notarise", "1.2.3"}, want: "press: press notarise takes no arguments\n\n" + verbHelp(t, "notarise")},
		{name: "an unknown flag of press's", args: []string{"--force"}, want: "press: unknown flag: --force\n\n" + rootHelp(t)},
		{name: "an argument to version", args: []string{"version", "now"}, want: "press: press version takes no arguments\n\n" + verbHelp(t, "version")},
		{name: "help asked of no verb", args: []string{"relase", "--help"}, want: `press: press has no verb "relase"` + "\n\n" + rootHelp(t)},
		{name: "help asked of no verb, briefly", args: []string{"relase", "-h"}, want: `press: press has no verb "relase"` + "\n\n" + rootHelp(t)},
		{name: "the version asked with no verb", args: []string{"--version", "relase"}, want: `press: press has no verb "relase"` + "\n\n" + rootHelp(t)},
		{name: "help for no verb", args: []string{"help", "relase"}, want: `press: press has no verb "relase"` + "\n\n" + rootHelp(t)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := run(t.Context(), t, tt.args...)

			if code != 2 || stdout != "" || stderr != tt.want {
				t.Errorf("press %q = %d, stdout %q, stderr\n%s\nwant 2, nothing on stdout, stderr\n%s", tt.args, code, stdout, stderr, tt.want)
			}
		})
	}
}

func TestRun_ARefComesAfterAVersion(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"build", "", "main"}, {"archive", "", "main"}, {"run", "prepare", "", "main"}} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := run(t.Context(), t, args...)

			want := "press: a ref comes after a version\n\n" + verbHelp(t, args[0])
			if code != 2 || stdout != "" || stderr != want {
				t.Errorf("press %q = %d, stdout %q, stderr\n%s\nwant 2, stderr\n%s", args, code, stdout, stderr, want)
			}
		})
	}
}

func TestRun_VersionPrintsTheStamp(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"version"}, {"--version"}} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := run(t.Context(), t, args...)

			if want := "press version " + buildinfo.Version + "\n"; code != 0 || stdout != want || stderr != "" {
				t.Errorf("press %s = %d, stdout %q, stderr %q, want 0, %q", args[0], code, stdout, stderr, want)
			}
		})
	}
}

func TestRun_EveryVerbsHelpFits80Columns(t *testing.T) {
	t.Parallel()
	for _, args := range append([][]string{{"help"}}, helpOfEachVerb()...) {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()

			_, stdout, _ := run(t.Context(), t, args...)

			for i, line := range strings.Split(stdout, "\n") {
				if n := utf8.RuneCountInString(line); n > 80 {
					t.Errorf("press %q, line %d, is %d columns: %q", args, i+1, n, line)
				}
			}
		})
	}
}

func TestRun_EachVerbNeedsTheAccountsConfig(t *testing.T) {
	t.Parallel()
	var lines [][]string
	for _, verb := range verbs {
		if readsNoConfig[verb] {
			continue
		}
		args := []string{verb}
		if verb == "run" {
			args = append(args, "prepare")
		}
		if needsVersion[verb] {
			args = append(args, "1.2.3")
		}
		lines = append(lines, args)
	}
	// A version a verb may leave out, given and good, reaches the config too.
	lines = append(lines, []string{"check", "1.2.3"}, []string{"archive", "1.2.3"})
	for _, args := range lines {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()

			code, stdout, stderr := runIn(t.Context(), t, home, args...)

			want := "press: press has no account config at " + filepath.Join(home, ".config", "press", "account.toml") + "\n" +
				"fix: write one with schema = 2, [apple] team, and [app_store_connect] key_id and issuer (https://github.com/leeovery/press/blob/main/docs/reference/account-toml.md); PRESS_CONFIG_DIR names another folder\n"
			if code != 3 || stdout != "" || stderr != want {
				t.Errorf("press %q = %d, stdout %q, stderr %q, want 3, %q", args, code, stdout, stderr, want)
			}
		})
	}
}

// needsVersion is each verb a version is required of.
var needsVersion = map[string]bool{"run": true, "build": true, "github-release": true, "tap": true, "testflight": true}

func TestRun_AVersionIsRefusedBeforeAnyConfigIsRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args     []string
		wantWhat string
		wantFix  string
	}{
		{args: []string{"build"}, wantWhat: "no version", wantFix: "give it, as press build 1.2.3"},
		{args: []string{"run", "prepare"}, wantWhat: "no version", wantFix: "give it, as press run prepare 1.2.3"},
		{args: []string{"github-release"}, wantWhat: "no version", wantFix: "give it, as press github-release 1.2.3"},
		{args: []string{"tap", "--dry-run"}, wantWhat: "no version", wantFix: "give it, as press tap 1.2.3"},
		{args: []string{"testflight"}, wantWhat: "no version", wantFix: "give it, as press testflight 1.2.3"},
		{args: []string{"build", "1.2"}, wantWhat: "1.2 isn't a version, as 1.2.3 or 1.2.3-check"},
		{args: []string{"run", "publish", "v1.2.3"}, wantWhat: "v1.2.3 isn't a version, as 1.2.3 or 1.2.3-check"},
		{args: []string{"check", "next"}, wantWhat: "next isn't a version, as 1.2.3 or 1.2.3-check"},
		{args: []string{"archive", "1.2.3.4"}, wantWhat: "1.2.3.4 isn't a version, as 1.2.3 or 1.2.3-check"},
		{args: []string{"tap", "1"}, wantWhat: "1 isn't a version, as 1.2.3 or 1.2.3-check"},
		{args: []string{"run", "1.2.3"}, wantWhat: "1.2.3 is a version, and press run takes a workflow first", wantFix: "name the workflow first, as press run prepare 1.2.3"},
		{args: []string{"run", "1.2.3", "prepare"}, wantWhat: "1.2.3 is a version, and press run takes a workflow first", wantFix: "name the workflow first, as press run prepare 1.2.3"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := runIn(t.Context(), t, t.TempDir(), tt.args...)

			want := "press: " + tt.wantWhat + "\n"
			if tt.wantFix != "" {
				want += "fix: " + tt.wantFix + "\n"
			}
			want += "\nUsage: press " + tt.args[0] + " "
			if code != 2 || stdout != "" || !strings.HasPrefix(stderr, want) {
				t.Errorf("press %q with no account.toml = %d, stdout %q, stderr %q, want 2, starting %q", tt.args, code, stdout, stderr, want)
			}
		})
	}
}

func TestExecute_EachVerbIsCalledWithWhatItsCommandLineSays(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want called
	}{
		{args: []string{"check"}, want: called{"check", cli.Call{}}},
		{args: []string{"check", "1.2.3"}, want: called{"check", cli.Call{Version: "1.2.3"}}},
		{args: []string{"build", "1.2.3"}, want: called{"build", cli.Call{Version: "1.2.3"}}},
		{args: []string{"build", "1.2.3", "v1.2.3"}, want: called{"build", cli.Call{Version: "1.2.3", Ref: "v1.2.3"}}},
		{args: []string{"sign", "--dev", "app/build"}, want: called{"sign", cli.Call{Folder: "app/build", Dev: true}}},
		{args: []string{"sign"}, want: called{"sign", cli.Call{}}},
		{args: []string{"notarise"}, want: called{"notarise", cli.Call{}}},
		{args: []string{"staple"}, want: called{"staple", cli.Call{}}},
		{args: []string{"verify", "--dev"}, want: called{"verify", cli.Call{Dev: true}}},
		{args: []string{"verify", "out"}, want: called{"verify", cli.Call{Folder: "out"}}},
		{args: []string{"package"}, want: called{"package", cli.Call{}}},
		{args: []string{"sum"}, want: called{"sum", cli.Call{}}},
		{args: []string{"keep"}, want: called{"keep", cli.Call{}}},
		{args: []string{"run", "prepare", "1.2.3", "main"}, want: called{"run", cli.Call{Workflow: "prepare", Version: "1.2.3", Ref: "main"}}},
		{args: []string{"run", "publish", "1.2.3", "--dry-run"}, want: called{"run", cli.Call{Workflow: "publish", Version: "1.2.3", DryRun: true}}},
		{args: []string{"run", "publish"}, want: called{"run", cli.Call{Workflow: "publish"}}},
		{args: []string{"archive"}, want: called{"archive", cli.Call{}}},
		{args: []string{"archive", "1.2.3", "v1.2.3"}, want: called{"archive", cli.Call{Version: "1.2.3", Ref: "v1.2.3"}}},
		{args: []string{"github-release", "1.2.3"}, want: called{"github-release", cli.Call{Version: "1.2.3"}}},
		{args: []string{"tap", "--dry-run"}, want: called{"tap", cli.Call{DryRun: true}}},
		{args: []string{"tap", "1.2.3", "--dry-run"}, want: called{"tap", cli.Call{Version: "1.2.3", DryRun: true}}},
		{args: []string{"testflight", "1.2.3"}, want: called{"testflight", cli.Call{Version: "1.2.3"}}},
		{args: []string{"agent"}, want: called{"agent", cli.Call{}}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			v := &recordingVerbs{}
			var out, errOut bytes.Buffer
			root := cli.NewRootCommand(v, &out)
			root.SetOut(&out)
			root.SetErr(&errOut)

			code := cli.Execute(t.Context(), root, tt.args, func(_ *cobra.Command, err error) { t.Errorf("press %q showed %v", tt.args, err) })

			if code != 0 || !slices.Equal(v.calls, []called{tt.want}) {
				t.Errorf("press %q = %d, calling %+v, want 0, calling %+v", tt.args, code, v.calls, tt.want)
			}
		})
	}
}

func TestExecute_AnInterruptIsExit130WhateverItLeft(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	v := &recordingVerbs{err: failure.Failf("can't archive the app: xcodebuild: signal: killed"), cancel: cancel}
	root := cli.NewRootCommand(v, &bytes.Buffer{})
	var log sayings

	code := cli.Execute(ctx, root, []string{"build", "1.2.3"}, cli.Show(&log, &bytes.Buffer{}))

	if want := []string{"press: interrupted"}; code != 130 || !slices.Equal(log, want) {
		t.Errorf("press build, interrupted, = %d, saying %q, want 130, saying %q", code, log, want)
	}
}

func TestExecute_AnInterruptThatSaysWhatItLeftKeepsItsWords(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	stopped := &failure.Error{
		Kind: failure.KindInterrupted, What: "interrupted sending the dispatch, which may or may not have gone",
		Fix: "look for its run before sending it again", Err: context.Canceled,
	}
	v := &recordingVerbs{err: stopped, cancel: cancel}
	root := cli.NewRootCommand(v, &bytes.Buffer{})
	var log sayings

	code := cli.Execute(ctx, root, []string{"tap", "1.2.3"}, cli.Show(&log, &bytes.Buffer{}))

	want := []string{"press: interrupted sending the dispatch, which may or may not have gone", "fix: look for its run before sending it again"}
	if code != 130 || !slices.Equal(log, want) {
		t.Errorf("press tap, interrupted, = %d, saying %q, want 130, saying %q", code, log, want)
	}
}

func TestExecute_AVerbsOwnHookLeavesItsFailuresTheirKind(t *testing.T) {
	t.Parallel()
	v := &recordingVerbs{err: failure.Fail("the signing keychain won't open", "")}
	root := cli.NewRootCommand(v, &bytes.Buffer{})
	sign, _, err := root.Find([]string{"sign"})
	if err != nil {
		t.Fatal(err)
	}
	sign.PersistentPreRunE = func(*cobra.Command, []string) error { return nil }
	var log sayings

	code := cli.Execute(t.Context(), root, []string{"sign"}, cli.Show(&log, &bytes.Buffer{}))

	if want := []string{"press: the signing keychain won't open"}; code != 1 || !slices.Equal(log, want) {
		t.Errorf("press sign, with a hook of its own, = %d, saying %q, want 1, saying %q", code, log, want)
	}
}

func TestShow_SaysTheFixOnALineOfItsOwn(t *testing.T) {
	t.Parallel()
	v := &recordingVerbs{err: failure.Fail(
		"the signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names",
		"kit status apple-signing says what's wrong, and kit apply puts it right",
	)}
	root := cli.NewRootCommand(v, &bytes.Buffer{})
	var log sayings
	var stderr bytes.Buffer

	code := cli.Execute(t.Context(), root, []string{"sign"}, cli.Show(&log, &stderr))

	want := []string{
		"press: the signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names",
		"fix: kit status apple-signing says what's wrong, and kit apply puts it right",
	}
	if code != 1 || !slices.Equal(log, want) || stderr.Len() != 0 {
		t.Errorf("press sign = %d, saying %q, then %q, want 1, saying %q alone", code, log, stderr.String(), want)
	}
}

// run runs press on args as main does, but with no real runner, and returns
// its exit code and what it wrote to stdout and stderr.
func run(ctx context.Context, t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runIn(ctx, t, t.TempDir(), args...)
}

// runIn is run, with home as the home folder.
func runIn(ctx context.Context, t *testing.T, home string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = cli.Run(ctx, cli.Process{
		Args:   args,
		Getenv: func(string) string { return "" },
		Home:   home,
		Temp:   t.TempDir(),
		Dir:    t.TempDir(),
		Stdout: &out,
		Stderr: &errOut,
		Zone:   time.UTC,
	})
	return code, out.String(), errOut.String()
}

func helpOfEachVerb() [][]string {
	var args [][]string
	for _, verb := range verbs {
		args = append(args, []string{"help", verb})
	}
	return args
}

func verbHelp(t *testing.T, verb string) string {
	t.Helper()
	_, stdout, _ := run(t.Context(), t, "help", verb)
	return stdout
}

func rootHelp(t *testing.T) string {
	t.Helper()
	_, stdout, _ := run(t.Context(), t, "help")
	return stdout
}

// sayings are the lines said through Show.
type sayings []string

func (s *sayings) Say(line string) { *s = append(*s, line) }

// called is a call of one of Verbs' methods: the verb's name and its Call.
type called struct {
	verb string
	call cli.Call
}

// recordingVerbs notes each verb called, cancels the run where given cancel,
// and returns err.
type recordingVerbs struct {
	calls  []called
	cancel context.CancelFunc
	err    error
}

func (v *recordingVerbs) do(verb string, call cli.Call) error {
	v.calls = append(v.calls, called{verb: verb, call: call})
	if v.cancel != nil {
		v.cancel()
	}
	return v.err
}

func (v *recordingVerbs) Check(_ context.Context, c cli.Call) error    { return v.do("check", c) }
func (v *recordingVerbs) Run(_ context.Context, c cli.Call) error      { return v.do("run", c) }
func (v *recordingVerbs) Build(_ context.Context, c cli.Call) error    { return v.do("build", c) }
func (v *recordingVerbs) Sign(_ context.Context, c cli.Call) error     { return v.do("sign", c) }
func (v *recordingVerbs) Notarise(_ context.Context, c cli.Call) error { return v.do("notarise", c) }
func (v *recordingVerbs) Staple(_ context.Context, c cli.Call) error   { return v.do("staple", c) }
func (v *recordingVerbs) Verify(_ context.Context, c cli.Call) error   { return v.do("verify", c) }
func (v *recordingVerbs) Package(_ context.Context, c cli.Call) error  { return v.do("package", c) }
func (v *recordingVerbs) Sum(_ context.Context, c cli.Call) error      { return v.do("sum", c) }
func (v *recordingVerbs) Keep(_ context.Context, c cli.Call) error     { return v.do("keep", c) }
func (v *recordingVerbs) Archive(_ context.Context, c cli.Call) error  { return v.do("archive", c) }
func (v *recordingVerbs) GitHubRelease(_ context.Context, c cli.Call) error {
	return v.do("github-release", c)
}
func (v *recordingVerbs) Tap(_ context.Context, c cli.Call) error { return v.do("tap", c) }
func (v *recordingVerbs) TestFlight(_ context.Context, c cli.Call) error {
	return v.do("testflight", c)
}
func (v *recordingVerbs) Agent(_ context.Context, c cli.Call) error { return v.do("agent", c) }
