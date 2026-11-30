package guide

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/tap"
)

// texts are the names of every file built in: the guide's and each topic's.
func texts() []string { return append([]string{"main"}, TopicNames()...) }

func TestEveryFileIsReadAndThere(t *testing.T) {
	t.Parallel()
	want := texts()
	slices.Sort(want)
	entries, err := files.ReadDir("text")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, strings.TrimSuffix(e.Name(), ".md"))
	}
	if !slices.Equal(got, want) {
		t.Errorf("files built in = %q, want %q: each is the guide's or a topic's", got, want)
	}
	for _, name := range want {
		if strings.TrimSpace(read(name)) == "" {
			t.Errorf("%s.md is empty", name)
		}
	}
}

func TestEveryLineFitsInEightyColumns(t *testing.T) {
	t.Parallel()
	printed := map[string]string{"the guide, with its topics": Guide()}
	for _, topic := range Topics {
		printed[topic.Name] = topic.Text()
	}
	for name, text := range printed {
		for i, line := range strings.Split(text, "\n") {
			if n := utf8.RuneCountInString(line); n > Width {
				t.Errorf("%s, line %d, is %d columns, want %d at most: %s", name, i+1, n, Width, line)
			}
		}
	}
}

func TestTheGuideListsEveryTopicAndSaysHowToAsk(t *testing.T) {
	t.Parallel()
	_, topics, found := strings.Cut(Guide(), "\n## Topics\n")
	if !found || !strings.Contains(topics, "press agent <topic>") {
		t.Fatalf("the guide ends\n%s\nwant its topics, and how to ask for one", topics)
	}
	for _, topic := range Topics {
		if !strings.Contains(topics, "- "+topic.Name+": "+topic.About) {
			t.Errorf("the guide's topics leave out %s", topic.Name)
		}
	}
}

func TestFind_ATopicByItsNameOrItsStart(t *testing.T) {
	t.Parallel()
	tests := []struct{ given, want string }{
		{given: "setup", want: "setup"},
		{given: "s", want: "setup"},
		{given: "proj", want: "project"},
		{given: "proc", want: "process"},
		{given: "r", want: "release"},
		{given: "fail", want: "failures"},
		{given: "failures", want: "failures"},
	}
	for _, tt := range tests {
		t.Run(tt.given, func(t *testing.T) {
			t.Parallel()

			got, err := Find(tt.given)

			if err != nil || got.Name != tt.want {
				t.Errorf("Find(%q) = %q, %v, want %q", tt.given, got.Name, err, tt.want)
			}
		})
	}
}

func TestFind_RefusesAsUsageNamingTheTopics(t *testing.T) {
	t.Parallel()
	const fix = "name one of setup, project, process, release or failures, or the start of one"
	tests := []struct{ given, what string }{
		{given: "p", what: `"p" could be project or process`},
		{given: "pro", what: `"pro" could be project or process`},
		{given: "", what: `"" could be setup, project, process, release or failures`},
		{given: "keychain", what: `press agent has no topic "keychain"`},
		{given: "setups", what: `press agent has no topic "setups"`},
	}
	for _, tt := range tests {
		t.Run(tt.given, func(t *testing.T) {
			t.Parallel()

			_, err := Find(tt.given)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.Kind != failure.KindUsage || e.What != tt.what || e.Fix != fix {
				t.Errorf("Find(%q) = %#v, want a usage error saying %q, fix %q", tt.given, err, tt.what, fix)
			}
		})
	}
}

// pageCited is the address of a docs page, as failure.Doc gives it.
var pageCited = regexp.MustCompile(regexp.QuoteMeta(failure.Doc("")) + `[A-Za-z0-9/._-]+\.md`)

func TestEveryPageCitedIsInTheDocs(t *testing.T) {
	t.Parallel()
	cited := 0
	for _, name := range texts() {
		for _, address := range pageCited.FindAllString(read(name), -1) {
			cited++
			page := strings.TrimPrefix(address, failure.Doc(""))
			if info, err := os.Stat(filepath.Join("..", "..", "docs", page)); err != nil || !info.Mode().IsRegular() {
				t.Errorf("%s.md cites %s, which isn't a page of the docs", name, address)
			}
		}
	}
	if cited == 0 {
		t.Fatal("the guide cites no page, so this test checks nothing")
	}
}

// example is an example in the guide: its language, the file it's shown
// as, where it's from, its text, and the .press.toml shown last before it
// in its file, "" for none.
type example struct {
	lang, file, from, text, project string
}

// fence opens an example, naming its language and the file it's shown as.
var fence = regexp.MustCompile("^```(toml|ruby)(?: (\\S+))?$")

