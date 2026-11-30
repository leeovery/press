package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/leeovery/press/internal/failure"
)

// doc is a config file being read strictly, as press always has read its
// files: an unknown key, a missing one and one of the wrong type are each
// refused, naming the file and the key. The first refusal is kept, and each
// read after it gives a zero value, so a reader checks err once it's done.
type doc struct {
	file string
	err  error
	// order is where each key is first given in the file, by its path's
	// parts, joined by keyPath.
	order map[string]int
}

// table is one table of a doc: its keys, the name each key is said by, its
// table's name and a dot before it, and its path, the keys leading to it.
type table struct {
	d      *doc
	prefix string
	path   []string
	m      map[string]any
}

// keyPath is a key's path as doc.order keeps it: its parts, unquoted, each
// apart from the next whatever it holds.
func keyPath(parts ...string) string { return strings.Join(parts, "\x00") }

// parse reads text as TOML into its root table, refusing what isn't TOML.
func parse(file string, text []byte) (*doc, table, error) {
	var m map[string]any
	md, err := toml.Decode(string(text), &m)
	if err != nil {
		if pe, ok := errors.AsType[toml.ParseError](err); ok {
			return nil, table{}, failure.Configf(file, "isn't TOML: line %d: %s", pe.Position.Line, pe.Message)
		}
		return nil, table{}, failure.Configf(file, "isn't TOML: %v", err)
	}
	d := &doc{file: file, order: map[string]int{}}
	for i, key := range md.Keys() {
		if _, seen := d.order[keyPath(key...)]; !seen {
			d.order[keyPath(key...)] = i
		}
	}
	return d, table{d: d, m: m}, nil
}

// fail refuses the file, as the first thing wrong with it, saying what in
// the words of format.
func (d *doc) fail(format string, args ...any) {
	if d.err == nil {
		d.err = failure.Configf(d.file, format, args...)
	}
}

// failFix refuses the file with a fix, said on a line of its own.
func (d *doc) failFix(fix, format string, args ...any) {
	if d.err == nil {
		d.err = &failure.Error{Kind: failure.KindConfig, What: d.file + ": " + fmt.Sprintf(format, args...), Fix: fix}
	}
}

// only refuses a key of t's that isn't among keys: the first the file gives.
func (t table) only(keys ...string) {
	var unknown []string
	for key := range t.m {
		if !slices.Contains(keys, key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return
	}
	t.d.fail("unknown key %s%s", t.prefix, slices.MinFunc(unknown, t.byFile))
}

// keys are t's keys in the order the file first gives them.
func (t table) keys() []string {
	return slices.SortedFunc(maps.Keys(t.m), t.byFile)
}

// byFile orders two of t's keys as the file first gives them, then by name
// where it can't be told.
func (t table) byFile(a, b string) int {
	return cmp.Or(cmp.Compare(t.at(a), t.at(b)), cmp.Compare(a, b))
}

// at is where the file first gives key of t's, past every key where it
// can't be told.
func (t table) at(key string) int {
	path := keyPath(append(slices.Clone(t.path), key)...)
	if i, found := t.d.order[path]; found {
		return i
	}
	// A table given only by dotted keys, as zeta.ship = [...], has no key of
	// its own: it's given where its first key is.
	first := math.MaxInt
	for p, i := range t.d.order {
		if strings.HasPrefix(p, path+"\x00") {
			first = min(first, i)
		}
	}
	return first
}

// has reports whether t gives key.
func (t table) has(key string) bool {
	_, ok := t.m[key]
	return ok
}

// name is key as a message says it: in t's table.
func (t table) name(key string) string { return t.prefix + key }

// str is the string key gives, which t must give, and not empty.
func (t table) str(key string) string {
	if !t.has(key) {
		t.d.fail("%s is required", t.name(key))
		return ""
	}
	return t.optStr(key, "")
}

// optStr is the string key gives, not empty, or def where t doesn't give it.
func (t table) optStr(key, def string) string {
	v, ok := t.m[key]
	if !ok {
		return def
	}
	s, ok := v.(string)
	if !ok || s == "" {
		t.d.fail("%s must be a string, not empty", t.name(key))
		return ""
	}
	return s
}

// boolean is the true or false key gives, or def where t doesn't give it.
func (t table) boolean(key string, def bool) bool {
	v, ok := t.m[key]
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		t.d.fail("%s must be true or false", t.name(key))
	}
	return b
}

// strs is the list of strings key gives, each not empty, which t must give.
func (t table) strs(key string) []string {
	if !t.has(key) {
		t.d.fail("%s is required", t.name(key))
		return nil
	}
	return t.optStrs(key)
}

// optStrs is the list of strings key gives, each not empty, or none where t
// doesn't give it.
func (t table) optStrs(key string) []string {
	list := t.anyStrs(key)
	if slices.Contains(list, "") {
		t.d.fail("%s must be a list of strings", t.name(key))
		return nil
	}
	return list
}

// anyStrs is the list of strings key gives, an empty one among them, or none
// where t doesn't give it.
func (t table) anyStrs(key string) []string {
	v, ok := t.m[key]
	if !ok {
		return nil
	}
	list, ok := v.([]any)
	if !ok {
		t.d.fail("%s must be a list of strings", t.name(key))
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			t.d.fail("%s must be a list of strings", t.name(key))
			return nil
		}
		out = append(out, s)
	}
	return out
}

// sub is the table key gives, which t must give.
func (t table) sub(key string) table {
	if !t.has(key) {
		t.d.fail("%s is required", t.name(key))
		return t.empty(key)
	}
	sub, _ := t.optSub(key)
	return sub
}

// optSub is the table key gives, and whether t gives it.
func (t table) optSub(key string) (table, bool) {
	v, ok := t.m[key]
	if !ok {
		return t.empty(key), false
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.d.fail("%s must be a table", t.name(key))
		return t.empty(key), false
	}
	return t.child(key, m), true
}

// subs are the tables key gives as an array of tables, [[key]], or none
// where t doesn't give it. Each element's keys are said as the array's,
// without its index.
func (t table) subs(key string) []table {
	v, ok := t.m[key]
	if !ok {
		return nil
	}
	maps, ok := tablesOf(v)
	if !ok {
		t.d.fail("%s must be an array of tables, [[%s]]", t.name(key), t.name(key))
		return nil
	}
	out := make([]table, len(maps))
	for i, m := range maps {
		out[i] = t.child(key, m)
	}
	return out
}

// integer is the integer key gives, and whether t gives it.
func (t table) integer(key string) (int64, bool) {
	v, ok := t.m[key]
	if !ok {
		return 0, false
	}
	n, ok := v.(int64)
	if !ok {
		t.d.fail("%s must be a whole number", t.name(key))
	}
	return n, ok
}

// empty is a table of t's named key that gives nothing, so reads of it after
// a refusal give zero values.
func (t table) empty(key string) table {
	return t.child(key, map[string]any{})
}

// child is the table m that t's key gives.
func (t table) child(key string, m map[string]any) table {
	return table{d: t.d, prefix: t.name(key) + ".", path: append(slices.Clone(t.path), key), m: m}
}

// tablesOf is v as an array of tables, as the TOML decoder gives one: as
// []map[string]any, or as []any holding only tables.
func tablesOf(v any) ([]map[string]any, bool) {
	switch list := v.(type) {
	case []map[string]any:
		return list, true
	case []any:
		out := make([]map[string]any, 0, len(list))
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, false
			}
			out = append(out, m)
		}
		return out, true
	}
	return nil, false
}

// joinTables names tables as a message lists them: "[[app]], [package]".
func joinTables(names []string) string { return strings.Join(names, ", ") }
