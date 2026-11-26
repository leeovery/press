package testguard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// stubbed are the programs tests must never run for real: those that sign,
// notarise, judge and pack apps, read a bundle or a binary, reach git, GitHub
// and the network, build Go, and run a shell.
var stubbed = []string{
	"arch", "codesign", "curl", "ditto", "gh", "git", "go", "lipo", "openssl", "plutil",
	"ruby", "security", "sh", "spctl", "sysctl", "tar", "xattr", "xcodebuild", "xcrun", "zsh",
}

// stubs is a folder of stand-ins for the stubbed programs. Each run of one
// adds a line to the record, its name and arguments, and fails.
type stubs struct {
	dir    string
	record string
}

// writeStubs creates dir, holding a stub of each stubbed program that notes
// its runs in the file at record. Each runs as /bin/sh, by its path, so the
// sh stub stands in only for what's run by name.
func writeStubs(dir, record string) (stubs, error) {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return stubs{}, fmt.Errorf("create the stubs' folder: %w", err)
	}
	for _, name := range stubbed {
		script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"%s $*\" >> %s\nexit 1\n", name, shellQuote(record))
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			return stubs{}, fmt.Errorf("write the %s stub: %w", name, err)
		}
	}
	return stubs{dir: dir, record: record}, nil
}

// runs lists the stubs' runs, a line each, such as "ran codesign --version".
func (s stubs) runs() []string {
	data, err := os.ReadFile(s.record)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []string{fmt.Sprintf("can't tell which stubs ran: %v", err)}
	}
	var runs []string
	for line := range strings.Lines(string(data)) {
		runs = append(runs, "ran "+strings.TrimSpace(line))
	}
	return runs
}

// shellQuote quotes s for sh, whatever it holds.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
