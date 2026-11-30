package logs_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/press/internal/logs"
	"github.com/leeovery/press/internal/runner"
)

// started is when the runs here began, as the Mac's clock read it.
var started = time.Date(2026, time.November, 26, 14, 3, 12, 0, time.UTC)

func TestLog_OpensPrivatelyAndAnnounces(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "Logs", "press", "kit-1.2.3.log")
	log := newLog(&stderr)

	if err := log.Open(path, logs.AnnounceHeader, []string{"run", "prepare", "1.2.3"}); err != nil {
		t.Fatalf("Open(%s) error = %v", path, err)
	}
	t.Cleanup(func() { _ = log.Close() })

	header := "== press run prepare 1.2.3, Thu Nov 26 14:03:12 2026, logged to " + path + "\n"
	if got := stderr.String(); got != header {
		t.Errorf("Open said %q on stderr, want %q", got, header)
	}
	if got := read(t, path); got != header {
		t.Errorf("the log holds %q, want %q", got, header)
	}
	if mode := modeOf(t, filepath.Dir(path)); mode != 0o700 {
		t.Errorf("the log's folder has mode %v, want 0700", mode)
	}
	if mode := modeOf(t, path); mode != 0o600 {
		t.Errorf("the log has mode %v, want 0600", mode)
	}
}

func TestLog_MakesAnOpenLogPrivateAgain(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "logs")
	path := filepath.Join(dir, "kit-1.2.3.log")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("== press build 1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := newLog(&bytes.Buffer{})

	if err := log.Open(path, logs.AnnounceHeader, []string{"sign"}); err != nil {
		t.Fatalf("Open(%s) error = %v", path, err)
	}
	t.Cleanup(func() { _ = log.Close() })

	if mode := modeOf(t, dir); mode != 0o700 {
		t.Errorf("the log's folder has mode %v, want 0700", mode)
	}
	if mode := modeOf(t, path); mode != 0o600 {
		t.Errorf("the log has mode %v, want 0600", mode)
	}
	want := "== press build 1.2.3\n== press sign, Thu Nov 26 14:03:12 2026, logged to " + path + "\n"
	if got := read(t, path); got != want {
		t.Errorf("the log holds %q, want %q: a release's verbs share its log", got, want)
	}
}

func TestLog_CheckWritesItsHeaderToTheLogAlone(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "kit-1.2.3.log")
	log := newLog(&stderr)

	if err := log.Open(path, logs.AnnounceNothing, []string{"check"}); err != nil {
		t.Fatalf("Open(%s) error = %v", path, err)
	}
	t.Cleanup(func() { _ = log.Close() })

	if got := stderr.String(); got != "" {
		t.Errorf("Open said %q on stderr, want nothing", got)
	}
	if want := "== press check, Thu Nov 26 14:03:12 2026, logged to " + path + "\n"; read(t, path) != want {
		t.Errorf("the log holds %q, want %q", read(t, path), want)
	}
}

func TestLog_SaysToStderrAndTheFile(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "kit-1.2.3.log")
	log := newLog(&stderr)
	if err := log.Open(path, logs.AnnounceNothing, []string{"sign"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })

	log.Say("Signing kit.app")
	log.Sayf("Signed %d parts", 3)
	log.Write("to the log alone")

	if want := "Signing kit.app\nSigned 3 parts\n"; stderr.String() != want {
		t.Errorf("stderr holds %q, want %q", stderr.String(), want)
	}
	want := []string{"Signing kit.app", "Signed 3 parts", "to the log alone"}
	if got := linesAfterHeader(t, path); !slices.Equal(got, want) {
		t.Errorf("the log holds %q after its header, want %q", got, want)
	}
}

func TestLog_WritesTheLogBeforeStderr(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "kit-1.2.3.log")
	// A stderr whose reader has gone, noting what the log held as it was
	// written to, which a press killed by the write would have left.
	var heldFirst []string
	stderr := writerFunc(func([]byte) (int, error) {
		heldFirst = linesAfterHeader(t, path)
		return 0, syscall.EPIPE
	})
	log := logs.New(stderr, time.UTC)
	if err := log.Open(path, logs.AnnounceNothing, []string{"run", "publish"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })

	log.Say("press: interrupted")
	log.Say("fix: press run publish 1.2.3, run again, finishes the release")

	if want := []string{"press: interrupted", "fix: press run publish 1.2.3, run again, finishes the release"}; !slices.Equal(heldFirst, want) || !slices.Equal(linesAfterHeader(t, path), want) {
		t.Errorf("the log held %q as stderr was written to, and %q after, want %q both times", heldFirst, linesAfterHeader(t, path), want)
	}
}

