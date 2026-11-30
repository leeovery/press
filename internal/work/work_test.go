package work_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/runner/runnertest"
	"github.com/leeovery/press/internal/work"
)

const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestNew_LaysTheFoldersOutAsThePythonPressDid(t *testing.T) {
	t.Parallel()
	f := work.New("/cache", "kit")

	want := work.Folder{
		Home: "/cache/kit", Root: "/cache/kit/work", Tree: "/cache/kit/work/tree",
		Out: "/cache/kit/work/out", Apps: "/cache/kit/work/out/apps", Embedded: "/cache/kit/work/embedded",
		Dist: "/cache/kit/work/dist", Temp: "/cache/kit/work/temp", Submit: "/cache/kit/work/submit",
		Stage: "/cache/kit/work/stage", Unpacked: "/cache/kit/work/unpacked", Derived: "/cache/kit/work/derived",
		Packages: "/cache/kit/packages", StateFile: "/cache/kit/work/state.json", Lock: "/cache/kit/lock",
	}
	if f != want {
		t.Errorf("New(/cache, kit) =\n%+v\nwant\n%+v", f, want)
	}
	if got := f.Binary(config.Target{OS: "darwin", Arch: "arm64"}, "kit"); got != "/cache/kit/work/out/darwin_arm64/kit" {
		t.Errorf("Binary(darwin/arm64, kit) = %s", got)
	}
	if got := f.Kept("1.2.3"); got != "/cache/kit/1.2.3" {
		t.Errorf("Kept(1.2.3) = %s", got)
	}
}

func TestTake_HoldsTheFolderUntilReleased(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")

	release, err := f.Take(&work.Holds{}, 4242, func(int) bool { return true }, sayNothing(t))

	if err != nil {
		t.Fatalf("Take() error = %v", err)
	}
	if got := read(t, f.Lock); got != "4242" {
		t.Errorf("the lock names %q, want 4242", got)
	}
	if matches, _ := filepath.Glob(f.Lock + ".*"); len(matches) != 0 {
		t.Errorf("Take() left %q beside the lock", matches)
	}
	release()
	if _, err := os.Stat(f.Lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after release, the lock is there: %v", err)
	}
}

func TestTake_ALiveLockHoldsTheFolder(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	write(t, f.Lock, "777")

	_, err := f.Take(&work.Holds{}, 4242, func(pid int) bool { return pid == 777 }, sayNothing(t))

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "another press run, process 777, holds "+f.Home || e.Fix != "run again once it ends" {
		t.Errorf("Take() of a held folder = %v, want another run holding it", err)
	}
	if got := read(t, f.Lock); got != "777" {
		t.Errorf("the lock names %q, want 777's still", got)
	}
}

func TestTake_ARunThatHoldsTheFolderCantTakeItAgain(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	held := &work.Holds{}
	release, err := f.Take(held, 4242, func(int) bool { return true }, sayNothing(t))
	if err != nil {
		t.Fatal(err)
	}

	_, again := f.Take(held, 4242, func(int) bool { return true }, sayNothing(t))

	e, ok := errors.AsType[*failure.Error](again)
	if !ok || e.What != "this run holds "+f.Home+" already, and a step took it again, which would free it while the run still works in it" {
		t.Errorf("Take() again in the run holding the folder = %v, want a refusal", again)
	}
	if got := read(t, f.Lock); got != "4242" {
		t.Errorf("after the refusal, the lock names %q, want the run's, 4242, still", got)
	}
	release()
	if release, err := f.Take(held, 4242, func(int) bool { return true }, sayNothing(t)); err != nil {
		t.Errorf("Take() once the run released the folder error = %v", err)
	} else {
		release()
	}
}

func TestTake_ARunKeepingNoNoteOfWhatItHoldsIsRefused(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")

	_, err := f.Take(nil, 4242, func(int) bool { return false }, sayNothing(t))

	e, ok := errors.AsType[*failure.Error](err)
	if !ok || e.What != "press can't take "+f.Home+": its run keeps no note of the work folders it holds" || e.Fix != "run press as built from cmd/press, whose runs keep one" {
		t.Errorf("Take() with no Holds = %v, want a refusal", err)
	}
	if _, err := os.Stat(f.Lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused Take() left a lock: %v", err)
	}
}

func TestAddWrite_PassesOverAFolderGoneSinceItsParentWasRead(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	gone := filepath.Join(parent, "gone")
	if err := os.Mkdir(gone, 0o555); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	if err := work.AddWrite(gone, entries[0], nil); err != nil {
		t.Errorf("AddWrite() of a folder gone since its parent was read = %v, want it passed over, the walk carrying on", err)
	}
}

func TestAddWrite_GivesAFolderItsOwnersWrite(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	locked := filepath.Join(parent, "locked")
	if err := os.Mkdir(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}

	if err := work.AddWrite(locked, entries[0], nil); err != nil {
		t.Fatalf("AddWrite() error = %v", err)
	}

	if info, err := os.Stat(locked); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("a folder of mode 0555 after AddWrite() = %v (%v), want 0755", info.Mode().Perm(), err)
	}
}

