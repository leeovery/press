package fakemac_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

func run(t *testing.T, m *fakemac.Mac, argv ...string) runner.Result {
	t.Helper()
	return m.Run(t.Context(), runner.Command{Name: argv[0], Args: argv[1:]})
}

func TestMac_AnOverrideAnswersAheadOfTheSimulation(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.On(fakemac.Argv("git", "rev-parse"), fakemac.Gives(runner.Result{Stdout: "first\n"}))
	m.On(fakemac.Argv("git", "rev-parse", "HEAD"), fakemac.Gives(runner.Result{Stdout: "last\n"}))

	head, top := run(t, m, "git", "rev-parse", "HEAD"), run(t, m, "git", "rev-parse", "--show-toplevel")
	status := run(t, m, "git", "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")

	if head.Stdout != "last\n" || top.Stdout != "first\n" || !status.OK() {
		t.Errorf("rev-parse HEAD = %q, --show-toplevel = %q, status = %+v, want the last override to match first, and the simulation for the rest", head.Stdout, top.Stdout, status)
	}
}

func TestGit_StatusListsWhatGitNeitherTracksNorIgnores(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Repo.Track("cmd/kit/main.go", "package main\n")
	m.Repo.Write("cmd/kit/notes.md", "x\n")
	m.Repo.Write("scratch/a/b.txt", "x\n")
	m.Repo.Write("Config/Local.xcconfig", "x\n")
	m.Repo.Write("café.txt", "x\n")
	m.Repo.Ignore("Config/Local.xcconfig")

	status := run(t, m, "git", "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")

	if want := "?? \"caf\\303\\251.txt\"\n?? cmd/kit/notes.md\n?? scratch/\n"; status.Stdout != want {
		t.Errorf("git status --porcelain = %q, want %q: each untracked file not ignored, a folder holding nothing tracked as itself", status.Stdout, want)
	}
}

func TestGit_StatusListsEachTrackedFileTheCheckoutChanged(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Repo.Track("CHANGELOG.md", "## 1.2.2\n")
	m.Repo.Track("VERSION", "1.2.2\n")
	m.Repo.Track("README.md", "# kit\n")
	m.Repo.Write("CHANGELOG.md", "## 1.2.3\n")
	if err := os.Remove(filepath.Join(m.Repo.Root, "VERSION")); err != nil {
		t.Fatal(err)
	}
	m.Repo.Write("notes.md", "x\n")

	status := run(t, m, "git", "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")

	if want := " M CHANGELOG.md\n D VERSION\n?? notes.md\n"; status.Stdout != want {
		t.Errorf("git status --porcelain = %q, want %q: each tracked file changed or gone, then each untracked", status.Stdout, want)
	}
}

func TestGit_StatusLeavesOutThePathsItsPathspecsExclude(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		leftOut []string
		want    string
	}{
		{name: "a file", leftOut: []string{"NEXT_RELEASE.md"}, want: " M CHANGELOG.md\n?? drafts/\n?? notes.md\n"},
		{name: "a folder, with all it holds", leftOut: []string{"drafts"}, want: " M CHANGELOG.md\n?? NEXT_RELEASE.md\n?? notes.md\n"},
		{name: "a tracked file", leftOut: []string{"CHANGELOG.md"}, want: "?? NEXT_RELEASE.md\n?? drafts/\n?? notes.md\n"},
		{name: "several", leftOut: []string{"CHANGELOG.md", "drafts", "notes.md"}, want: "?? NEXT_RELEASE.md\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Repo.Track("CHANGELOG.md", "## 1.2.2\n")
			m.Repo.Write("CHANGELOG.md", "## 1.2.3\n")
			m.Repo.Write("NEXT_RELEASE.md", "x\n")
			m.Repo.Write("notes.md", "x\n")
			m.Repo.Write("drafts/a.md", "x\n")
			argv := []string{"git", "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none", "--"}
			for _, path := range tt.leftOut {
				argv = append(argv, ":(top,literal,exclude)"+path)
			}

			status := run(t, m, argv...)

			if status.Stdout != tt.want {
				t.Errorf("git status --porcelain leaving out %q = %q, want %q: each, and all it holds, left out", tt.leftOut, status.Stdout, tt.want)
			}
		})
	}
}

func TestMac_RecordsEachCommand(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())

	run(t, m, "git", "rev-parse", "HEAD")
	run(t, m, "security", "list-keychains", "-d", "user")
	run(t, m, "git", "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none")

	want := [][]string{{"git", "rev-parse", "HEAD"}, {"git", "status", "--porcelain", "--untracked-files=normal", "--ignore-submodules=none"}}
	if got := m.Argvs("git"); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("Argvs(git) = %q, want %q", got, want)
	}
	if got := len(m.Argvs("")); got != 3 {
		t.Errorf("Argvs() holds %d commands, want 3", got)
	}
}

func TestMac_RunsNothingOnceTheContextEnded(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	ended, cancel := context.WithCancel(t.Context())
	cancel()

	res := m.Run(ended, runner.Command{Name: "git", Args: []string{"rev-parse", "HEAD"}})

	if res.Code != -1 || res.Stderr != "context canceled" || len(m.Commands()) != 1 {
		t.Errorf("Run() once ctx ended = %+v, with %d commands noted, want -1, saying ctx's error, and it noted", res, len(m.Commands()))
	}
}