// writerFunc is a function as an io.Writer.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestLog_SaysToStderrAloneUntilOpened(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	log := newLog(&stderr)

	log.Say("press: a ref comes after a version")
	log.Write("nowhere")

	if want := "press: a ref comes after a version\n"; stderr.String() != want {
		t.Errorf("stderr holds %q, want %q", stderr.String(), want)
	}
}

func TestLog_WritesInWhatItWasToldBeforeItOpened(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "kit-1.2.3.log")
	log := newLog(&stderr)
	log.Command(runner.Command{Name: "git", Args: []string{"rev-parse", "--show-toplevel"}})
	log.Exit(runner.Command{}, runner.Result{})
	log.Say("Building kit 1.2.3")

	if err := log.Open(path, logs.AnnounceNothing, []string{"run", "prepare"}); err != nil {
		t.Fatal(err)
	}
	log.Write("after")
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	log.Write("once closed")

	want := []string{"$ git rev-parse --show-toplevel", "(exit 0)", "Building kit 1.2.3", "after"}
	if got := linesAfterHeader(t, path); !slices.Equal(got, want) {
		t.Errorf("the log holds %q after its header, want %q: what came before it opened, then what came after", got, want)
	}
}

func TestLog_OpeningTheSamePathAgainIsQuiet(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "kit-1.2.3.log")
	log := newLog(&stderr)
	t.Cleanup(func() { _ = log.Close() })

	for range 2 {
		if err := log.Open(path, logs.AnnounceHeader, []string{"run", "prepare", "1.2.3"}); err != nil {
			t.Fatalf("Open(%s) error = %v", path, err)
		}
	}

	header := "== press run prepare 1.2.3, Thu Nov 26 14:03:12 2026, logged to " + path + "\n"
	if got := stderr.String(); got != header {
		t.Errorf("opening twice said %q on stderr, want the header once, %q", got, header)
	}
	if got := read(t, path); got != header {
		t.Errorf("opening twice wrote %q, want the header once, %q", got, header)
	}
}

func TestLog_WritesACommandAsAShellReadsItAndASecretOneWithoutItsWords(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "kit-1.2.3.log")
	log := newLog(&bytes.Buffer{})
	if err := log.Open(path, logs.AnnounceNothing, []string{"sign"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	sign := runner.Command{Name: "codesign", Args: []string{"--sign", "1111111111111111111111111111111111111111", "/Users/someone/it's here/kit.app"}}
	unlock := runner.Command{Name: "security", Args: []string{"unlock-keychain", "-p", "test-password"}, Secret: true}

	log.Command(sign)
	log.Output(sign, runner.Result{Stdout: "kit.app: signed\n"})
	log.Exit(sign, runner.Result{})
	log.Command(unlock)
	log.Output(unlock, runner.Result{Code: 51, Stderr: "test-password refused\n"})
	log.Exit(unlock, runner.Result{Code: 51})

	want := []string{
		`$ codesign --sign 1111111111111111111111111111111111111111 '/Users/someone/it'"'"'s here/kit.app'`,
		"kit.app: signed",
		"(exit 0)",
		"$ security … (secret)",
		"(exit 51)",
	}
	if got := linesAfterHeader(t, path); !slices.Equal(got, want) {
		t.Errorf("the log holds %q after its header, want %q", got, want)
	}
}

func TestLog_NoZoneIsUTC(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	log := logs.New(&stderr, nil)
	log.Now = func() time.Time { return started.In(time.FixedZone("CET", 3600)) }
	path := filepath.Join(t.TempDir(), "kit-1.2.3.log")

	if err := log.Open(path, logs.AnnounceHeader, []string{"sign"}); err != nil {
		t.Fatalf("Open(%s) error = %v", path, err)
	}
	t.Cleanup(func() { _ = log.Close() })

	if want := "== press sign, Thu Nov 26 14:03:12 2026, logged to " + path + "\n"; stderr.String() != want {
		t.Errorf("Open said %q, want %q", stderr.String(), want)
	}
}

func newLog(stderr *bytes.Buffer) *logs.Log {
	log := logs.New(stderr, time.UTC)
	log.Now = func() time.Time { return started }
	return log
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func linesAfterHeader(t *testing.T, path string) []string {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(read(t, path), "\n"), "\n")
	return lines[1:]
}

func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}
