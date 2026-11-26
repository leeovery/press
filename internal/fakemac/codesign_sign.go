package fakemac

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// codesignSign simulates codesign --sign as press runs it: --force, the
// identity by its SHA-1, --options runtime, --timestamp or
// --timestamp=none, and a bare binary's --identifier and --entitlements.
// It signs with the signing keychain's identity of that SHA-1 as Sign does, so
// what Sign refuses fails as codesign does, once security has unlocked the
// keychain, and keeps the entitlements as codesign's one-line XML, so -d
// --entitlements prints them laid out unlike the file they came from.
func (m *Mac) codesignSign(c runner.Command) runner.Result {
	s, read := readSigning(c.Args)
	if !read {
		return m.unexpected(c)
	}
	id, found := m.Keychain.identityBySHA1(s.sha1)
	if !found {
		return failed(1, "error: The specified item could not be found in the keychain.")
	}
	before, err := ReadBuilt(s.path)
	if err != nil {
		return failed(1, err.Error())
	}
	if before.Signature != nil && !s.force {
		return failed(1, s.path+": is already signed")
	}
	sig := Signature{Authority: id.Name, Team: id.Team, SHA1: id.SHA1, Runtime: s.runtime, Timestamp: s.timestamp}
	if sig.Identifier, err = identifierFor(s); err != nil {
		return failed(1, err.Error())
	}
	entitlements, refused := entitlementsFrom(s.entitlements)
	if refused != "" {
		return failed(1, refused)
	}
	sig.Entitlements = entitlements
	said := ""
	if before.Signature != nil {
		said = s.path + ": replacing existing signature\n"
	}
	return m.signWithKey(s.path, sig, said)
}

// signWithKey signs path with sig as Sign does, what it refuses said in
// codesign's words: the code checked first, then, once codesign has said
// said, the keychain's key used, which it can't be until security has
// unlocked it.
func (m *Mac) signWithKey(path string, sig Signature, said string) runner.Result {
	o, err := codeAt(path)
	if err == nil {
		err = signable(o)
	}
	switch {
	case err != nil:
		return failed(1, err.Error())
	case !m.Keychain.unlocked.Load():
		return failed(1, said+path+": errSecInternalComponent")
	}
	if err := sealObject(o, sig); err != nil {
		return failed(1, err.Error())
	}
	return runner.Result{Stderr: said}
}

// signing is a codesign --sign command line, read.
type signing struct {
	path, sha1, options, identifier, entitlements string
	force, runtime, timestamp                     bool
}

// readSigning reads args, codesign's after its name, as press gives them
// to sign, and whether they're that: anything else, a timestamp given
// twice or not at all, or options but the hardened runtime, isn't.
func readSigning(args []string) (signing, bool) {
	if len(args) == 0 {
		return signing{}, false
	}
	s := signing{path: args[len(args)-1]}
	valued := map[string]*string{"--sign": &s.sha1, "--options": &s.options, "--identifier": &s.identifier, "--entitlements": &s.entitlements, "--keychain": new(string)}
	timestamps := 0
	for i := 0; i < len(args)-1; i++ {
		if value, isValued := valued[args[i]]; isValued && i+1 < len(args)-1 {
			*value = args[i+1]
			i++
			continue
		}
		switch args[i] {
		case "--force":
			s.force = true
		case "--timestamp":
			s.timestamp = true
			timestamps++
		case "--timestamp=none":
			timestamps++
		default:
			return signing{}, false
		}
	}
	s.runtime = s.options == "runtime"
	return s, s.sha1 != "" && timestamps == 1 && (s.options == "" || s.runtime)
}

// identityBySHA1 is the signing keychain's identity whose certificate's
// SHA-1 is sha1, as codesign finds its key on the search list.
func (k *Keychain) identityBySHA1(sha1 string) (Identity, bool) {
	for _, id := range k.Identities {
		if id.SHA1 == sha1 {
			return id, true
		}
	}
	return Identity{}, false
}

// identifierFor is what s signs its path as: the identifier given, else a
// bundle's own, as its Info.plist names it, or, for a file, its name.
func identifierFor(s signing) (string, error) {
	if s.identifier != "" {
		return s.identifier, nil
	}
	b, isBundle, err := bundleAt(s.path)
	if err != nil || !isBundle {
		return filepath.Base(s.path), err
	}
	plist := filepath.Join(b.contents, "Info.plist")
	if b.framework {
		plist = filepath.Join(b.contents, "Resources", "Info.plist")
	}
	data, err := os.ReadFile(plist)
	if err != nil {
		return "", unmodelled(s.path, "a bundle whose Info.plist can't be read")
	}
	v, err := readPlist(string(data))
	if name := v.dict["CFBundleIdentifier"]; err == nil && name.kind == "string" {
		return name.text, nil
	}
	return strings.TrimSuffix(filepath.Base(s.path), filepath.Ext(s.path)), nil
}

// entitlementsFrom is the entitlements in the file at path as codesign
// keeps them, "" for none: its XML property list, a dict, on one line, as
// codesign -d --entitlements - --xml prints it. codesign reads XML alone,
// and refused is what it says of a file it can't read as that.
func entitlementsFrom(path string) (kept, refused string) {
	if path == "" {
		return "", ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", path + ": cannot read entitlement data"
	}
	v, err := readXML(string(data))
	if err != nil || v.kind != "dict" {
		return "", "Failed to parse entitlements: AMFIUnserializeXML: syntax error near line 1"
	}
	return oneLine(v), ""
}

// oneLine is v as plutil's XML on one line. A string's own line breaks
// would be lost, which no entitlement holds.
func oneLine(v value) string {
	var b strings.Builder
	for line := range strings.Lines(canonical(v)) {
		b.WriteString(strings.TrimLeft(strings.TrimSuffix(line, "\n"), "\t"))
	}
	return b.String()
}
