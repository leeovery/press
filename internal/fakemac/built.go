package fakemac

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Built is what the Mac knows of a built file or bundle, kept in it so a copy
// carries it: a binary is this, as JSON, and a bundle's is in its own
// signature's folder, _CodeSignature/fake.json, in its Contents or its
// framework's current version.
type Built struct {
	// Go is the build settings go version -m shows, by name: GOOS, GOARCH,
	// -tags, vcs.revision, vcs.modified, CGO_ENABLED.
	Go map[string]string `json:"go,omitempty"`
	// Package is the main package go version -m names it built from,
	// example.com where it's "".
	Package string `json:"package,omitempty"`
	// Archs are the chips lipo -archs names.
	Archs []string `json:"archs,omitempty"`
	// Version is what the binary prints, run with its version flags.
	Version string `json:"version,omitempty"`
	// Signature is how codesign signed it, nil where it's unsigned.
	Signature *Signature `json:"signature,omitzero"`
}

// Signature is what codesign wrote into what it signed, as codesign -dvv
// shows it.
type Signature struct {
	Identifier string `json:"identifier"`
	// Authority is the identity's name; Team its team; SHA1 its
	// certificate's SHA-1, by which codesign --extract-certificates writes
	// the certificate, "" where a test sealed it with none.
	Authority string `json:"authority"`
	Team      string `json:"team"`
	SHA1      string `json:"sha1,omitempty"`
	// Runtime is the hardened runtime; Timestamp a secure timestamp.
	Runtime   bool `json:"runtime"`
	Timestamp bool `json:"timestamp"`
	// Entitlements are the entitlements it was signed with, as given.
	Entitlements string `json:"entitlements,omitempty"`
	// Sealed is what it sealed as it was signed, each entry by its path in
	// it, "" for a binary's build, by which codesign --verify tells what's
	// changed since.
	Sealed map[string]string `json:"sealed,omitempty"`
	// Token is the signing's own, as a real signature's timestamp is:
	// signing again, alike in all else, changes what's signed, so the seal
	// of a bundle sealed over it breaks.
	Token string `json:"token,omitempty"`
}

// isCode reports whether b is code: a binary built for a chip.
func (b Built) isCode() bool { return len(b.Go) > 0 || len(b.Archs) > 0 }

// ReadBuilt is what the Mac knows of the file or bundle at path: nothing,
// where it's neither a binary the Mac built nor a bundle it signed.
func ReadBuilt(path string) (Built, error) {
	record, err := recordOf(path)
	if err != nil || record == "" {
		return Built{}, err
	}
	data, err := os.ReadFile(record)
	if errors.Is(err, fs.ErrNotExist) {
		return Built{}, nil
	}
	if err != nil {
		return Built{}, fmt.Errorf("fakemac: read what's built at %s: %w", path, err)
	}
	var b Built
	if err := json.Unmarshal(data, &b); err != nil {
		return Built{}, nil //nolint:nilerr // a file the Mac didn't build is one it knows nothing of
	}
	return b, nil
}

// WriteBuilt writes b as what the Mac knows of the file or bundle at path.
func WriteBuilt(path string, b Built) error {
	data, err := json.Marshal(b, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("fakemac: encode what's built at %s: %w", path, err)
	}
	file, err := recordOf(path)
	switch {
	case err != nil:
		return err
	case file == "":
		return unmodelled(path, "a folder that's no bundle holds no record")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("fakemac: write what's built at %s: %w", path, err)
	}
	if err := os.WriteFile(file, data, 0o755); err != nil {
		return fmt.Errorf("fakemac: write what's built at %s: %w", path, err)
	}
	return nil
}
