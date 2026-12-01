package cli_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/cli"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/guide"
)

// widget is a project's .press.toml, a Go tool shipped as a formula.
const widget = `schema = 2
name = "widget"
process = "go-tool"
bookkeeping = ["CHANGELOG.md"]

[binary]
kind = "go"
identifier = "com.example.widget"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -o {out} ./cmd/widget'
version = "widget version {version}"

[package]
name = "widget_{version}_{os}_{arch}.tar.gz"
checksums = "widget_{version}_checksums.txt"

[output.formula]
`

// agentOn runs press agent on m, from dir, its config in home's
// ~/.config/press, and is what it printed, what it said and its exit code.
func agentOn(t *testing.T, m *fakemac.Mac, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return agentWith(t, m, dir, nil, args...)
}

// agentWith is agentOn, press's environment env.
func agentWith(t *testing.T, m *fakemac.Mac, dir string, env map[string]string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = cli.Run(t.Context(), cli.Process{
		Args:   append([]string{"agent"}, args...),
		Getenv: func(name string) string { return env[name] },
		Home:   m.Home,
		Temp:   t.TempDir(),
		Dir:    dir,
		Stdout: &out,
		Stderr: &errOut,
		Zone:   time.UTC,
		Runner: m,
		Finder: m,
	})
	return out.String(), errOut.String(), code
}

// header is what press agent printed before the guide.
func header(t *testing.T, printed string) string {
	t.Helper()
	facts, found := strings.CutSuffix(printed, guide.Guide())
	if !found {
		t.Fatalf("press agent printed\n%s\nwant the facts, then the guide", printed)
	}
	return facts
}

func TestAgent_WithNoConfigFolderSaysWhatsMissing(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	elsewhere := filepath.Join(m.Home, "elsewhere")

	stdout, stderr, code := agentOn(t, m, elsewhere)

	want := "press agent: how an agent sets up and changes a release through press\n" +
		"\n" +
		"This Mac\n" +
		"  press             " + buildinfo.Version + "\n" +
		"  config folder     ~/.config/press, the default, not there yet\n" +
		"  account.toml      missing\n" +
		"                    fix: write one with schema = 2, [apple] team, and\n" +
		"                    [app_store_connect] key_id and issuer\n" +
		"                    (https://github.com/leeovery/press/blob/main/docs/reference/account-toml.md);\n" +
		"                    PRESS_CONFIG_DIR names another folder\n" +
		"  machine.toml      missing: every key takes its default\n" +
		"  keychain          ~/Library/Keychains/signing.keychain-db, there\n" +
		"  password          the variable APPLE_SIGNING_PASSWORD, and no password file\n" +
		"  logs              ~/Library/Logs/press\n" +
		"  processes.toml    missing: only a project that names a process needs it\n" +
		"\n" +
		"This project\n" +
		"  project           none: ~/elsewhere is in no git checkout\n" +
		"\n"
	if got := header(t, stdout); code != 0 || got != want || stderr != "" {
		t.Errorf("press agent with no config folder = %d, saying %q, printing\n%s\nwant 0, nothing said, and\n%s", code, stderr, got, want)
	}
}

func TestAgent_ABrokenFileIsRefusedAndTheRestSaid(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	writeFile(t, filepath.Join(b.m.Home, ".config", "press", "machine.toml"), "schema = 2\n\n[signing]\nkeychain_path = \"~/signing.keychain-db\"\n")
	elsewhere := filepath.Join(b.m.Home, "elsewhere")

	stdout, stderr, code := agentOn(t, b.m, elsewhere)

	want := "press agent: how an agent sets up and changes a release through press\n" +
		"\n" +
		"This Mac\n" +
		"  press             " + buildinfo.Version + "\n" +
		"  config folder     ~/.config/press, the default\n" +
		"  account.toml      schema 2: team " + fakemac.Team + ", App Store Connect key " + b.s.Key.KeyID + ",\n" +
		"                    tap git@github.com:example/homebrew-tap.git\n" +
		"  key file          ~/.appstoreconnect/private_keys/AuthKey_" + b.s.Key.KeyID + ".p8, there\n" +
		"  machine.toml      unknown key signing.keychain_path\n" +
		"  processes.toml    schema 2\n" +
		"    go-tool\n" +
		"      prepare       build, sign, notarise, staple, verify, package, sum, keep\n" +
		"      publish       github-release, tap\n" +
		"    mac-app\n" +
		"      prepare       build, sign, notarise, staple, verify, package, sum, keep\n" +
		"      publish       github-release, tap\n" +
		"    ios-app\n" +
		"      prepare       archive, keep\n" +
		"      publish       testflight\n" +
		"\n" +
		"This project\n" +
		"  project           none: ~/elsewhere is in no git checkout\n" +
		"\n"
	if got := header(t, stdout); code != 0 || got != want || stderr != "" {
		t.Errorf("press agent with a broken machine.toml = %d, saying %q, printing\n%s\nwant 0, nothing said, and\n%s", code, stderr, got, want)
	}
}

