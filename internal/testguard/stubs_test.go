package testguard

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestStubs_StandInForEveryStubbedProgram(t *testing.T) {
	t.Parallel()
	s, err := writeStubs(filepath.Join(t.TempDir(), "bin"), filepath.Join(t.TempDir(), "runs"))
	if err != nil {
		t.Fatalf("writeStubs() error = %v", err)
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&0o100 == 0 {
			t.Errorf("stub %s mode %v, want it executable", e.Name(), info.Mode())
		}
		names = append(names, e.Name())
	}
	want := []string{
		"arch", "codesign", "curl", "ditto", "gh", "git", "go", "lipo", "openssl", "plutil",
		"ruby", "security", "sh", "spctl", "sysctl", "tar", "xattr", "xcodebuild", "xcrun", "zsh",
	}
	if !slices.Equal(names, want) {
		t.Errorf("stubs = %q, want %q", names, want)
	}
}

func TestStubs_NoteEachRunAndFail(t *testing.T) {
	t.Parallel()
	// A record in a folder whose name the stubs' script must quote.
	dir := filepath.Join(t.TempDir(), "it's a record")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := writeStubs(filepath.Join(t.TempDir(), "bin"), filepath.Join(dir, "runs"))
	if err != nil {
		t.Fatalf("writeStubs() error = %v", err)
	}
	if runs := s.runs(); runs != nil {
		t.Errorf("before any ran, runs() = %q, want none", runs)
	}

	for _, run := range [][]string{
		{"codesign", "--verify", "Example.app"},
		{"security", "unlock-keychain", "-p", "it's a password"},
		{"gh"},
	} {
		err := exec.CommandContext(t.Context(), filepath.Join(s.dir, run[0]), run[1:]...).Run()
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
			t.Errorf("stub %s: error = %v, want exit status 1", run[0], err)
		}
	}

	want := []string{
		"ran codesign --verify Example.app",
		"ran security unlock-keychain -p it's a password",
		"ran gh",
	}
	if got := s.runs(); !slices.Equal(got, want) {
		t.Errorf("runs() = %q, want %q", got, want)
	}
}