func TestMac_ACommandItDoesntSimulateFailsTheTest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		argv []string
		want string
	}{
		{name: "an unknown program", argv: []string{"curl", "https://example.com"}, want: "fakemac: unexpected command curl https://example.com"},
		{name: "an unknown subcommand", argv: []string{"git", "push"}, want: "fakemac: unexpected command git push"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{TB: t}
			m := fakemac.New(rec, t.TempDir())

			res := m.Run(t.Context(), runner.Command{Name: tt.argv[0], Args: tt.argv[1:]})

			if res.OK() || !slices.Equal(rec.errors, []string{tt.want}) {
				t.Errorf("Run(%q) = %+v, failing the test with %q, want a failure and %q", tt.argv, res, rec.errors, tt.want)
			}
		})
	}
}

func TestMac_FindsProgramsButTheMissing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Missing = []string{"gh"}
	m.Found["go"] = "/opt/homebrew/bin/go"

	tests := []struct {
		name      string
		program   string
		path      string
		wantPath  string
		wantFound bool
	}{
		{name: "in /usr/bin", program: "codesign", path: "/opt/homebrew/bin:/usr/bin", wantPath: "/usr/bin/codesign", wantFound: true},
		{name: "where it's found", program: "go", path: "/opt/homebrew/bin:/usr/bin", wantPath: "/opt/homebrew/bin/go", wantFound: true},
		{name: "missing", program: "gh", path: "/opt/homebrew/bin:/usr/bin"},
		{name: "in a folder the PATH lacks", program: "go", path: "/usr/bin:/bin"},
		{name: "in /usr/bin, which the PATH lacks", program: "codesign", path: "/opt/homebrew/bin"},
		{name: "no PATH", program: "codesign"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if p, found := m.Find(tt.program, tt.path); p != tt.wantPath || found != tt.wantFound {
				t.Errorf("Find(%s, %q) = %q, %v, want %q, %v", tt.program, tt.path, p, found, tt.wantPath, tt.wantFound)
			}
		})
	}
}

func TestGit_AWorktreeHoldsTheCommitsFiles(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Repo.Track(".press.toml", "name = \"kit\"\n")
	m.Repo.Track("cmd/kit/main.go", "package main\n")
	tree := filepath.Join(m.Home, "tree")

	added := run(t, m, "git", "worktree", "add", "--quiet", "--detach", tree, fakemac.Commit)
	again := run(t, m, "git", "worktree", "add", "--quiet", "--detach", tree, fakemac.Commit)

	if !added.OK() || again.OK() {
		t.Fatalf("worktree add = %+v, then %+v, want it made once", added, again)
	}
	if got := read(t, filepath.Join(tree, "cmd/kit/main.go")); got != "package main\n" {
		t.Errorf("the worktree's main.go = %q", got)
	}
	run(t, m, "git", "worktree", "remove", "-f", "-f", tree)
	if _, err := os.Stat(tree); err == nil {
		t.Error("after worktree remove, the worktree is there")
	}
}

