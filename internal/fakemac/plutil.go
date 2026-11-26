package fakemac

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"

	"github.com/leeovery/press/internal/runner"
)

// plutil simulates plutil on the Mac's property lists, which are JSON:
// -extract <key> raw -o - <file> prints a value, and -convert xml1 -o -
// <file or -> writes a property list, XML or JSON, as plutil's canonical
// XML, so two that say the same read the same.
func (m *Mac) plutil(c runner.Command) runner.Result {
	args := c.Args
	switch {
	case len(args) == 6 && args[0] == "-extract" && args[2] == "raw" && args[3] == "-o" && args[4] == "-":
		return extract(args[5], args[1])
	case len(args) == 5 && args[0] == "-convert" && args[1] == "xml1" && args[2] == "-o" && args[3] == "-":
		return convert(args[4], c.Input)
	}
	return m.unexpected(c)
}

func extract(path, key string) runner.Result {
	data, err := os.ReadFile(path)
	if err != nil {
		return failed(1, path+": file does not exist or is not readable or is not a regular file")
	}
	var plist map[string]jsontext.Value
	if err := json.Unmarshal(data, &plist); err != nil {
		return failed(1, path+": Property List error: Unexpected character")
	}
	raw, found := plist[key]
	if !found {
		return failed(1, "Could not extract value, error: No value at that key path or invalid key path: "+key)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return ok(s + "\n")
	}
	return ok(fmt.Sprintf("%s\n", raw))
}

func convert(path, input string) runner.Result {
	text := input
	if path != "-" {
		data, err := os.ReadFile(path)
		if err != nil {
			return failed(1, path+": file does not exist or is not readable or is not a regular file")
		}
		text = string(data)
	}
	v, err := readPlist(text)
	if err != nil {
		name := path
		if path == "-" {
			name = "<stdin>"
		}
		return failed(1, name+": Property List error: "+err.Error())
	}
	return ok(canonical(v))
}

// WritePlist writes values as the Info.plist, or other property list, at
// path, as the Mac's plutil reads it.
func WritePlist(path string, values map[string]any) error {
	data, err := json.Marshal(values, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("fakemac: encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("fakemac: write %s: %w", path, err)
	}
	return nil
}
