package testguard_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests run this test binary again as a child, through the guard as
// every run is, doing what the test names: the guard around the child must
// catch it, and the one around this process stays clean.
const (
	// childDoes names what TestInChild does in the child.
	childDoes = "TESTGUARD_CHILD_DOES"
	// childHome is the child's real home, which the guard moves HOME away from.
	childHome = "TESTGUARD_CHILD_HOME"
	// childElsewhere is where the child's environment puts its real config,
	// outside its home, which the guard clears the variable of.
	childElsewhere = "TESTGUARD_CHILD_ELSEWHERE"
)

// seeded are variables a child starts with that the guard must clear, each
// holding a made-up value.
var seeded = []string{
	"PRESS_CONFIG_DIR=/nonexistent/press",
	"MINT_NEW_VERSION=1.2.3",
	"MINT_VERSION_TAG=v1.2.3",
	"APPLE_SIGNING_PASSWORD=test-password",
	"GH_TOKEN=test-token",
	"GITHUB_TOKEN=test-token",
	"GIT_DIR=/nonexistent/repo.git",
	"HOMEBREW_GITHUB_API_TOKEN=test-token",
	"TMUX=/nonexistent/tmux,1,0",
	"TMUX_PANE=%1",
	"HTTPS_PROXY=http://127.0.0.1:9",
	"http_proxy=http://127.0.0.1:9",
	"ALL_PROXY=socks5://127.0.0.1:9",
}

// Where press keeps its config, an App Store Connect key, the signing
// keychain, a kept release and a log, from a home.
var (
	accountFile  = filepath.Join(".config", "press", "account.toml")
	machineFile  = filepath.Join(".config", "press", "machine.toml")
	keyFile      = filepath.Join(".appstoreconnect", "private_keys", "AuthKey_KEY1234567.p8")
	keychainFile = filepath.Join("Library", "Keychains", "signing.keychain-db")
	keptFile     = filepath.Join("Library", "Caches", "press", "kit", "1.2.3", "commit")
	logFile      = filepath.Join("Library", "Logs", "press", "kit-1.2.3.log")
)

// outsideSocket is a socket outside the temporary folder: nothing's there,
// but the guard must block the dial all the same.
const outsideSocket = "/nonexistent/press/agent.sock"

func TestGuard_EscapesFailTheRunThoughEveryTestPasses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		does string
		want string
	}{
		{does: "run-a-stub", want: "ran codesign --verify Example.app"},
		{does: "dial-off-the-mac", want: "blocked dial to 192.0.2.1:80"},
		{does: "dial-a-socket-outside-the-temporary-folder", want: "blocked dial to " + outsideSocket},
		{does: "overwrite-the-real-account", want: "the real ~/.config/press/account.toml was modified"},
		{does: "write-the-real-machine", want: "the real ~/.config/press/machine.toml was created"},
		{does: "put-a-real-key", want: "the real ~/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8 was created"},
		{does: "touch-the-real-signing-keychain", want: "the real ~/Library/Keychains/signing.keychain-db was modified"},
	}
	for _, tt := range tests {
		t.Run(tt.does, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			writeFile(t, filepath.Join(home, accountFile), "schema = 2\n")
			writeFile(t, filepath.Join(home, keychainFile), "a keychain\n")
			backdate(t, filepath.Join(home, keychainFile))

			out, err := runChild(t, tt.does, home)
			if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
				t.Errorf("child: error = %v, want exit status 1", err)
			}
			passed := slices.Contains(strings.Split(out, "\n"), "PASS")
			if !passed || !strings.Contains(out, "testguard: the tests reached past their isolation") || !strings.Contains(out, tt.want) {
				t.Errorf("child printed\n%s\nwant its test to pass, and the guard to fail the run as %q", out, tt.want)
			}
		})
	}
}