func TestGit_AnswersFromTheRepository(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Repo.Track(".press.toml", "name = \"kit\"\n")
	m.Repo.Track("cmd/kit/main.go", "package main\n")
	m.Repo.Track("Résumé/café.txt", "crème\n")
	m.Repo.Write("Config/Local.xcconfig", "TEAM = x\n")
	m.Repo.Ignore("Config/Local.xcconfig")
	m.Repo.Tags["v1.2.3"] = fakemac.Commit
	child := m.Repo.Child(fakemac.Commit, strings.Repeat("b", 40), map[string]string{
		".press.toml": "name = \"kit\"\n", "cmd/kit/main.go": "package main // changed\n", "VERSION": "1.2.4\n", "docs/notes.md": "new\n",
	})
	unrelated := m.Repo.Child(strings.Repeat("e", 40), strings.Repeat("d", 40), nil)
	unknown := strings.Repeat("f", 40)
	tests := []struct {
		argv       []string
		wantCode   int
		wantStdout string
	}{
		{argv: []string{"rev-parse", "-q", "--verify", "v1.2.3^{commit}"}, wantStdout: fakemac.Commit + "\n"},
		{argv: []string{"rev-parse", "-q", "--verify", "v9.9.9^{commit}"}, wantCode: 1},
		{argv: []string{"remote", "get-url", "origin"}, wantStdout: "git@github.com:example/example.git\n"},
		{argv: []string{"rev-parse", "-q", "--verify", "refs/tags/v1.2.3"}, wantStdout: fakemac.Commit + "\n"},
		{argv: []string{"show", "v1.2.3:.press.toml"}, wantStdout: "name = \"kit\"\n"},
		{argv: []string{"show", "HEAD:.mint.toml"}, wantCode: 128},
		{argv: []string{"show", "HEAD:Résumé/café.txt"}, wantStdout: "crème\n"},
		{argv: []string{"rev-parse", "-q", "--verify", fakemac.Commit + ":.press.toml"}, wantStdout: strings.Repeat("1", 40) + "\n"},
		{argv: []string{"rev-parse", "-q", "--verify", fakemac.Commit + ":cmd"}, wantStdout: strings.Repeat("2", 40) + "\n"},
		{argv: []string{"rev-parse", "-q", "--verify", fakemac.Commit + ":.mint.toml"}, wantCode: 1},
		{argv: []string{"rev-parse", "-q", "--verify", "v9.9.9:.press.toml"}, wantCode: 1},
		{argv: []string{"ls-tree", "HEAD", "--", "Résumé/café.txt"}, wantStdout: "100644 blob " + strings.Repeat("1", 40) + "\t\"R\\303\\251sum\\303\\251/caf\\303\\251.txt\"\n"},
		{argv: []string{"ls-files", "--error-unmatch", "--", ".press.toml"}, wantStdout: ".press.toml\n"},
		{argv: []string{"ls-files", "--error-unmatch", "--", "cmd"}, wantStdout: "cmd/kit/main.go\n"},
		{argv: []string{"ls-files", "--error-unmatch", "--", "cm"}, wantCode: 1},
		{argv: []string{"ls-files", "--error-unmatch", "--", "cmd/"}, wantStdout: "cmd/kit/main.go\n"},
		{argv: []string{"ls-files", "--error-unmatch", "--", ".press.toml/"}, wantCode: 1},
		{argv: []string{"ls-files", "--error-unmatch", "--", "Config/Local.xcconfig"}, wantCode: 1},
		{argv: []string{"ls-tree", child, "--", "docs"}, wantStdout: "040000 tree " + strings.Repeat("2", 40) + "\tdocs\n"},
		{argv: []string{"ls-tree", child, "--", "VERSION"}, wantStdout: "100644 blob " + strings.Repeat("1", 40) + "\tVERSION\n"},
		{argv: []string{"ls-tree", "HEAD", "--", "VERSION"}},
		{argv: []string{"ls-tree", child, "--", "cmd/"}, wantStdout: "040000 tree " + strings.Repeat("2", 40) + "\tcmd/kit\n"},
		{argv: []string{"ls-tree", child, "--", "cmd/kit/"}, wantStdout: "100644 blob " + strings.Repeat("1", 40) + "\tcmd/kit/main.go\n"},
		{argv: []string{"ls-tree", child, "--", "VERSION/"}},
		{argv: []string{"merge-base", "--is-ancestor", fakemac.Commit, child}},
		{argv: []string{"merge-base", "--is-ancestor", child, child}},
		{argv: []string{"merge-base", "--is-ancestor", child, fakemac.Commit}, wantCode: 1},
		{argv: []string{"merge-base", "--is-ancestor", unrelated, child}, wantCode: 1},
		{argv: []string{"merge-base", "--is-ancestor", unknown, child}, wantCode: 128},
		{argv: []string{"diff", "--name-only", fakemac.Commit, child, "--", "."}, wantStdout: "\"R\\303\\251sum\\303\\251/caf\\303\\251.txt\"\nVERSION\ncmd/kit/main.go\ndocs/notes.md\n"},
		{argv: []string{"diff", "--name-only", fakemac.Commit, child, "--", ".", ":(top,exclude)VERSION", ":(top,exclude)docs", ":(top,exclude)Résumé"}, wantStdout: "cmd/kit/main.go\n"},
		{argv: []string{"diff", "--name-only", fakemac.Commit, child, "--", "cmd"}, wantStdout: "cmd/kit/main.go\n"},
		{argv: []string{"diff", "--name-only", fakemac.Commit, fakemac.Commit, "--", "."}},
		{argv: []string{"diff", "--name-only", "-z", "--ignore-submodules=none", fakemac.Commit, child, "--", "."}, wantStdout: "Résumé/café.txt\x00VERSION\x00cmd/kit/main.go\x00docs/notes.md\x00"},
		{argv: []string{"diff", "--name-only", "-z", "--ignore-submodules=none", fakemac.Commit, child, "--", ".", ":(top,literal,exclude)VERSION", ":(top,literal,exclude)docs"}, wantStdout: "Résumé/café.txt\x00cmd/kit/main.go\x00"},
		{argv: []string{"diff", "--name-only", fakemac.Commit, child, "--", "Résumé"}, wantStdout: "\"R\\303\\251sum\\303\\251/caf\\303\\251.txt\"\n"},
		{argv: []string{"check-ignore", "-q", "--", "Config/Local.xcconfig"}},
		{argv: []string{"check-ignore", "-q", "--", ".press.toml"}, wantCode: 1},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.argv, " "), func(t *testing.T) {
			t.Parallel()
			res := run(t, m, append([]string{"git"}, tt.argv...)...)
			if res.Code != tt.wantCode || res.Stdout != tt.wantStdout {
				t.Errorf("git %s = %d, %q, want %d, %q", strings.Join(tt.argv, " "), res.Code, res.Stdout, tt.wantCode, tt.wantStdout)
			}
		})
	}
}

func TestSecurity_TheSigningKeychain(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	k := m.Keychain.Path
	tests := []struct {
		name       string
		argv       []string
		wantCode   int
		wantStdout string
	}{
		{name: "unlocked", argv: []string{"unlock-keychain", "-p", fakemac.Password, k}},
		{name: "the search list", argv: []string{"list-keychains", "-d", "user"}, wantStdout: "    \"" + k + "\"\n    \"" + filepath.Join(filepath.Dir(k), "login.keychain-db") + "\"\n"},
		{
			name: "its identities",
			argv: []string{"find-identity", "-v", "-p", "codesigning", k},
			wantStdout: "  1) " + fakemac.DeveloperIDSHA1 + " \"" + fakemac.DeveloperIDName + "\"\n" +
				"  2) " + fakemac.DevelopmentSHA1 + " \"" + fakemac.DevelopmentName + "\"\n" +
				"     2 valid identities found\n",
		},
		{name: "another keychain's", argv: []string{"find-identity", "-v", "-p", "codesigning", "/Library/Keychains/System.keychain"}, wantStdout: "     0 valid identities found\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res := run(t, m, append([]string{"security"}, tt.argv...)...)
			if res.Code != tt.wantCode || res.Stdout != tt.wantStdout {
				t.Errorf("security %s = %d, %q, want %d, %q", tt.argv[0], res.Code, res.Stdout, tt.wantCode, tt.wantStdout)
			}
		})
	}
}

func TestSecurity_AWrongPasswordFailsOnlyWhileTheKeychainIsLocked(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	unlock := func(password string) runner.Result {
		return run(t, m, "security", "unlock-keychain", "-p", password, m.Keychain.Path)
	}

	locked := unlock("nope")
	opened := unlock(fakemac.Password)
	again := unlock("nope")

	if locked.Code != 51 || !opened.OK() || !again.OK() {
		t.Errorf("security unlock-keychain with a wrong password = %+v, the right one = %+v, then a wrong one = %+v, want 51, then 0 twice: an unlocked keychain takes any", locked, opened, again)
	}
}