func TestClear_ATreeThatsGoneIsNothingToRemove(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	write(t, f.StateFile, "{}")

	if err := f.Clear(t.Context(), nil); err != nil {
		t.Fatalf("Clear() of a work folder with no worktree error = %v", err)
	}
}

func TestTake_ADeadHoldersLockIsTakenOver(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, held string
		alive      func(int) bool
	}{
		{name: "a process that's gone", held: "999999", alive: func(int) bool { return false }},
		{name: "nonsense", held: "nonsense", alive: func(int) bool { return true }},
		{name: "nothing", alive: func(int) bool { return true }},
		{name: "this run's process, left by an earlier run it was given the pid of", held: "4242", alive: func(int) bool { return true }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := work.New(t.TempDir(), "kit")
			write(t, f.Lock, tt.held)
			var said []string

			release, err := f.Take(&work.Holds{}, 4242, tt.alive, func(line string) { said = append(said, line) })

			if err != nil {
				t.Fatalf("Take() over a dead holder's lock error = %v", err)
			}
			defer release()
			if got := read(t, f.Lock); got != "4242" {
				t.Errorf("the lock names %q, want 4242", got)
			}
			if want := []string{"Taking over " + f.Lock + ", left by a run that's gone."}; !slices.Equal(said, want) {
				t.Errorf("Take() said %q, want %q", said, want)
			}
		})
	}
}

// pythonStates are states and the bytes the Python press's
// json.dumps(state, indent=2) wrote for each, made by python3 itself; the
// included files are the Go press's, put in a dict the same way.
func pythonStates() []struct {
	name  string
	state work.State
	bytes string
} {
	return []struct {
		name  string
		state work.State
		bytes string
	}{
		{
			name:  "a Developer ID build",
			state: work.State{Version: "1.2.3", Commit: commit, Ref: "HEAD", Head: true},
			bytes: "{\n  \"version\": \"1.2.3\",\n  \"commit\": \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\n  \"ref\": \"HEAD\",\n  \"head\": true,\n  \"notarised\": null\n}\n",
		},
		{
			name:  "a Developer ID build Apple notarised",
			state: work.State{Version: "1.2.3", Commit: commit, Ref: "v1.2.3", Notarised: "sub-1"},
			bytes: "{\n  \"version\": \"1.2.3\",\n  \"commit\": \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\n  \"ref\": \"v1.2.3\",\n  \"head\": false,\n  \"notarised\": \"sub-1\"\n}\n",
		},
		{
			name:  "an App Store build",
			state: work.State{Version: "1.2.3", BuildNumber: "2611260930", Commit: commit, Ref: "HEAD", Head: true},
			bytes: "{\n  \"version\": \"1.2.3\",\n  \"build\": \"2611260930\",\n  \"commit\": \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\n  \"ref\": \"HEAD\",\n  \"head\": true\n}\n",
		},
		{
			name: "what isn't printable ASCII, and included files",
			state: work.State{
				Version: "1.2.3", Commit: commit, Ref: "café- \U0001F600\x7f\x01\b\f\t\"\\",
				Included: map[string]string{"Config/Local.xcconfig": "ab", "Config/Über.xcconfig": "cd"},
			},
			bytes: "{\n  \"version\": \"1.2.3\",\n  \"commit\": \"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\n  \"ref\": \"caf\\u00e9-\\u2028\\ud83d\\ude00\\u007f\\u0001\\b\\f\\t\\\"\\\\\",\n  \"head\": false,\n  \"notarised\": null,\n  \"included\": {\n    \"Config/Local.xcconfig\": \"ab\",\n    \"Config/\\u00dcber.xcconfig\": \"cd\"\n  }\n}\n",
		},
	}
}

func TestState_IsWrittenAsThePythonPressWroteIt(t *testing.T) {
	t.Parallel()
	for _, tt := range pythonStates() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := work.New(t.TempDir(), "kit")
			if err := os.MkdirAll(f.Root, 0o700); err != nil {
				t.Fatal(err)
			}

			if err := f.Save(tt.state); err != nil {
				t.Fatalf("Save() error = %v", err)
			}

			if got := read(t, f.StateFile); got != tt.bytes {
				t.Errorf("state.json =\n%s\nwant\n%s", got, tt.bytes)
			}
		})
	}
}

func TestState_ReadsThePythonPresss(t *testing.T) {
	t.Parallel()
	for _, tt := range pythonStates() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := work.New(t.TempDir(), "kit")
			write(t, f.StateFile, tt.bytes)

			got, err := f.Load()

			if err != nil || !equalStates(got, tt.state) {
				t.Errorf("Load() of the Python press's bytes = %+v, %v, want %+v", got, err, tt.state)
			}
		})
	}
}

func equalStates(a, b work.State) bool {
	return a.Version == b.Version && a.Commit == b.Commit && a.Ref == b.Ref && a.Head == b.Head &&
		a.Notarised == b.Notarised && a.BuildNumber == b.BuildNumber && maps.Equal(a.Included, b.Included)
}

