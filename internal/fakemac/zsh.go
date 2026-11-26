package fakemac

import (
	"os"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// zsh simulates the one zsh press runs, reading a variable a file sets:
// zsh -fc 'source <file> && print -rn -- "${VAR-}"'. The file's export and
// plain assignments are read; nothing else in it runs.
func (m *Mac) zsh(c runner.Command) runner.Result {
	if len(c.Args) != 2 || c.Args[0] != "-fc" {
		return m.unexpected(c)
	}
	words, err := shell.Split(c.Args[1])
	if err != nil || len(words) != 7 || words[0] != "source" || !slices.Equal(words[2:6], []string{"&&", "print", "-rn", "--"}) {
		return m.unexpected(c)
	}
	name, isVariable := strings.CutPrefix(words[6], "${")
	name, closed := strings.CutSuffix(name, "-}")
	if !isVariable || !closed {
		return m.unexpected(c)
	}
	text, err := os.ReadFile(words[1])
	if err != nil {
		return failed(1, "zsh:source:1: no such file or directory: "+words[1])
	}
	return ok(assigned(string(text), name))
}

// assigned is the value the last assignment to name in a zsh file gives it.
func assigned(text, name string) string {
	value := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if rest, assigns := strings.CutPrefix(line, name+"="); assigns {
			value = unquote(rest)
		}
	}
	return value
}