func TestSecurity_UnlockReadsThePasswordFromStdinWithNoneGiven(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		input    string
		wantCode int
	}{
		{name: "the right one, a line", input: fakemac.Password + "\n"},
		{name: "the right one, no newline", input: fakemac.Password},
		{name: "a wrong one", input: "nope\n", wantCode: 51},
		{name: "none", wantCode: 51},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())

			res := m.Run(t.Context(), runner.Command{Name: "security", Args: []string{"unlock-keychain", m.Keychain.Path}, Input: tt.input})

			if res.Code != tt.wantCode {
				t.Errorf("security unlock-keychain, %s on stdin = %+v, want %d, as security, with no terminal, reads it there", tt.name, res, tt.wantCode)
			}
		})
	}
}

func TestSecurity_ACertificateNamesItsTeam(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())

	res := run(t, m, "security", "find-certificate", "-a", "-Z", "-p", "-c", fakemac.DevelopmentName, m.Keychain.Path)

	if !res.OK() || !strings.Contains(res.Stdout, "SHA-1 hash: "+fakemac.DevelopmentSHA1+"\n-----BEGIN CERTIFICATE-----\n") {
		t.Errorf("find-certificate = %+v, want the identity's SHA-1, then its certificate", res)
	}
}

func TestZsh_ReadsTheVariableTheFileSets(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	file := filepath.Join(m.Home, ".secrets.zsh")
	write(t, file, "export OTHER=x\nexport APPLE_SIGNING_PASSWORD='file pw'\n")
	tests := []struct {
		name, script string
		wantCode     int
		wantStdout   string
	}{
		{name: "set", script: "source " + file + " && print -rn -- \"${APPLE_SIGNING_PASSWORD-}\"", wantStdout: "file pw"},
		{name: "unset", script: "source " + file + " && print -rn -- \"${P12_PASSWORD-}\""},
		{name: "no file", script: "source /nowhere && print -rn -- \"${APPLE_SIGNING_PASSWORD-}\"", wantCode: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			res := run(t, m, "zsh", "-fc", tt.script)
			if res.Code != tt.wantCode || res.Stdout != tt.wantStdout {
				t.Errorf("zsh -fc %q = %d, %q, want %d, %q", tt.script, res.Code, res.Stdout, tt.wantCode, tt.wantStdout)
			}
		})
	}
}

func TestPlutil_ReadsAJSONPlist(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	plist := filepath.Join(m.Home, "Info.plist")
	if err := fakemac.WritePlist(plist, map[string]any{"CFBundleIdentifier": "com.example.kit", "LSUIElement": true}); err != nil {
		t.Fatal(err)
	}

	id := run(t, m, "plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", plist)
	ui := run(t, m, "plutil", "-extract", "LSUIElement", "raw", "-o", "-", plist)
	none := run(t, m, "plutil", "-extract", "CFBundleVersion", "raw", "-o", "-", plist)

	if id.Stdout != "com.example.kit\n" || ui.Stdout != "true\n" || none.OK() {
		t.Errorf("plutil gave %q, %q, %+v", id.Stdout, ui.Stdout, none)
	}
}