func TestAgent_InAProjectSaysItAsPressCheckReadsIt(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.m.Repo.Track(".press.toml", widget)

	stdout, stderr, code := agentOn(t, b.m, b.m.Repo.Root)

	want := "press agent: how an agent sets up and changes a release through press\n" +
		"\n" +
		"This Mac\n" +
		"  press             " + buildinfo.Version + "\n" +
		"  config folder     ~/.config/press, the default\n" +
		"  account.toml      schema 2: team " + fakemac.Team + ", App Store Connect key " + b.s.Key.KeyID + ",\n" +
		"                    tap git@github.com:example/homebrew-tap.git\n" +
		"  key file          ~/.appstoreconnect/private_keys/AuthKey_" + b.s.Key.KeyID + ".p8, there\n" +
		"  machine.toml      schema 2\n" +
		"  keychain          ~/Library/Keychains/signing.keychain-db, there\n" +
		"  password          the variable APPLE_SIGNING_PASSWORD, and no password file\n" +
		"  logs              ~/logs\n" +
		"  processes.toml    schema 2\n" +
		"    go-tool\n" +
		"      prepare       build, sign, notarise, staple, verify, package, sum, keep\n" +
		"      publish       github-release, tap\n" +
		"    mac-app\n" +
		"      prepare       build, sign, notarise, staple, verify, package, sum, keep\n" +
		"      publish       github-release, tap\n" +
		"    ios-app\n" +
		"      prepare       archive, keep\n" +
		"      publish       testflight\n" +
		"\n" +
		"This project\n" +
		"  name              widget\n" +
		"  config            schema 2 from HEAD, aaaaaaa: widget for darwin/arm64,\n" +
		"                    darwin/amd64; formula\n" +
		"  route             Developer ID\n" +
		"  process           go-tool, from ~/.config/press/processes.toml\n" +
		"    prepare         build, sign, notarise, staple, verify, package, sum, keep\n" +
		"    publish         github-release, tap\n" +
		"  order rules       kept\n" +
		"  tag               v{version}\n" +
		"  bookkeeping       CHANGELOG.md\n" +
		"  outputs           formula widget, from packaging/homebrew/widget.rb\n" +
		"\n"
	if got := header(t, stdout); code != 0 || got != want || stderr != "" {
		t.Errorf("press agent in widget's checkout = %d, saying %q, printing\n%s\nwant 0, nothing said, and\n%s", code, stderr, got, want)
	}
}