func TestState_NothingBuiltIsErrNothingBuilt(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")

	_, err := f.Load()

	if !errors.Is(err, work.ErrNothingBuilt) || err.Error() != "read what's built in "+f.Root+": nothing is built" {
		t.Errorf("Load() with nothing built = %v, want ErrNothingBuilt, saying the folder", err)
	}
}

func TestPruneKept_OnlyOldReleasesThatNameACommit(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	old, young := now.Add(-31*24*time.Hour), now.Add(-29*24*time.Hour)
	for name, at := range map[string]time.Time{
		"1.0.0":      old,
		"1.0.1-rc.1": old,
		"0.2":        old,
		"1.1.0":      young,
		"1.2.3":      old,
		"notes":      old,
		"work":       old,
		"packages":   old,
	} {
		keptAt(t, filepath.Join(home, name), commit+"\n", at)
	}
	keptAt(t, filepath.Join(home, "0.9.0"), "nonsense\n", old)
	noCommit := filepath.Join(home, "0.8.0")
	if err := os.Mkdir(noCommit, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(noCommit, old, old); err != nil {
		t.Fatal(err)
	}
	var said []string

	if err := work.PruneKept(home, "1.2.3", now, func(line string) { said = append(said, line) }); err != nil {
		t.Fatalf("PruneKept() error = %v", err)
	}

	want := []string{"0.8.0", "0.9.0", "1.1.0", "1.2.3", "notes", "packages", "work"}
	if got := names(t, home); !slices.Equal(got, want) {
		t.Errorf("after PruneKept(), home holds %q, want %q", got, want)
	}
	wantSaid := []string{
		"Pruned " + filepath.Join(home, "0.2") + ", kept over 30 days",
		"Pruned " + filepath.Join(home, "1.0.0") + ", kept over 30 days",
		"Pruned " + filepath.Join(home, "1.0.1-rc.1") + ", kept over 30 days",
	}
	if !slices.Equal(said, wantSaid) {
		t.Errorf("PruneKept() said %q, want %q", said, wantSaid)
	}
}

func TestDropBuilt_RemovesTheAppsAndTheWorktreeAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	for _, dir := range []string{f.Apps + "/kit.app", f.Embedded, f.Submit, f.Stage, f.Unpacked, f.Tree, f.Dist} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, f.Binary(config.Target{OS: "darwin", Arch: "arm64"}, "kit"), "binary")
	write(t, f.StateFile, "{}")
	fake := runnertest.New(t,
		runnertest.Answer{Argv: []string{"git", "worktree", "remove", "-f", "-f", f.Tree}},
	)

	if err := f.DropBuilt(t.Context(), gitrepo.New(fake, "/Users/someone/Code/kit")); err != nil {
		t.Fatalf("DropBuilt() error = %v", err)
	}

	for _, gone := range []string{f.Apps, f.Embedded, f.Submit, f.Stage, f.Unpacked, f.Tree} {
		if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("after DropBuilt(), %s is there", gone)
		}
	}
	for _, kept := range []string{f.StateFile, f.Dist, f.Binary(config.Target{OS: "darwin", Arch: "arm64"}, "kit")} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("after DropBuilt(), %s is gone: %v", kept, err)
		}
	}
}

func TestClear_RemovesTheWorktreeAndTheWorkFolder(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	write(t, f.StateFile, "{}")
	write(t, f.Lock, "1")
	fake := runnertest.New(t,
		runnertest.Answer{Argv: []string{"git", "worktree", "remove", "-f", "-f", f.Tree}, Result: runner.Result{Code: 128}},
		runnertest.Answer{Argv: []string{"git", "rev-parse", "--path-format=absolute", "--git-common-dir"}, Result: runner.Result{Stdout: filepath.Join(t.TempDir(), ".git") + "\n"}},
	)

	if err := f.Clear(t.Context(), gitrepo.New(fake, "/Users/someone/Code/kit")); err != nil {
		t.Fatalf("Clear() error = %v", err)
	}

	if _, err := os.Stat(f.Root); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after Clear(), the work folder is there")
	}
	if _, err := os.Stat(f.Lock); err != nil {
		t.Errorf("after Clear(), the lock is gone: %v", err)
	}
}

func TestClear_RemovesAWorktreeHoldingAFolderThatCantBeWritten(t *testing.T) {
	t.Parallel()
	f := work.New(t.TempDir(), "kit")
	write(t, filepath.Join(f.Tree, "secrets", "key.txt"), "made-up\n")
	if err := os.Chmod(filepath.Join(f.Tree, "secrets"), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(f.Tree, "secrets"), 0o755) })

	if err := f.Clear(t.Context(), nil); err != nil {
		t.Fatalf("Clear() of a worktree holding a folder of mode 0555 error = %v", err)
	}

	if _, err := os.Stat(f.Root); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after Clear(), the work folder is there")
	}
}

func sayNothing(t *testing.T) func(string) {
	t.Helper()
	return func(line string) { t.Errorf("said %q, want nothing", line) }
}

func keptAt(t *testing.T, dir, commit string, at time.Time) {
	t.Helper()
	write(t, filepath.Join(dir, "commit"), commit)
	if err := os.Chtimes(dir, at, at); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