// plist is a property list's XML as plutil writes it, around body.
func plist(body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
` + body + "</plist>\n"
}

// deepData is the plist body /usr/bin/plutil wrote of data ten arrays
// deep: its lines no deeper than 8 tabs, 12 columns wide.
func deepData() string {
	var b strings.Builder
	for depth := range 10 {
		b.WriteString(strings.Repeat("\t", depth) + "<array>\n")
	}
	b.WriteString(strings.Repeat("\t", 10) + "<data>\n")
	for _, line := range []string{"QUJDREVGR0hJ", "SktMTU5PUFFS", "U1RVVldYWVph", "YmNkZWZnaGlq", "a2xtbm9wcXJz", "dHV2d3h5ejAx", "MjM0NTY3ODk="} {
		b.WriteString(strings.Repeat("\t", 8) + line + "\n")
	}
	b.WriteString(strings.Repeat("\t", 10) + "</data>\n")
	for depth := 9; depth >= 0; depth-- {
		b.WriteString(strings.Repeat("\t", depth) + "</array>\n")
	}
	return b.String()
}

func convertPlist(t *testing.T, m *fakemac.Mac, input string) runner.Result {
	t.Helper()
	return m.Run(t.Context(), runner.Command{Name: "plutil", Args: []string{"-convert", "xml1", "-o", "-", "-"}, Input: input})
}

// The canonical XML each test wants is what /usr/bin/plutil -convert xml1
// wrote of its input on macOS 26.
func TestPlutil_ConvertsAPlistToItsCanonicalXML(t *testing.T) {
	t.Parallel()
	entitlements := plist(`<dict>
	<key>com.apple.security.app-sandbox</key>
	<true/>
	<key>com.apple.security.application-groups</key>
	<array>
		<string>ABCDE12345.com.example.kit &amp; "more"</string>
	</array>
	<key>com.apple.security.cs.allow-jit</key>
	<false/>
	<key>com.example.level</key>
	<integer>7</integer>
	<key>com.example.none</key>
	<dict/>
	<key>com.example.ratio</key>
	<real>1</real>
</dict>
`)
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "canonical", input: entitlements, want: entitlements},
		{
			name: "another layout, keys in another order, an integer and a real written otherwise",
			input: "<plist version=\"1.0\"><dict><key>com.example.none</key><dict></dict>" +
				"<key>com.apple.security.cs.allow-jit</key><false/>\n  <key>com.apple.security.app-sandbox</key>  <true/>" +
				"<key>com.example.level</key><integer>007</integer><key>com.example.ratio</key><real>1.0</real>" +
				"<key>com.apple.security.application-groups</key><array><string>ABCDE12345.com.example.kit &amp; \"more\"</string></array></dict></plist>",
			want: entitlements,
		},
		{
			name:  "JSON, a number with a point a real",
			input: `{"com.example.none": {}, "com.example.level": 7, "com.example.ratio": 1.0, "com.apple.security.cs.allow-jit": false, "com.apple.security.app-sandbox": true, "com.apple.security.application-groups": ["ABCDE12345.com.example.kit & \"more\""]}`,
			want:  entitlements,
		},
		{
			name:  "no plist element, a key given twice",
			input: "<dict><key>a</key><true/><key>a</key><false/></dict>",
			want:  plist("<dict>\n\t<key>a</key>\n\t<false/>\n</dict>\n"),
		},
		{
			name:  "integers and reals",
			input: "<array><integer>+7</integer><integer>-0x1F</integer><integer>010</integer><real>0.1</real><real>1e20</real><real>1e-7</real><real>123456789.123</real></array>",
			want: plist("<array>\n\t<integer>7</integer>\n\t<integer>-31</integer>\n\t<integer>10</integer>\n" +
				"\t<real>0.10000000000000001</real>\n\t<real>1e+20</real>\n\t<real>9.9999999999999995e-08</real>\n\t<real>123456789.123</real>\n</array>\n"),
		},
		{
			name:  "zero, infinity, and space before a number",
			input: "<array><real>0</real><real>-0</real><real>inf</real><real>-infinity</real><real>1e400</real><real> 2.5</real><integer>\n 2</integer></array>",
			want: plist("<array>\n\t<real>0.0</real>\n\t<real>0.0</real>\n\t<real>+infinity</real>\n\t<real>-infinity</real>\n" +
				"\t<real>+infinity</real>\n\t<real>2.5</real>\n\t<integer>2</integer>\n</array>\n"),
		},
		{
			name:  "integers at the ends of their range",
			input: "<array><integer>18446744073709551615</integer><integer>0xFFFFFFFFFFFFFFFF</integer><integer>-9223372036854775808</integer><integer>-0</integer></array>",
			want: plist("<array>\n\t<integer>18446744073709551615</integer>\n\t<integer>18446744073709551615</integer>\n" +
				"\t<integer>-9223372036854775808</integer>\n\t<integer>0</integer>\n</array>\n"),
		},
		{
			name:  "JSON zero, and a name given twice",
			input: `{"a": 0.0, "b": -0.0, "c": 0, "d": 1, "d": 2}`,
			want:  plist("<dict>\n\t<key>a</key>\n\t<real>0.0</real>\n\t<key>b</key>\n\t<real>0.0</real>\n\t<key>c</key>\n\t<integer>0</integer>\n\t<key>d</key>\n\t<integer>2</integer>\n</dict>\n"),
		},
		{
			name:  "base64 that isn't all base64, and no data",
			input: "<array><data>!!!notbase64</data><data>aGVsbG8</data><data></data></array>",
			want:  plist("<array>\n\t<data>\n\tnotbase6\n\t</data>\n\t<data>\n\taGVs\n\t</data>\n\t<data>\n\t</data>\n</array>\n"),
		},
		{
			name:  "data deeper than 8",
			input: strings.Repeat("<array>", 10) + "<data>QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVphYmNkZWZnaGlqa2xtbm9wcXJzdHV2d3h5ejAxMjM0NTY3ODk=</data>" + strings.Repeat("</array>", 10),
			want:  plist(deepData()),
		},
		{
			name:  "data split over lines",
			input: "<dict><key>a</key><data>\n  aGVs\n  bG8=\n</data></dict>",
			want:  plist("<dict>\n\t<key>a</key>\n\t<data>\n\taGVsbG8=\n\t</data>\n</dict>\n"),
		},
		{
			name:  "data too long for a line, at each depth",
			input: "<dict><key>a</key><array><data>QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVphYmNkZWZnaGlqa2xtbm9wcXJzdHV2d3h5ejAxMjM0NTY3ODk=</data></array></dict>",
			want: plist("<dict>\n\t<key>a</key>\n\t<array>\n\t\t<data>\n" +
				"\t\tQUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVphYmNkZWZnaGlqa2xtbm9wcXJz\n\t\tdHV2d3h5ejAxMjM0NTY3ODk=\n\t\t</data>\n\t</array>\n</dict>\n"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())

			res := convertPlist(t, m, tt.input)

			if !res.OK() || res.Stdout != tt.want {
				t.Errorf("plutil -convert xml1 = %+v, want\n%s", res, tt.want)
			}
		})
	}
}

// Each input here is one /usr/bin/plutil -convert xml1 refused, exiting 1,
// on macOS 26.
func TestPlutil_RefusesWhatPlutilRefuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
	}{
		{name: "no </plist>", input: `<plist version="1.0"><dict><key>a</key><true/></dict>`},
		{name: "a key with no value", input: `<plist version="1.0"><dict><key>a</key></dict></plist>`},
		{name: "an unknown element", input: `<plist version="1.0"><dict><key>a</key><bogus/></dict></plist>`},
		{name: "text after the value", input: `<plist version="1.0"><dict/>trailing</plist>`},
		{name: "a second value", input: `<plist version="1.0"><dict/><dict/></plist>`},
		{name: "an integer that isn't one", input: `<plist version="1.0"><dict><key>a</key><integer>abc</integer></dict></plist>`},
		{name: "an integer with space", input: `<plist version="1.0"><dict><key>a</key><integer> 2 </integer></dict></plist>`},
		{name: "an empty integer", input: `<plist version="1.0"><array><integer></integer></array></plist>`},
		{name: "a value where a key goes", input: `<plist version="1.0"><dict><key>a</key><string>x</string><string>y</string></dict></plist>`},
		{name: "a true with text", input: `<plist version="1.0"><dict><key>a</key><true>x</true></dict></plist>`},
		{name: "a dict not closed", input: `<plist version="1.0"><dict><key>a</key><true/></plist>`},
		{name: "space after an integer", input: `<plist version="1.0"><array><integer>2 </integer></array></plist>`},
		{name: "space after a real", input: `<plist version="1.0"><array><real>2.5 </real></array></plist>`},
		{name: "an integer past 2^64-1", input: `<plist version="1.0"><array><integer>18446744073709551616</integer></array></plist>`},
		{name: "an integer below -2^63", input: `<plist version="1.0"><array><integer>-9223372036854775809</integer></array></plist>`},
		{name: "a sign after 0x", input: `<plist version="1.0"><array><integer>0x-1</integer></array></plist>`},
		{name: "data that closes itself", input: `<plist version="1.0"><array><data/></array></plist>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())

			res := convertPlist(t, m, tt.input)

			if res.Code != 1 || !strings.HasPrefix(res.Stderr, "<stdin>: Property List error: ") {
				t.Errorf("plutil -convert xml1 of %s = %+v, want a refusal", tt.name, res)
			}
		})
	}
}

