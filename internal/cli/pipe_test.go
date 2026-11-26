package cli_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/runner"
)

// brokenPipe is a stderr whose reader has gone: each write fails as one to
// a closed pipe does once press catches SIGPIPE.
type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, syscall.EPIPE }

func TestPrepare_AStderrWhoseReaderHasGoneStopsTheRunAsEver(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "kit", 2).on(t, b)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		// The hang-up that ends mint, its pipe gone with it, as Apple notarises.
		b.m.On(fakemac.Argv("xcrun", "notarytool", "submit"), func(c runner.Command) runner.Result {
			stop()
			return b.m.Simulate(c)
		})

		code, _ := b.pressInto(ctx, brokenPipe{}, "prepare", "1.2.3")

		logged := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(b.m.Home, "logs", "kit-1.2.3.log"))), "\n")
		if last := logged[len(logged)-1]; code != 130 || !strings.HasPrefix(last, "press: interrupted") {
			t.Errorf("press prepare 1.2.3, its stderr gone, then interrupted = %d, its log ending %q, want 130, the interrupt the log's last words", code, last)
		}
		if lock := filepath.Join(b.cache(), "kit", "lock"); files.IsRegular(lock) {
			t.Errorf("press prepare 1.2.3, its stderr gone, left its lock %s", lock)
		}
	})
}

func TestPrepare_TheLogHoldsTheCommandsRunBeforeItOpened(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		projectNamed(t, "ferry", 2).on(t, b)

		if code, _, stderr := b.press(t.Context(), "prepare", "1.2.3"); code != 0 {
			t.Fatalf("press prepare 1.2.3 = %d, saying\n%s", code, stderr)
		}

		logged := strings.Split(readFile(t, filepath.Join(b.m.Home, "logs", "Ferry-1.2.3.log")), "\n")
		for _, want := range []string{
			"$ git rev-parse --show-toplevel",
			"$ git show " + fakemac.Commit + ":.press.toml",
			"$ xcodebuild -showBuildSettings -json -project Ferry.xcodeproj -scheme Ferry -configuration Release",
		} {
			if i := slices.Index(logged, want); i < 1 || !strings.HasPrefix(logged[0], "== press prepare 1.2.3, ") {
				t.Errorf("the log of press prepare 1.2.3 holds %q at line %d, after %q, want it after the header", want, i, logged[0])
			}
		}
	})
}
