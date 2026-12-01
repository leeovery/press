package failure_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/failure"
)

func TestExitCode_MapsEachKind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "no error", err: nil, want: 0},
		{name: "a failure", err: failure.Fail("the signing keychain won't open", ""), want: 1},
		{name: "a usage error", err: failure.Usagef("a ref comes after a version"), want: 2},
		{name: "a config error", err: failure.Configf(".press.toml", "schema is 3, newer than the schema 2 this press reads"), want: 3},
		{name: "a wait run out", err: failure.Waitingf("xcrun notarytool wait 1 picks it up", "Apple hasn't finished notarising"), want: 4},
		{name: "an interrupt", err: failure.Interrupted(errors.New("signal: killed")), want: 130},
		{name: "a wrapped cancel", err: fmt.Errorf("can't archive the app: %w", context.Canceled), want: 130},
		{name: "a cancel wrapped in a failure", err: failure.Failf("can't sign kit: %w", context.Canceled), want: 130},
		{name: "a wrapped config error", err: fmt.Errorf("load: %w", failure.Configf("account.toml", "apple.team is missing")), want: 3},
		{name: "an error press didn't make", err: errors.New("disk full"), want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := failure.ExitCode(tt.err); got != tt.want {
				t.Errorf("ExitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestError_SaysWhatAndCarriesTheFixApart(t *testing.T) {
	t.Parallel()
	err := failure.Fail(
		"the signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names",
		"kit status apple-signing says what's wrong, and kit apply puts it right.",
	)

	e, ok := errors.AsType[*failure.Error](err)
	if !ok {
		t.Fatalf("Fail() = %T, want a *failure.Error", err)
	}
	if want := "the signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names"; err.Error() != want {
		t.Errorf("Fail().Error() = %q, want %q", err.Error(), want)
	}
	if want := "kit status apple-signing says what's wrong, and kit apply puts it right."; e.Fix != want {
		t.Errorf("Fail().Fix = %q, want %q", e.Fix, want)
	}
}

func TestFailf_WrapsWhatItsWVerbNames(t *testing.T) {
	t.Parallel()
	cause := fmt.Errorf("open /Users/someone/.secrets.zsh: %w", fs.ErrPermission)

	err := failure.Failf("can't read the password file: %w", cause)

	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Failf(%%w) = %v, want it to wrap fs.ErrPermission", err)
	}
	if want := "can't read the password file: open /Users/someone/.secrets.zsh: permission denied"; err.Error() != want {
		t.Errorf("Failf(%%w).Error() = %q, want %q", err.Error(), want)
	}
}

func TestFailf_WithoutWWrapsNothing(t *testing.T) {
	t.Parallel()

	err := failure.Failf("can't read the password file: %v", fs.ErrPermission)

	if errors.Is(err, fs.ErrPermission) {
		t.Errorf("Failf(%%v) = %v, want it to wrap nothing", err)
	}
}

func TestInterrupted_SaysInterruptedAndKeepsWhatTheStopLeft(t *testing.T) {
	t.Parallel()
	cause := fmt.Errorf("can't archive the app: %w", context.Canceled)

	err := failure.Interrupted(cause)

	if err.Error() != "interrupted" || !errors.Is(err, context.Canceled) {
		t.Errorf("Interrupted(%v) = %q, wrapping the cancel %v, want %q wrapping it", cause, err.Error(), errors.Is(err, context.Canceled), "interrupted")
	}
}

func TestConfigf_NamesTheFileFirst(t *testing.T) {
	t.Parallel()

	err := failure.Configf("/Users/someone/.config/press/account.toml", "apple.team %q isn't ten capitals and digits", "abc")

	if want := `/Users/someone/.config/press/account.toml: apple.team "abc" isn't ten capitals and digits`; err.Error() != want {
		t.Errorf("Configf().Error() = %q, want %q", err.Error(), want)
	}
}

func TestKind_NamesEachKind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind failure.Kind
		want string
	}{
		{kind: failure.KindFailed, want: "failed"},
		{kind: failure.KindUsage, want: "usage"},
		{kind: failure.KindConfig, want: "config"},
		{kind: failure.KindWaiting, want: "waiting"},
		{kind: failure.KindInterrupted, want: "interrupted"},
		{kind: failure.Kind(9), want: "Kind(9)"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := tt.kind.String(); got != tt.want {
				t.Errorf("Kind(%d).String() = %q, want %q", int(tt.kind), got, tt.want)
			}
		})
	}
}

func TestJoinFixes_JoinsEachFixGivenAsClauses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		fixes []string
		want  string
	}{
		{name: "none", want: ""},
		{name: "one", fixes: []string{"remove all but one from it"}, want: "remove all but one from it"},
		{name: "two", fixes: []string{"remove all but one from it", "kit apply puts it right"}, want: "remove all but one from it; kit apply puts it right"},
		{name: "an empty one left out", fixes: []string{"remove all but one from it", ""}, want: "remove all but one from it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := failure.JoinFixes(tt.fixes...); got != tt.want {
				t.Errorf("JoinFixes(%q) = %q, want %q", tt.fixes, got, tt.want)
			}
		})
	}
}

func TestWaitingf_IsAWaitWithItsFix(t *testing.T) {
	t.Parallel()
	err := failure.Waitingf("xcrun notarytool wait 1 picks it up", "Apple hasn't answered submission %s in about an hour", "1")

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.Kind != failure.KindWaiting || e.What != "Apple hasn't answered submission 1 in about an hour" || e.Fix != "xcrun notarytool wait 1 picks it up" {
		t.Errorf("Waitingf() = %#v, want a wait, worded, with its fix", err)
	}
}

func TestDoc_IsThePageOnGitHub(t *testing.T) {
	t.Parallel()
	want := "https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md"
	if got := failure.Doc("reference/press-toml.md"); got != want {
		t.Errorf("Doc(%q) = %q, want %q", "reference/press-toml.md", got, want)
	}
}

// docCited is a page a message points at, as Doc's argument.
var docCited = regexp.MustCompile(`failure\.Doc\("([^"]+)"\)`)

func TestDoc_EveryPageCitedIsInTheDocs(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	cited := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && strings.HasPrefix(d.Name(), ".") && path != root:
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go"):
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range docCited.FindAllStringSubmatch(string(data), -1) {
			cited[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cited) == 0 {
		t.Fatal("no message cites a page with failure.Doc, so this test checks nothing")
	}
	for page := range cited {
		info, err := os.Stat(filepath.Join(root, "docs", page))
		switch {
		case err != nil:
			t.Errorf("failure.Doc(%q) points at a page the docs lack: %v", page, err)
		case !info.Mode().IsRegular():
			t.Errorf("failure.Doc(%q) points at %s, which isn't a page", page, info.Mode().Type())
		}
	}
}