func TestPlutil_ConvertsPlistsThatDifferToXMLThatDiffers(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())

	sandboxed := convertPlist(t, m, "<dict><key>com.apple.security.app-sandbox</key><true/></dict>")
	unsandboxed := convertPlist(t, m, "<dict><key>com.apple.security.app-sandbox</key><false/></dict>")

	if !sandboxed.OK() || !unsandboxed.OK() || sandboxed.Stdout == unsandboxed.Stdout {
		t.Errorf("plutil -convert xml1 of two plists that differ = %+v and %+v, want XML that differs", sandboxed, unsandboxed)
	}
}

func TestDitto_ACopyKeepsEachMode(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	src, dst := filepath.Join(m.Home, "src"), filepath.Join(m.Home, "dst")
	write(t, filepath.Join(src, "keys", "key.txt"), "made-up\n")
	modes := map[string]os.FileMode{".": 0o750, "keys": 0o700, filepath.Join("keys", "key.txt"): 0o600}
	for path, mode := range modes {
		if err := os.Chmod(filepath.Join(src, path), mode); err != nil {
			t.Fatal(err)
		}
	}

	if res := run(t, m, "ditto", src, dst); !res.OK() {
		t.Fatalf("ditto = %+v", res)
	}

	for path, mode := range modes {
		info, err := os.Stat(filepath.Join(dst, path))
		if err != nil || info.Mode().Perm() != mode {
			t.Errorf("the copy's %s = %v, %v, want mode %v", path, info, err, mode)
		}
	}
}

func TestArchives_UnpackWhatWasPacked(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		pack   func(stage, archive string) []string
		unpack func(archive, into string) []string
	}{
		{
			name: "tar",
			pack: func(stage, archive string) []string {
				return []string{"tar", "--create", "--gzip", "--file", archive, "--directory", stage, "kit", "kit.app"}
			},
			unpack: func(archive, into string) []string { return []string{"tar", "-xzf", archive, "-C", into} },
		},
		{
			name:   "ditto",
			pack:   func(stage, archive string) []string { return []string{"ditto", "-c", "-k", "--norsrc", stage, archive} },
			unpack: func(archive, into string) []string { return []string{"ditto", "-x", "-k", archive, into} },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			stage, into, archive := filepath.Join(m.Home, "stage"), filepath.Join(m.Home, "into"), filepath.Join(m.Home, "kit.tar.gz")
			write(t, filepath.Join(stage, "kit"), "binary")
			write(t, filepath.Join(stage, "kit.app", "Contents", "Info.plist"), "{}")
			if err := os.Mkdir(into, 0o755); err != nil {
				t.Fatal(err)
			}

			packed, unpacked := run(t, m, tt.pack(stage, archive)...), run(t, m, tt.unpack(archive, into)...)

			if !packed.OK() || !unpacked.OK() {
				t.Fatalf("packed %+v, unpacked %+v", packed, unpacked)
			}
			if read(t, filepath.Join(into, "kit")) != "binary" || read(t, filepath.Join(into, "kit.app", "Contents", "Info.plist")) != "{}" {
				t.Error("what was unpacked isn't what was packed")
			}
		})
	}
}

func TestDitto_KeepParentPacksTheFolderItself(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app, archive, into := filepath.Join(m.Home, "out", "kit.app"), filepath.Join(m.Home, "kit.zip"), filepath.Join(m.Home, "into")
	write(t, filepath.Join(app, "Contents", "Info.plist"), "{}")

	run(t, m, "ditto", "-c", "-k", "--keepParent", app, archive)
	run(t, m, "ditto", "-x", "-k", archive, into)

	if read(t, filepath.Join(into, "kit.app", "Contents", "Info.plist")) != "{}" {
		t.Error("ditto --keepParent didn't pack kit.app itself")
	}
}