func TestAgent_AProjectsProcessPressRefusesSaysItsRefusal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// processes is processes.toml, "" for none.
		processes string
		project   string
		// process are the process's lines, its refusal and fix.
		process string
	}{
		{
			name: "a workflow breaking an order rule", processes: "schema = 2\n",
			project: strings.Replace(widget, "process = \"go-tool\"\n", "", 1) + "\n[workflows]\nprepare = [\"build\", \"sign\", \"keep\"]\n",
			process: "process HEAD:.press.toml: workflows.prepare builds, so keep needs sum before it " +
				"fix: add sum to workflows.prepare, before keep",
		},
		{
			name: "a process processes.toml lacks", processes: "schema = 2\n\n[ios-app]\nprepare = [\"archive\", \"keep\"]\n", project: widget,
			process: "process ~/.config/press/processes.toml has no process go-tool, which HEAD:.press.toml names " +
				"fix: it has ios-app: name one of them, or add [go-tool] to it",
		},
		{
			name: "no processes.toml", project: widget,
			process: "process HEAD:.press.toml names process go-tool, and ~/.config/press has no processes.toml " +
				"fix: write ~/.config/press/processes.toml, with [go-tool] and its workflows " +
				"(https://github.com/leeovery/press/blob/main/docs/reference/processes-toml.md)",
		},
		{
			name: "a processes.toml press refuses", processes: "schema = 2\n\n[go-tool]\nprepare = []\n", project: widget,
			process: "process ~/.config/press/processes.toml: go-tool.prepare holds no block: give at least one",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t)
			processes := filepath.Join(b.m.Home, ".config", "press", "processes.toml")
			if err := os.Remove(processes); err != nil {
				t.Fatal(err)
			}
			if tt.processes != "" {
				writeFile(t, processes, tt.processes)
			}
			b.m.Repo.Track(".press.toml", tt.project)

			stdout, _, code := agentOn(t, b.m, b.m.Repo.Root)

			// The test's home is longer than a real one, so its lines wrap
			// elsewhere: the project's facts are compared word for word.
			_, project, _ := strings.Cut(header(t, stdout), "\nThis project\n")
			got := strings.Join(strings.Fields(strings.ReplaceAll(project, b.m.Home, "~")), " ")
			want := "name widget config schema 2 from HEAD, aaaaaaa: widget for darwin/arm64, darwin/amd64; formula route Developer ID " +
				tt.process + " tag v{version} bookkeeping CHANGELOG.md outputs formula widget, from packaging/homebrew/widget.rb"
			if code != 0 || got != want {
				t.Errorf("press agent in a project with %s = %d, printing\n%s\nwant 0, and the project's facts, in words\n%s", tt.name, code, header(t, stdout), want)
			}
		})
	}
}

func TestAgent_AConfigFolderThatIsntAFolderSaysSo(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	file := filepath.Join(m.Home, "press-config")
	writeFile(t, file, "not a folder\n")

	stdout, _, code := agentWith(t, m, m.Home, map[string]string{"PRESS_CONFIG_DIR": file})

	if want := "  config folder     ~/press-config, from PRESS_CONFIG_DIR, which isn't a folder\n"; code != 0 || !strings.Contains(stdout, want) {
		t.Errorf("press agent with PRESS_CONFIG_DIR naming a file = %d, printing\n%s\nwant 0, and\n%s", code, header(t, stdout), want)
	}
}

func TestAgent_AConfigNotYetCommittedSaysToCommitIt(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.m.Repo.Write(".press.toml", widget)

	stdout, _, code := agentOn(t, b.m, b.m.Repo.Root)

	want := "This project\n" +
		"  project           HEAD has no .press.toml, so press can't build it\n" +
		"                    fix: commit .press.toml: press reads it from the commit it\n" +
		"                    builds\n" +
		"\n"
	if got := header(t, stdout); code != 0 || !strings.HasSuffix(got, want) {
		t.Errorf("press agent with .press.toml not committed = %d, printing\n%s\nwant 0, ending\n%s", code, got, want)
	}
}

func TestAgent_AProjectInAnOldSchemaSaysItsRefusal(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.m.Repo.Track(".press.toml", strings.Replace(widget, "schema = 2\n", "", 1))

	stdout, _, code := agentOn(t, b.m, b.m.Repo.Root)

	_, project, _ := strings.Cut(header(t, stdout), "\nThis project\n")
	got := strings.Join(strings.Fields(project), " ")
	want := "project HEAD:.press.toml: schema is missing, and press reads schema 2 only " +
		"fix: rewrite it in schema 2, as press agent project shows (https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md)"
	if code != 0 || got != want {
		t.Errorf("press agent in a project with no schema = %d, printing\n%s\nwant 0, and the project's refusal, in words\n%s", code, header(t, stdout), want)
	}
}