func TestGuard_EscapesWherePressConfigDirPutsTheConfig(t *testing.T) {
	t.Parallel()
	elsewhere := t.TempDir()
	writeFile(t, filepath.Join(elsewhere, "account.toml"), "schema = 2\n")

	out, err := runChild(t, "overwrite-the-account-PRESS_CONFIG_DIR-names", t.TempDir(),
		"PRESS_CONFIG_DIR="+elsewhere, childElsewhere+"="+elsewhere)
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
		t.Errorf("child: error = %v, want exit status 1", err)
	}
	want := fmt.Sprintf("the real %s/account.toml was modified", elsewhere)
	passed := slices.Contains(strings.Split(out, "\n"), "PASS")
	if !passed || !strings.Contains(out, "testguard: the tests reached past their isolation") || !strings.Contains(out, want) {
		t.Errorf("child printed\n%s\nwant its test to pass, and the guard to fail the run as %q", out, want)
	}
}

func TestGuard_WhatTheGuardLetsBePasses(t *testing.T) {
	t.Parallel()
	for _, does := range []string{"stay-in-isolation", "write-the-real-cache-and-logs-as-a-real-release-does"} {
		t.Run(does, func(t *testing.T) {
			t.Parallel()
			out, err := runChild(t, does, t.TempDir())
			if err != nil || strings.Contains(out, "testguard") {
				t.Errorf("child: error = %v, printing\n%s\nwant it to pass, with nothing from the guard", err, out)
			}
		})
	}
}

func TestGuard_TheEnvironmentIsIsolated(t *testing.T) {
	t.Parallel()
	out, err := runChild(t, "check-the-environment", t.TempDir(), append(seeded, "TESTGUARD_KEPT=kept")...)
	if err != nil {
		t.Errorf("child: error = %v, printing\n%s", err, out)
	}
}

// TestInChild does what childDoes names, when a test here runs it in a child.
func TestInChild(t *testing.T) {
	does := os.Getenv(childDoes)
	if does == "" {
		t.Skip("runs only in a child")
	}
	realHome := os.Getenv(childHome)
	switch does {
	case "run-a-stub":
		err := exec.CommandContext(t.Context(), "codesign", "--verify", "Example.app").Run()
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
			t.Errorf("codesign: error = %v, want the stub's exit status 1", err)
		}
	case "dial-off-the-mac":
		dialOff(t)
	case "dial-a-socket-outside-the-temporary-folder":
		resp, err := getOver(t, outsideSocket)
		if err == nil {
			_ = resp.Body.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "testguard: blocked dial to "+outsideSocket) {
			t.Errorf("GET / over %s: error = %v, want the dial blocked", outsideSocket, err)
		}
	case "overwrite-the-real-account":
		writeFile(t, filepath.Join(realHome, accountFile), "schema = 2\n[apple]\nteam = \"ABCDE12345\"\n")
	case "write-the-real-machine":
		writeFile(t, filepath.Join(realHome, machineFile), "schema = 2\n")
	case "put-a-real-key":
		writeFile(t, filepath.Join(realHome, keyFile), "a key\n")
	case "touch-the-real-signing-keychain":
		now := time.Now()
		if err := os.Chtimes(filepath.Join(realHome, keychainFile), now, now); err != nil {
			t.Fatal(err)
		}
	case "overwrite-the-account-PRESS_CONFIG_DIR-names":
		writeFile(t, filepath.Join(os.Getenv(childElsewhere), "account.toml"), "schema = 2\n[apple]\n")
	case "write-the-real-cache-and-logs-as-a-real-release-does":
		writeFile(t, filepath.Join(realHome, keptFile), "1111111111111111111111111111111111111111\n")
		writeFile(t, filepath.Join(realHome, logFile), "== press run prepare 1.2.3\n")
	case "stay-in-isolation":
		stayInIsolation(t)
	case "check-the-environment":
		checkEnvironment(t, realHome)
	default:
		t.Fatalf("%s=%s names nothing to do", childDoes, does)
	}
}

// dialOff dials an address off the Mac, which the guard must block.
func dialOff(t *testing.T) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://192.0.2.1/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "testguard: blocked dial to 192.0.2.1:80") {
		t.Errorf("GET http://192.0.2.1/: error = %v, want the dial blocked", err)
	}
}