func TestCodesign_ReadsTheSignatureACopyCarries(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app, copied := filepath.Join(m.Home, "kit.app"), filepath.Join(m.Home, "copy", "kit.app")
	write(t, filepath.Join(app, "Contents", "Info.plist"), "{}")
	sig := fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Runtime: true, Timestamp: true, Entitlements: "<dict/>"}
	if err := fakemac.Sign(app, sig); err != nil {
		t.Fatal(err)
	}

	run(t, m, "ditto", app, copied)
	verified := run(t, m, "codesign", "--verify", "--strict", "--deep", copied)
	shown := run(t, m, "codesign", "-dvv", copied)
	entitled := run(t, m, "codesign", "-d", "--entitlements", "-", "--xml", copied)

	if !verified.OK() || !strings.Contains(shown.Stderr, "Identifier=com.example.kit\n") || !strings.Contains(shown.Stderr, "flags=0x10000(runtime)") ||
		!strings.Contains(shown.Stderr, "Timestamp=") || !strings.Contains(shown.Stderr, "TeamIdentifier=ABCDE12345") || entitled.Stdout != "<dict/>" {
		t.Errorf("codesign on a copy: verify %+v, -dvv %q, entitlements %q", verified, shown.Stderr, entitled.Stdout)
	}
}

func TestCodesign_VerifyFailsOnceWhatsSealedChanges(t *testing.T) {
	t.Parallel()
	sig := fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team, Runtime: true}
	tests := []struct {
		name string
		// change changes the app at app, signed, and the binary at cli in
		// it, signed before it.
		change     func(t *testing.T, app, cli string)
		deep       bool
		wantStderr func(app, cli string) string
	}{
		{name: "nothing", change: func(*testing.T, string, string) {}, deep: true},
		{
			name: "a file changed",
			change: func(t *testing.T, app, _ string) {
				t.Helper()
				write(t, filepath.Join(app, "Contents", "Info.plist"), `{"changed": true}`)
			},
			wantStderr: func(app, _ string) string { return app + ": a sealed resource is missing or invalid" },
		},
		{
			name: "a file added",
			change: func(t *testing.T, app, _ string) {
				t.Helper()
				write(t, filepath.Join(app, "Contents", "Resources", "extra"), "x")
			},
			wantStderr: func(app, _ string) string { return app + ": a sealed resource is missing or invalid" },
		},
		{
			name: "a file's mode changed",
			change: func(t *testing.T, app, _ string) {
				t.Helper()
				chmod(t, filepath.Join(app, "Contents", "Info.plist"), 0o600)
			},
			wantStderr: func(app, _ string) string { return app + ": a sealed resource is missing or invalid" },
		},
		{
			name: "a nested binary signed again",
			change: func(t *testing.T, _, cli string) {
				t.Helper()
				if err := fakemac.Sign(cli, fakemac.Signature{Identifier: "com.example.other", Authority: fakemac.DeveloperIDName, Team: fakemac.Team}); err != nil {
					t.Fatal(err)
				}
			},
			wantStderr: func(app, _ string) string { return app + ": nested code is modified or invalid" },
		},
		{
			name: "a nested binary signed again alike",
			change: func(t *testing.T, _, cli string) {
				t.Helper()
				if err := fakemac.Sign(cli, sig); err != nil {
					t.Fatal(err)
				}
			},
			wantStderr: func(app, _ string) string { return app + ": nested code is modified or invalid" },
		},
		{
			name: "a nested binary built again",
			change: func(t *testing.T, _, cli string) {
				t.Helper()
				changeBuild(t, cli)
			},
			wantStderr: func(app, _ string) string { return app + ": nested code is modified or invalid" },
		},
		{
			name: "the app sealed over a nested binary changed since it was signed, verified deep",
			change: func(t *testing.T, app, cli string) {
				t.Helper()
				changeBuild(t, cli)
				if err := fakemac.Seal(app, sig); err != nil {
					t.Fatal(err)
				}
			},
			deep: true,
			wantStderr: func(app, cli string) string {
				return app + ": nested code is modified or invalid\nIn subcomponent: " + cli
			},
		},
		{
			name: "the app sealed over a nested binary changed since it was signed, verified shallow",
			change: func(t *testing.T, app, cli string) {
				t.Helper()
				changeBuild(t, cli)
				if err := fakemac.Seal(app, sig); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "kit.app")
			cli := filepath.Join(app, "Contents", "MacOS", "kit-cli")
			write(t, filepath.Join(app, "Contents", "Info.plist"), "{}")
			if err := fakemac.WriteBuilt(cli, fakemac.Built{Archs: []string{"arm64"}, Version: "kit 1.2.3"}); err != nil {
				t.Fatal(err)
			}
			if err := fakemac.Sign(cli, sig); err != nil {
				t.Fatal(err)
			}
			if err := fakemac.Sign(app, sig); err != nil {
				t.Fatal(err)
			}
			tt.change(t, app, cli)
			argv := []string{"codesign", "--verify", "--strict"}
			if tt.deep {
				argv = append(argv, "--deep")
			}

			res := run(t, m, append(argv, app)...)

			want := ""
			if tt.wantStderr != nil {
				want = tt.wantStderr(app, cli)
			}
			if res.OK() != (want == "") || res.Stderr != want {
				t.Errorf("%s = %+v, want stderr %q", strings.Join(argv, " "), res, want)
			}
		})
	}
}

func TestSign_RefusesABundleHoldingCodeCodesignWould(t *testing.T) {
	t.Parallel()
	sig := fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team}
	tests := []struct {
		name string
		// arrange leaves the helper, its main executable unsigned beside it,
		// as the app is to be signed over it.
		arrange func(t *testing.T, helper string)
		why     string
	}{
		{name: "an unsigned helper", arrange: func(*testing.T, string) {}, why: "code object is not signed at all"},
		{
			name: "a helper changed since it was signed",
			arrange: func(t *testing.T, helper string) {
				t.Helper()
				if err := fakemac.Sign(helper, sig); err != nil {
					t.Fatal(err)
				}
				changeBuild(t, helper)
			},
			why: "nested code is modified or invalid",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			app := filepath.Join(m.Home, "kit.app")
			helper := filepath.Join(app, "Contents", "Helpers", "kit-helper")
			write(t, filepath.Join(app, "Contents", "Info.plist"), "{}")
			for _, bin := range []string{filepath.Join(app, "Contents", "MacOS", "kit"), helper} {
				if err := fakemac.WriteBuilt(bin, fakemac.Built{Archs: []string{"arm64"}}); err != nil {
					t.Fatal(err)
				}
			}
			tt.arrange(t, helper)

			err := fakemac.Sign(app, sig)

			if want := app + ": " + tt.why + "\nIn subcomponent: " + helper; err == nil || err.Error() != want {
				t.Errorf("Sign() of an app holding %s = %v, want %q", tt.name, err, want)
			}
		})
	}
}

