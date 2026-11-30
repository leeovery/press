package work

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// State is what a build hands the verbs after it, in state.json: what was
// built, from which commit, and what's been done to it since.
type State struct {
	// Version is the version built.
	Version string
	// Commit is the commit built; Ref the ref it was given as, HEAD where none
	// was; Head whether it was HEAD, which a release tool then tags.
	Commit, Ref string
	Head        bool
	// Notarised is the submission Apple accepted of what's built as it's now
	// signed, "" where none has been since it was last signed.
	Notarised string
	// BuildNumber is an App Store build's number, which its state carries
	// from the start, as the Python press's did: "" for a Developer ID build.
	BuildNumber string
	// Included is the sha256 of each file the worktree was given from the
	// checkout, by its path.
	Included map[string]string
}

// stateJSON is state.json's keys, as either press reads them: a Developer
// ID build's notarised null where Apple has notarised nothing, an App Store
// build's without notarised.
type stateJSON struct {
	Version     string            `json:"version"`
	Commit      string            `json:"commit"`
	Ref         string            `json:"ref"`
	Head        bool              `json:"head"`
	Notarised   string            `json:"notarised"`
	BuildNumber string            `json:"build"`
	Included    map[string]string `json:"included"`
}

// ErrNothingBuilt is a work folder with nothing built in it: how to build
// it is the route's and the process's to say, so the pipeline says it.
var ErrNothingBuilt = errors.New("nothing is built")

// Load reads the state of what's built, refusing a folder where nothing is
// with ErrNothingBuilt.
func (f Folder) Load() (State, error) {
	data, err := os.ReadFile(f.StateFile)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, fmt.Errorf("read what's built in %s: %w", f.Root, ErrNothingBuilt)
	}
	if err != nil {
		return State{}, fmt.Errorf("read what's built: %w", err)
	}
	return decodeState(f.StateFile, data)
}

// Save writes s as the state of what's built, replacing the file whole.
func (f Folder) Save(s State) error { return replace(f.StateFile, encodeState(s)) }

// encodeState is state.json's bytes, as the Python press's
// json.dumps(state, indent=2) wrote them: its keys in its order, a Developer
// ID build's version, commit, ref, head and notarised, null where it's "",
// an App Store build's version, build, commit, ref and head; then the Go
// press's own included, where there's any.
func encodeState(s State) []byte {
	var fields []string
	field := func(key, value string) { fields = append(fields, "  "+quote(key)+": "+value) }
	appStore := s.BuildNumber != ""
	field("version", quote(s.Version))
	if appStore {
		field("build", quote(s.BuildNumber))
	}
	field("commit", quote(s.Commit))
	field("ref", quote(s.Ref))
	field("head", strconv.FormatBool(s.Head))
	if !appStore {
		notarised := "null"
		if s.Notarised != "" {
			notarised = quote(s.Notarised)
		}
		field("notarised", notarised)
	}
	if len(s.Included) > 0 {
		var files []string
		for _, path := range slices.Sorted(maps.Keys(s.Included)) {
			files = append(files, "    "+quote(path)+": "+quote(s.Included[path]))
		}
		field("included", "{\n"+strings.Join(files, ",\n")+"\n  }")
	}
	return []byte("{\n" + strings.Join(fields, ",\n") + "\n}\n")
}

// quote is s as a JSON string, as Python's json.dumps writes one: all but
// printable ASCII escaped, as \uXXXX in lower case, a surrogate pair past
// U+FFFF.
func quote(s string) string {
	short := map[rune]string{'"': `\"`, '\\': `\\`, '\b': `\b`, '\f': `\f`, '\n': `\n`, '\r': `\r`, '\t': `\t`}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		escaped, isShort := short[r]
		switch {
		case isShort:
			b.WriteString(escaped)
		case r >= ' ' && r <= '~':
			b.WriteRune(r)
		case r > 0xFFFF:
			high, low := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, high, low)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// decodeState reads state.json's bytes, the Python press's null for no
// submission among them.
func decodeState(path string, data []byte) (State, error) {
	var w stateJSON
	if err := json.Unmarshal(data, &w); err != nil {
		return State{}, fmt.Errorf("read %s: %w", path, err)
	}
	return State(w), nil
}

// replace writes data to path whole: beside it, then renamed over it, so a
// failure leaves the old file or the new, never half of one.
func replace(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