// stayInIsolation does what the guard allows: it dials loopback and a unix
// socket in the temporary folder, writes a config into the home the guard
// gives it, and writes under a temporary folder.
func stayInIsolation(t *testing.T) {
	t.Helper()
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	})
	srv := httptest.NewServer(ok)
	t.Cleanup(srv.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", srv.URL, err)
	}
	_ = resp.Body.Close()
	socket := serveOnASocket(t, ok)
	resp, err = getOver(t, socket)
	if err != nil {
		t.Fatalf("GET / over %s: %v", socket, err)
	}
	_ = resp.Body.Close()
	writeFile(t, filepath.Join(os.Getenv("HOME"), accountFile), "schema = 2\n")
	writeFile(t, filepath.Join(t.TempDir(), "state.json"), "{}\n")
}

// serveOnASocket serves h on a unix socket in the temporary folder until the
// test ends, and returns the socket's path.
func serveOnASocket(t *testing.T, h http.Handler) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "tg") //nolint:usetesting // t.TempDir's path, holding the test's name, can pass the 104 bytes macOS allows a unix socket's
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "agent.sock")
	var listen net.ListenConfig
	ln, err := listen.Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return path
}

// getOver asks for / over the unix socket at path.
func getOver(t *testing.T, path string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://press/", nil)
	if err != nil {
		t.Fatal(err)
	}
	return overSocket(path).Do(req)
}

// overSocket returns a client whose every request goes to the unix socket at
// path, over a transport cloned from http.DefaultTransport, which the guard
// guards.
func overSocket(path string) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial(ctx, "unix", path)
	}
	return &http.Client{Transport: transport, Timeout: 5 * time.Second}
}

// checkEnvironment checks that the guard cleared the seeded variables, kept
// the rest, and moved HOME, XDG's base folders and PATH off the real ones. It
// names a variable that's wrong, never its value.
func checkEnvironment(t *testing.T, realHome string) {
	t.Helper()
	for _, variable := range seeded {
		name, _, _ := strings.Cut(variable, "=")
		if _, ok := os.LookupEnv(name); ok {
			t.Errorf("%s is set, want it cleared", name)
		}
	}
	if os.Getenv("TESTGUARD_KEPT") != "kept" {
		t.Error("TESTGUARD_KEPT isn't as the child started with it, want it kept")
	}

	home := os.Getenv("HOME")
	if info, err := os.Stat(home); home == realHome || err != nil || !info.IsDir() {
		t.Errorf("HOME is the real home or no folder (%v), want a throwaway one", err)
	}
	for name, want := range map[string]string{
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_STATE_HOME":  filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
	} {
		if os.Getenv(name) != want {
			t.Errorf("%s isn't in the throwaway home", name)
		}
	}

	path := os.Getenv("PATH")
	entries, err := os.ReadDir(path)
	if err != nil || strings.Contains(path, string(os.PathListSeparator)) {
		t.Fatalf("PATH isn't one folder (%v), want the stubs' alone", err)
	}
	if len(entries) == 0 || !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == "codesign" }) {
		t.Errorf("PATH holds %d programs, want the stubs, codesign's among them", len(entries))
	}
}

// runChild runs TestInChild in a child of this test binary, doing does, with
// home as its home and env added to the environment, and returns what it
// printed.
func runChild(t *testing.T, does, home string, env ...string) (string, error) {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestInChild$", "-test.timeout=1m")
	// Under the race detector, a child that exits 0 would first sleep for its
	// default atexit_sleep_ms: measured, a second a child.
	race := strings.TrimSpace(os.Getenv("GORACE") + " atexit_sleep_ms=0")
	cmd.Env = slices.Concat(os.Environ(), env, []string{"HOME=" + home, "GORACE=" + race, childDoes + "=" + does, childHome + "=" + home})
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// writeFile writes content to a file at path, creating its folders.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// backdate sets the file at path as last modified an hour ago, so a touch in
// the same tick as it was written still moves its time.
func backdate(t *testing.T, path string) {
	t.Helper()
	then := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, then, then); err != nil {
		t.Fatal(err)
	}
}