// examples are every example in the guide's files, of lang.
func examples(t *testing.T, lang string) []example {
	t.Helper()
	var found []example
	for _, name := range texts() {
		var open *example
		project := ""
		for i, line := range strings.Split(read(name), "\n") {
			switch m := fence.FindStringSubmatch(line); {
			case m != nil:
				open = &example{lang: m[1], file: m[2], from: name + ".md:" + strconv.Itoa(i+1), project: project}
			case open != nil && line == "```":
				if open.file == ".press.toml" {
					project = open.text
				}
				if open.lang == lang {
					found = append(found, *open)
				}
				open = nil
			case open != nil:
				open.text += line + "\n"
			}
		}
	}
	if len(found) == 0 {
		t.Fatalf("the guide has no %s example, so this test checks nothing", lang)
	}
	return found
}

// Every TOML example is accepted, as written, by the reader of the file it
// says it is; a .press.toml's process keeps the order rules too, against
// the guide's processes.toml that holds it, so no example can drift from
// what press reads.
func TestEveryTOMLExampleIsAcceptedAsWritten(t *testing.T) {
	t.Parallel()
	all := examples(t, "toml")
	var processes []config.Processes
	for _, ex := range all {
		if ex.file == "processes.toml" {
			processes = append(processes, load(t, ex, config.LoadProcesses))
		}
	}
	for _, ex := range all {
		t.Run(ex.from, func(t *testing.T) {
			t.Parallel()
			switch ex.file {
			case ".press.toml":
				checkProject(t, ex, processes)
			case "account.toml":
				load(t, ex, func(dir string) (config.Account, error) { return config.LoadAccount(dir, "/Users/someone") })
			case "machine.toml":
				load(t, ex, func(dir string) (config.Machine, error) { return config.LoadMachine(dir, "/Users/someone") })
			case "processes.toml":
			case ".mint.toml":
				var v map[string]any
				if _, err := toml.Decode(ex.text, &v); err != nil {
					t.Errorf("%s isn't TOML: %v", ex.from, err)
				}
			default:
				t.Errorf("%s shows TOML as %q, want a file press reads, named after ```toml", ex.from, ex.file)
			}
		})
	}
}

// load reads ex, written as its file in a folder of its own, with read.
func load[T any](t *testing.T, ex example, read func(dir string) (T, error)) T {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ex.file), []byte(ex.text), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := read(dir)
	if err != nil {
		t.Errorf("%s, as %s, is refused: %v", ex.from, ex.file, err)
	}
	return v
}

// checkProject reads ex as a .press.toml, and resolves its process: its
// own, or one of processes that holds the one it names.
func checkProject(t *testing.T, ex example, processes []config.Processes) {
	t.Helper()
	p, err := config.LoadProject(".press.toml", []byte(ex.text))
	if err != nil {
		t.Fatalf("%s is refused: %v", ex.from, err)
	}
	ps := config.Processes{}
	if p.Process != "" {
		i := slices.IndexFunc(processes, func(ps config.Processes) bool { _, ok := ps.Find(p.Process); return ok })
		if i < 0 {
			t.Fatalf("%s names process %s, which no processes.toml in the guide holds", ex.from, p.Process)
		}
		ps = processes[i]
	}
	if _, err := process.Resolve(p, ps); err != nil {
		t.Errorf("%s's process breaks the order rules: %v", ex.from, err)
	}
}

// Every formula or cask template in the guide fills, through press's own
// renderer, for the .press.toml shown before it: its kind's lines are
// there, and it holds every placeholder that project's archives fill.
func TestEveryTemplateFillsForTheProjectBeforeIt(t *testing.T) {
	t.Parallel()
	for _, ex := range examples(t, "ruby") {
		t.Run(ex.from, func(t *testing.T) {
			t.Parallel()
			p, err := config.LoadProject(".press.toml", []byte(ex.project))
			if err != nil {
				t.Fatalf("%s follows no .press.toml press reads: %v", ex.from, err)
			}
			out := p.Outputs.Tap()
			if out == nil {
				t.Fatalf("%s follows a .press.toml that ships no formula or cask", ex.from)
			}
			sums := map[string]string{}
			for _, a := range p.Archives("1.4.1") {
				sums[tap.SumName(a)] = strings.Repeat("0", 64)
			}
			if _, err := tap.Render(*out, ex.text, tap.Values{Version: "1.4.1", Sums: sums}); err != nil {
				t.Errorf("%s, the %s of %s, doesn't fill: %v", ex.from, out.Kind, p.Name, err)
			}
		})
	}
}