func TestSign_ABundlesSignatureCoversItsMainExecutable(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "kit.app")
	write(t, filepath.Join(app, "Contents", "Info.plist"), "{}")
	if err := fakemac.WriteBuilt(filepath.Join(app, "Contents", "MacOS", "kit"), fakemac.Built{Archs: []string{"arm64"}}); err != nil {
		t.Fatal(err)
	}

	err := fakemac.Sign(app, fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team})

	if verified := run(t, m, "codesign", "--verify", "--strict", "--deep", app); err != nil || !verified.OK() {
		t.Errorf("Sign() of an app whose main executable is unsigned = %v, then verified deep %+v, want it signed and verified", err, verified)
	}
}

func TestCodesign_VerifyDeepFailsOnUnsignedCode(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	app := filepath.Join(m.Home, "kit.app")
	helper := filepath.Join(app, "Contents", "Helpers", "kit-helper")
	write(t, filepath.Join(app, "Contents", "Info.plist"), `{"CFBundleExecutable": "kit-main"}`)
	for _, bin := range []string{filepath.Join(app, "Contents", "MacOS", "kit-main"), helper} {
		if err := fakemac.WriteBuilt(bin, fakemac.Built{Archs: []string{"arm64"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := fakemac.Seal(app, fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team}); err != nil {
		t.Fatal(err)
	}

	shallow := run(t, m, "codesign", "--verify", "--strict", app)
	deep := run(t, m, "codesign", "--verify", "--strict", "--deep", app)

	if !shallow.OK() {
		t.Errorf("codesign --verify of an app sealed with an unsigned helper = %+v, want its own seal verified", shallow)
	}
	if want := app + ": code object is not signed at all\nIn subcomponent: " + helper; deep.OK() || deep.Stderr != want {
		t.Errorf("codesign --verify --deep of it = %+v, want stderr %q", deep, want)
	}
}

func TestCodesign_VerifyFailsOnceABinaryIsBuiltAgain(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	if err := fakemac.WriteBuilt(bin, fakemac.Built{Archs: []string{"arm64"}, Version: "kit 1.2.3"}); err != nil {
		t.Fatal(err)
	}
	if err := fakemac.Sign(bin, fakemac.Signature{Identifier: "com.example.kit", Authority: fakemac.DeveloperIDName, Team: fakemac.Team}); err != nil {
		t.Fatal(err)
	}
	signed := run(t, m, "codesign", "--verify", "--strict", bin)

	changeBuild(t, bin)
	rebuilt := run(t, m, "codesign", "--verify", "--strict", bin)

	if !signed.OK() || rebuilt.OK() || rebuilt.Stderr != bin+": a sealed resource is missing or invalid" {
		t.Errorf("codesign --verify of a binary signed = %+v, then built again under its signature = %+v", signed, rebuilt)
	}
}

// changeBuild changes the build of the binary at path, keeping its
// signature.
func changeBuild(t *testing.T, path string) {
	t.Helper()
	b, err := fakemac.ReadBuilt(path)
	if err != nil {
		t.Fatal(err)
	}
	b.Version = "kit 9.9.9"
	if err := fakemac.WriteBuilt(path, b); err != nil {
		t.Fatal(err)
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestCodesign_AnUnsignedFileIsntSigned(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	bin := filepath.Join(m.Home, "kit")
	if err := fakemac.WriteBuilt(bin, fakemac.Built{Archs: []string{"arm64"}}); err != nil {
		t.Fatal(err)
	}

	res := run(t, m, "codesign", "--verify", bin)

	if res.OK() || res.Stderr != bin+": code object is not signed at all" {
		t.Errorf("codesign --verify of an unsigned binary = %+v", res)
	}
}

func TestBuilt_RoundTrips(t *testing.T) {
	t.Parallel()
	bin := filepath.Join(t.TempDir(), "kit")
	want := fakemac.Built{Go: map[string]string{"GOOS": "darwin", "GOARCH": "arm64"}, Archs: []string{"arm64"}, Version: "kit version 1.2.3"}

	if err := fakemac.WriteBuilt(bin, want); err != nil {
		t.Fatal(err)
	}
	got, err := fakemac.ReadBuilt(bin)

	if err != nil || got.Version != want.Version || got.Go["GOARCH"] != "arm64" || !slices.Equal(got.Archs, want.Archs) || got.Signature != nil {
		t.Errorf("ReadBuilt() = %+v, %v, want %+v", got, err, want)
	}
}

// recorder is a test that notes how it fails, so a test can watch the Mac
// fail one.
type recorder struct {
	testing.TB
	errors []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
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
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGit_ARepositoryWithNoOriginSaysSo(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Repo.Origin = ""

	res := m.Run(t.Context(), runner.Command{Name: "git", Args: []string{"remote", "get-url", "origin"}, Dir: m.Repo.Root})

	if res.Code != 2 || res.Stderr != "error: No such remote 'origin'" {
		t.Errorf("git remote get-url origin with no origin = %+v, want exit 2, as git says it", res)
	}
}
