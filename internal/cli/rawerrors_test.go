package cli_test

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/leeovery/press/internal/runner"
)

// rawWords are what a tool failing in these tests says: its own words, which
// press quotes after its own, never first.
const rawWords = "the tool's own words"

// release is a release run end to end: its project's prepare, then the
// release tool's tag, then each of publishes, press's arguments.
type release struct {
	name      string
	project   project
	publishes [][]string
}

// published is publishing with the process's publish workflow.
var published = [][]string{{"run", "publish", "1.2.3"}}

// releasing is r run end to end. It stops at the first run that fails, and
// is that run's code and what it said.
func releasing(t *testing.T, b *bench, r release) (code int, stderr string) {
	t.Helper()
	if code, _, stderr = b.press(t.Context(), "run", "prepare", "1.2.3"); code != 0 {
		return code, stderr
	}
	b.tagged(t)
	b.s.Process(ferryBuild(), processedOnASecondLook()...)
	for _, args := range r.publishes {
		if code, _, stderr = b.press(t.Context(), args...); code != 0 {
			return code, stderr
		}
	}
	return code, stderr
}

func TestRawErrors_EveryOutsideFailureIsSaidInPresssWords(t *testing.T) {
	t.Parallel()
	releases := []release{
		{name: "kit", project: projectNamed(t, "kit"), publishes: published},
		// tap alone reads what GitHub serves, as the workflow's doesn't.
		{name: "kit, its blocks alone", project: projectNamed(t, "kit"), publishes: [][]string{{"github-release", "1.2.3"}, {"tap", "1.2.3"}}},
		{name: "sitrep", project: projectNamed(t, "sitrep"), publishes: published},
		{name: "ferry", project: projectNamed(t, "ferry"), publishes: published},
	}
	for _, r := range releases {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			ran := commandsOfARelease(t, r)
			for i, c := range ran {
				t.Run(fmt.Sprintf("%d %s", i, c.line), func(t *testing.T) {
					t.Parallel()
					synctest.Test(t, func(t *testing.T) {
						b := newBench(t)
						r.project.on(t, b)
						failing(b, i)

						code, stderr := releasing(t, b, r)

						switch said := shown(stderr); {
						case code == 0 && readAsAnAnswer(ran, i):
						case code == 0:
							t.Errorf("with %s failing, press exited 0, as if nothing failed", c.line)
						case code != 1 || !opensWithPresssWords(said, c.argv[0]):
							t.Errorf("with %s failing, press exited %d, saying\n%s\nwant 1, and its words for what it was doing first", c.line, code, said)
						case !strings.Contains(said, rawWords) && !saidInPresssWordsAlone(c.argv):
							t.Errorf("with %s failing, press said\n%s\nwant the tool's own words after its own", c.line, said)
						}
					})
				})
			}
		})
	}
}

func TestOpensWithPresssWords(t *testing.T) {
	t.Parallel()
	tests := []struct {
		said string
		want bool
	}{
		{said: "press: codesign can't show how kit is signed: " + rawWords, want: true},
		{said: "press: the signing keychain doesn't open with APPLE_SIGNING_PASSWORD", want: true},
		{said: "press: " + rawWords},
		{said: "press: codesign: " + rawWords},
		{said: "press: exit status 70"},
		{said: "codesign can't show how kit is signed: " + rawWords},
	}
	for _, tt := range tests {
		t.Run(tt.said, func(t *testing.T) {
			t.Parallel()
			if got := opensWithPresssWords(tt.said, "codesign"); got != tt.want {
				t.Errorf("opensWithPresssWords(%q) = %v, want %v", tt.said, got, tt.want)
			}
		})
	}
}

// opensWithPresssWords reports whether said, press's failure of a run of
// tool, opens with press's words for what it was doing: not the tool's own,
// nor its name, as an error wrapped as "codesign: …" is, nor how its process
// exited, as os/exec's "exit status 70" is.
func opensWithPresssWords(said, tool string) bool {
	what, shown := strings.CutPrefix(said, "press: ")
	return shown && !slices.ContainsFunc([]string{rawWords, tool + ":", "exit status"}, func(opening string) bool {
		return strings.HasPrefix(what, opening)
	})
}

// readAsAnAnswer reports whether the i'th of ran, failing, is one press
// reads as an answer, not a failure, and so runs on. Each is the one call it
// names, not another of the same command.
func readAsAnAnswer(ran []command, i int) bool {
	argv := ran[i].argv
	switch {
	case hasPrefix(argv, "git", "worktree", "remove"):
		// removeTree's: git can't remove a worktree whose folder has gone, or
		// one it never made, so press forgets its own note and removes the
		// folder itself.
		return true
	case hasPrefix(argv, "codesign", "--verify"):
		// The check whether a part is signed as asked already, before press
		// signs it: a signature that doesn't verify is one to make. Not
		// Check's, after it.
		return slices.ContainsFunc(ran[i+1:], signs(argv[len(argv)-1]))
	}
	return false
}

// saidInPresssWordsAlone reports whether argv, failing, fails in press's
// words without the tool's: gh release view -R <repo> of the tag,
// ReleaseExists's, where any failure is no release, as the Python press had
// it; and the secret unlock-keychain, whose words neither the log nor press
// says.
func saidInPresssWordsAlone(argv []string) bool {
	return (hasPrefix(argv, "gh", "release", "view") && len(argv) == 6) || hasPrefix(argv, "security", "unlock-keychain")
}

// signs is whether a command signs path.
func signs(path string) func(command) bool {
	return func(c command) bool { return hasPrefix(c.argv, "codesign", "--force") && c.argv[len(c.argv)-1] == path }
}

// hasPrefix reports whether argv begins with words.
func hasPrefix(argv []string, words ...string) bool {
	return len(argv) >= len(words) && slices.Equal(argv[:len(words)], words)
}

// command is a command a release ran: its argv, and its line as argvs says
// it.
type command struct {
	argv []string
	line string
}

// commandsOfARelease are the commands r runs, end to end.
func commandsOfARelease(t *testing.T, r release) []command {
	t.Helper()
	var ran []command
	synctest.Test(t, func(t *testing.T) {
		b := newBench(t)
		r.project.on(t, b)
		if code, stderr := releasing(t, b, r); code != 0 {
			t.Fatalf("a release of %s = %d, saying\n%s", r.name, code, stderr)
		}
		for _, argv := range b.m.Argvs("") {
			ran = append(ran, command{argv: argv, line: b.line(argv)})
		}
	})
	return ran
}

// failing has the i'th command the Mac runs fail as no tool's answer would
// mean anything to press: exit 70, saying rawWords.
func failing(b *bench, i int) {
	var n atomic.Int64
	b.m.On(func(runner.Command) bool { return n.Add(1)-1 == int64(i) }, func(runner.Command) runner.Result {
		return runner.Result{Code: 70, Stderr: rawWords}
	})
}

// shown is what press said of its failure: its last lines, from the first
// that opens with press's name.
func shown(stderr string) string {
	lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "press: ") {
			return strings.Join(lines[i:], "\n")
		}
	}
	return stderr
}