func TestAgent_EveryLineFitsInEightyColumns(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.m.Repo.Track(".press.toml", widget)

	stdout, _, _ := agentOn(t, b.m, b.m.Repo.Root)

	for i, line := range strings.Split(stdout, "\n") {
		// A path or an address is never cut, and stands alone on its line.
		if n := utf8.RuneCountInString(line); n > guide.Width && len(strings.Fields(line)) > 1 {
			t.Errorf("line %d is %d columns, want %d at most: %s", i+1, n, guide.Width, line)
		}
	}
}

func TestAgent_ATopicByTheStartOfItsName(t *testing.T) {
	t.Parallel()
	for _, topic := range guide.Topics {
		for _, given := range []string{topic.Name, topic.Name[:4]} {
			t.Run(given, func(t *testing.T) {
				t.Parallel()

				code, stdout, stderr := run(t.Context(), t, "agent", given)

				if code != 0 || stdout != topic.Text() || stderr != "" {
					t.Errorf("press agent %s = %d, printing %.60q, saying %q, want 0 and the topic %s alone", given, code, stdout, stderr, topic.Name)
				}
			})
		}
	}
}

func TestAgent_ATopicItCantFindIsUsageNamingTheTopics(t *testing.T) {
	t.Parallel()
	const fix = "fix: name one of setup, project, process, release or failures, or the start of one\n"
	tests := []struct{ given, what string }{
		{given: "pro", what: `press: "pro" could be project or process`},
		{given: "keychain", what: `press: press agent has no topic "keychain"`},
	}
	for _, tt := range tests {
		t.Run(tt.given, func(t *testing.T) {
			t.Parallel()

			code, stdout, stderr := run(t.Context(), t, "agent", tt.given)

			want := tt.what + "\n" + fix + "\n" + verbHelp(t, "agent")
			if code != 2 || stdout != "" || stderr != want {
				t.Errorf("press agent %s = %d, printing %q, saying\n%s\nwant 2, saying\n%s", tt.given, code, stdout, stderr, want)
			}
		})
	}
}

func TestAgent_HelpNamesEveryTopic(t *testing.T) {
	t.Parallel()
	names := guide.TopicNames()
	topics := strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]

	help := strings.Join(strings.Fields(verbHelp(t, "agent")), " ")

	if !strings.Contains(help, topics) {
		t.Errorf("press help agent says\n%s\nwant it to name the topics, %s", help, topics)
	}
}

func TestAgent_RunsOnlyGitsReadsAndChangesNothing(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.m.Repo.Track(".press.toml", widget)
	config := filepath.Join(b.m.Home, ".config", "press")
	writeFile(t, filepath.Join(config, "signing.zsh"), "SIGNING_PASSWORD='"+fakemac.Password+"'\n")
	writeFile(t, filepath.Join(config, "machine.toml"), "schema = 2\n\n[signing]\npassword_variable = \"SIGNING_PASSWORD\"\npassword_file = \"~/.config/press/signing.zsh\"\n")
	before := tree(t, b.m.Home)

	stdout, _, code := agentWith(t, b.m, b.m.Repo.Root, map[string]string{"SIGNING_PASSWORD": fakemac.Password})

	if after := tree(t, b.m.Home); code != 0 || after != before {
		t.Errorf("press agent = %d, leaving the home folder\n%s\nwant 0, and it as it was\n%s", code, after, before)
	}
	if strings.Contains(stdout, fakemac.Password) {
		t.Errorf("press agent printed the keychain's password:\n%s", stdout)
	}
	if withheld := b.m.Withheld(); !slices.Equal(withheld, []string{"SIGNING_PASSWORD"}) {
		t.Errorf("press agent withheld %q from its commands, want the password's variable", withheld)
	}
	ran := b.m.Commands()
	if len(ran) == 0 {
		t.Fatal("press agent ran no command, want git's reads of the project")
	}
	for _, c := range ran {
		if c.Name != "git" || len(c.Args) == 0 || (c.Args[0] != "rev-parse" && c.Args[0] != "show") {
			t.Errorf("press agent ran %v, want only git's reads", c)
		}
	}
}

// tree is every path under root, with its size and when it changed.
func tree(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		lines = append(lines, fmt.Sprintf("%s %d %s", path, info.Size(), info.ModTime()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}
