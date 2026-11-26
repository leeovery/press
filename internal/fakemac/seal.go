package fakemac

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// How the Mac models code signing.
//
// It never accepts what the real codesign refuses of the shapes press
// ships: apps, app extensions, XPC services, loadable bundles and
// frameworks, as bundleAt reads them, and the binaries in them. A shape
// outside those fails as "fakemac doesn't model …", never a guess. Apple's
// rules have no end of cases, so the model never matches them whole: the
// smoke test runs the real codesign --verify --strict --deep and notarises
// a fixture holding every shape press ships, so a divergence left is caught
// before a release.
//
// For a bundle B signed or verified:
//   - B's signature seals what B holds, but its own signature: each folder,
//     file and link by its path and mode, a file's contents and a link's
//     target, never followed, and each of B's parts whole;
//   - B's parts are the code objects nested in it: each bundle, each file in
//     one of B's code folders (codeFolders) but B's main executable, and
//     code anywhere else. Each must carry an intact signature of its own:
//     codesign checks those in code folders, and Apple's notary service
//     those elsewhere. Neither descends into a part, but --deep checks its
//     parts in turn;
//   - B's root holds Contents alone, or, for a framework, Versions and links;
//   - each signing is its own, as a real signature's timestamp makes it, so
//     a part signed again after B breaks B's seal;
//   - --strict refuses a link in B that leads out of it, or nowhere.
//
// Stricter than codesign, and accepted: --sign checks each part's seal and
// root, as only --verify --deep does; code outside B's code folders must be
// signed, the notary service's rule, said in press's words; a file's mode is
// sealed; and anything changed in a part, its resources too, fails a plain
// --verify of B.

// Codesign's words for what's wrong with a code object.
const (
	notSigned         = "code object is not signed at all"
	modified          = "nested code is modified or invalid"
	sealBroken        = "a sealed resource is missing or invalid"
	unsealedApp       = "unsealed contents present in the bundle root"
	unsealedFramework = "unsealed contents present in the root directory of an embedded framework"
	badLink           = "invalid destination for symbolic link in bundle"
	noSuchFile        = "No such file or directory"
)

// codeFolders are where in a bundle's parts, its Contents or a framework's
// version, each file is code that must be signed of its own.
func codeFolders() []string {
	return []string{"MacOS", "Helpers", "Frameworks", "PlugIns", "XPCServices", filepath.Join("Library", "LoginItems")}
}

// Sign signs the binary or bundle at path with sig, as codesign --sign does,
// sealing what it holds now. What codesign would refuse is refused in its
// words, code Apple's notary service would refuse in press's, and what the
// Mac doesn't model, or press shouldn't sign, as that.
func Sign(path string, sig Signature) error {
	o, err := codeAt(path)
	if err != nil {
		return err
	}
	if err := signable(o); err != nil {
		return err
	}
	return sealObject(o, sig)
}

// seal writes sig, sealing what path holds now, into path's record, signable
// or not.
func seal(path string, sig Signature) error {
	o, err := codeAt(path)
	if err != nil {
		return err
	}
	return sealObject(o, sig)
}

func sealObject(o object, sig Signature) error {
	b, err := ReadBuilt(o.path)
	if err != nil {
		return err
	}
	if sig.Sealed, err = sealOf(o); err != nil {
		return err
	}
	sig.Token = rand.Text()
	b.Signature = &sig
	return WriteBuilt(o.path, b)
}

// signable refuses o where codesign or the notary service would: a bundle
// whose root holds what it doesn't seal, or a part at fault, as partFault
// says it; or where press has no call to sign it: a file that's no binary,
// or a bundle's main executable, signed by itself.
func signable(o object) error {
	if !o.isBundle() {
		return signableFile(o.path)
	}
	why, err := rootFault(o)
	switch {
	case err != nil:
		return err
	case why != "":
		return errors.New(o.path + ": " + why)
	}
	said, err := verifying{}.partsFault(o.path, o.bundle)
	if err == nil && said != "" {
		err = errors.New(said)
	}
	return err
}

func signableFile(path string) error {
	built, err := ReadBuilt(path)
	switch {
	case err != nil:
		return err
	case !built.isCode():
		return unmodelled(path, "a file that's no binary, and press signs binaries and bundles")
	}
	isMain, err := isMainExecutable(path)
	switch {
	case err != nil:
		return err
	case isMain:
		return unmodelled(path, "sign the bundle, not its main executable")
	}
	return nil
}

// isMainExecutable reports whether path is the main executable of the
// nearest bundle it's in.
func isMainExecutable(path string) (bool, error) {
	for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		b, isBundle, err := bundleAt(dir)
		if err != nil || isBundle {
			return b.main == path, err
		}
	}
	return false, nil
}

// verifying is how codesign --verify checks: --strict checks a bundle's
// links too, and --deep each part of a bundle, and theirs, in turn.
type verifying struct {
	strict, deep bool
}

// verify answers codesign --verify of path.
func verify(path string, v verifying) runner.Result {
	said, err := v.fault(path)
	switch {
	case err != nil:
		return failed(1, err.Error())
	case said != "":
		return failed(1, said)
	}
	return ok("")
}

// fault is what codesign --verify says is wrong with path, "" where
// nothing is.
func (v verifying) fault(path string) (string, error) {
	o, err := codeAt(path)
	if err != nil {
		return "", err
	}
	why, err := v.ownFault(o)
	switch {
	case err != nil:
		return "", err
	case why != "":
		return path + ": " + why, nil
	case v.deep && o.isBundle():
		return v.partsFault(path, o.bundle)
	}
	return "", nil
}

// ownFault is what's wrong with o's own signature, in codesign's words: a
// bundle's root holding what it doesn't seal, then o's seal, then, with
// --strict, a bundle's links.
func (v verifying) ownFault(o object) (string, error) {
	checks := []func(object) (string, error){sealFault}
	if o.isBundle() {
		checks = []func(object) (string, error){rootFault, sealFault}
	}
	if o.isBundle() && v.strict {
		checks = append(checks, linkFault)
	}
	for _, check := range checks {
		if why, err := check(o); err != nil || why != "" {
			return why, err
		}
	}
	return "", nil
}

// partsFault is what's said of top for the first part of b at fault, as
// partFault says it.
func (v verifying) partsFault(top string, b bundle) (string, error) {
	parts, err := partsOf(b)
	if err != nil {
		return "", err
	}
	for _, p := range parts {
		if said, err := v.partFault(top, p); err != nil || said != "" {
			return said, err
		}
	}
	return "", nil
}

// partFault is what's said of top, the bundle verified or signed, for p, a
// part of a bundle in it: its own fault, then, with --deep, its parts'.
func (v verifying) partFault(top string, p entry) (string, error) {
	why, err := v.ownFault(p.object)
	switch {
	case err != nil:
		return "", err
	case why != "":
		return p.said(top, why), nil
	case v.deep && p.isBundle():
		return v.partsFault(top, p.bundle)
	}
	return "", nil
}

// rootFault is what codesign says of what's at the root of the bundle o
// that its seal leaves out: "" where there's nothing.
func rootFault(o object) (string, error) {
	entries, err := os.ReadDir(o.path)
	if err != nil {
		return "", fmt.Errorf("fakemac: %w", err)
	}
	for _, e := range entries {
		if !o.bundle.rootHolds(e) {
			return o.bundle.unsealed(), nil
		}
	}
	return "", nil
}

// sealFault is what codesign says of o's seal: that o is unsigned, or
// what's changed since o was sealed, nested code or a resource; "" where
// it's intact.
func sealFault(o object) (string, error) {
	b, err := ReadBuilt(o.path)
	switch {
	case err != nil:
		return "", err
	case b.Signature == nil:
		return notSigned, nil
	}
	now, err := sealOf(o)
	if err != nil {
		return "", err
	}
	return changed(b.Signature.Sealed, now), nil
}

// changed is what codesign says of what was sealed, holding now what's
// sealed in now: the first entry, by its path, changed, added or gone,
// decides whether it's nested code that's modified or a resource.
func changed(sealed, now map[string]string) string {
	paths := slices.Concat(slices.Collect(maps.Keys(sealed)), slices.Collect(maps.Keys(now)))
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		was, is := sealed[path], now[path]
		switch {
		case was == is:
			continue
		case strings.HasPrefix(was, codeSeal) || strings.HasPrefix(is, codeSeal):
			return modified
		}
		return sealBroken
	}
	return ""
}

// linkFault is what codesign --verify --strict says of the first link in
// the bundle o that leads out of it, or nowhere: "" where none does.
func linkFault(o object) (string, error) {
	entries, err := walk(o.bundle)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.kind != ownLink {
			continue
		}
		target, err := os.Readlink(e.path)
		switch {
		case err != nil:
			return "", fmt.Errorf("fakemac: %w", err)
		case filepath.IsAbs(target) || !within(o.path, filepath.Join(filepath.Dir(e.path), target)):
			return badLink, nil
		case !resolves(e.path):
			return noSuchFile, nil
		}
	}
	return "", nil
}

// within reports whether path is root or in it.
func within(root, path string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// codeAt is the code object at path, as codesign is given it: a file or a
// bundle. A path that's missing is refused in codesign's words, a shape the
// Mac doesn't model as that.
func codeAt(path string) (object, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return object{}, errors.New(path + ": " + noSuchFile)
	case err != nil:
		return object{}, fmt.Errorf("fakemac: %w", err)
	case info.Mode()&fs.ModeSymlink != 0:
		return object{}, unmodelled(path, "a link")
	case !info.IsDir():
		return object{path: path}, nil
	}
	b, isBundle, err := bundleAt(path)
	switch {
	case err != nil:
		return object{}, err
	case !isBundle:
		return object{}, unmodelled(path, "a folder that's no bundle")
	}
	return object{path: path, bundle: b}, nil
}

// object is a code object: the file or the bundle at path.
type object struct {
	path string
	// bundle is the bundle path is, zero for a file.
	bundle bundle
}

func (o object) isBundle() bool { return o.bundle.own != "" }

// entryKind is what a walk of a bundle meets.
type entryKind int

const (
	// ownFolder, ownFile and ownLink are the bundle's own: a folder, a
	// file, its main executable among them, and a link.
	ownFolder entryKind = iota
	ownFile
	ownLink
	// codePart is a part in one of the bundle's code folders, which
	// codesign checks.
	codePart
	// otherPart is code elsewhere, which only Apple's notary service checks.
	otherPart
)

// entry is what a walk of a bundle meets, and what kind it is.
type entry struct {
	object
	d    fs.DirEntry
	kind entryKind
}

func (e entry) isPart() bool { return e.kind == codePart || e.kind == otherPart }

// said is what's said of top, the bundle verified or signed, where e, a part
// of a bundle in it, has the fault why: in codesign's words for a part it
// checks, a part's own seal broken being nested code modified; in press's,
// as Apple's notary service's rule, for code elsewhere.
func (e entry) said(top, why string) string {
	switch {
	case e.kind == otherPart && why == notSigned:
		return "unsigned code at " + e.path + ": Apple's notary service refuses it"
	case e.kind == otherPart:
		return "invalid code at " + e.path + ", " + why + ": Apple's notary service refuses it"
	case why == sealBroken:
		why = modified
	}
	return top + ": " + why + "\nIn subcomponent: " + e.path
}

// codeSeal begins what a seal holds of a part.
const codeSeal = "code "

// sealed is what a seal holds of e: a part whole, its signature among it;
// else its mode, and a file's contents or a link's target.
func (e entry) sealed() (string, error) {
	if !e.isPart() {
		return describe(e.path, e.d)
	}
	sum, err := treeSum(e.path)
	return codeSeal + sum, err
}

// sealOf is what a signature of o seals now: a file's build, as "", or each
// entry of a bundle's, by its path in it.
func sealOf(o object) (map[string]string, error) {
	if !o.isBundle() {
		sum, err := buildSum(o.path)
		return map[string]string{"": sum}, err
	}
	entries, err := walk(o.bundle)
	if err != nil {
		return nil, err
	}
	sealed := make(map[string]string, len(entries))
	for _, e := range entries {
		rel, err := filepath.Rel(o.path, e.path)
		if err != nil {
			return nil, err
		}
		if sealed[rel], err = e.sealed(); err != nil {
			return nil, err
		}
	}
	return sealed, nil
}

// partsOf are b's parts, as a walk of it meets them.
func partsOf(b bundle) ([]entry, error) {
	entries, err := walk(b)
	return slices.DeleteFunc(entries, func(e entry) bool { return !e.isPart() }), err
}

// walk is each entry in b, as a walk that follows no link meets it, but b's
// own signature and what's in a part.
func walk(b bundle) ([]entry, error) {
	var entries []entry
	err := filepath.WalkDir(b.path, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case path == b.path:
			return nil
		case path == b.own:
			return fs.SkipDir
		}
		e, err := b.entryAt(path, d)
		if err != nil {
			return err
		}
		entries = append(entries, e)
		if e.isPart() && d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	return entries, err
}

// entryAt is the entry d, at path in b.
func (b bundle) entryAt(path string, d fs.DirEntry) (entry, error) {
	switch {
	case d.Type()&fs.ModeSymlink != 0:
		return entry{path: path, d: d, kind: ownLink}, nil
	case d.IsDir():
		return b.folderAt(path, d)
	}
	return b.fileAt(path, d)
}

// folderAt is the folder d, at path in b: a bundle is a part, and any other
// folder in a code folder is a shape the Mac doesn't model.
func (b bundle) folderAt(path string, d fs.DirEntry) (entry, error) {
	nested, isBundle, err := bundleAt(path)
	e := entry{path: path, bundle: nested, d: d, kind: ownFolder}
	switch {
	case err != nil:
		return entry{}, err
	case isBundle && b.inCodeFolder(path):
		e.kind = codePart
	case isBundle:
		e.kind = otherPart
	case b.inCodeFolder(path):
		return entry{}, unmodelled(path, "a folder that's no bundle, in a folder of code")
	}
	return e, nil
}

// fileAt is the file d, at path in b: any file in a code folder is a part,
// but b's main executable, and so is code, or what's signed, elsewhere.
func (b bundle) fileAt(path string, d fs.DirEntry) (entry, error) {
	e := entry{path: path, d: d, kind: ownFile}
	switch {
	case path == b.main:
		return e, nil
	case b.inCodeFolder(path):
		e.kind = codePart
		return e, nil
	}
	built, err := ReadBuilt(path)
	if built.isCode() || built.Signature != nil {
		e.kind = otherPart
	}
	return e, err
}

// describe is the entry d at path as a seal holds it: its mode, and a
// file's contents' sha256 or a link's target.
func describe(path string, d fs.DirEntry) (string, error) {
	info, err := d.Info()
	if err != nil {
		return "", err
	}
	mode := info.Mode().String()
	switch {
	case d.Type()&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		return mode + " " + target, err
	case d.IsDir():
		return mode, nil
	}
	data, err := os.ReadFile(path)
	sum := sha256.Sum256(data)
	return mode + " " + hex.EncodeToString(sum[:]), err
}

// treeSum is the sha256 of all that's at path: a file, or a folder and every
// entry in it, as describe has each.
func treeSum(path string) (string, error) {
	sum := sha256.New()
	err := filepath.WalkDir(path, func(entry string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(path, entry)
		if err != nil {
			return err
		}
		described, err := describe(entry, d)
		_, _ = fmt.Fprintf(sum, "%s\x00%s\x00", rel, described)
		return err
	})
	return hex.EncodeToString(sum.Sum(nil)), err
}

// buildSum is the sha256 of the build of the binary at path, but its
// signature.
func buildSum(path string) (string, error) {
	b, err := ReadBuilt(path)
	if err != nil {
		return "", err
	}
	b.Signature = nil
	data, err := json.Marshal(b, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// bundle is a bundle as the Mac models it.
type bundle struct {
	path string
	// contents is the folder its parts are in: Contents, or a framework's
	// current version.
	contents string
	// own is its own signature's folder, which its seal leaves out and its
	// record is kept in; main its main executable, which its signature
	// covers.
	own, main string
	framework bool
}

// record is where what's known of the bundle is kept.
func (b bundle) record() string { return filepath.Join(b.own, "fake.json") }

// inCodeFolder reports whether path is in one of b's code folders.
func (b bundle) inCodeFolder(path string) bool {
	return slices.ContainsFunc(codeFolders(), func(folder string) bool {
		return strings.HasPrefix(path, filepath.Join(b.contents, folder)+string(filepath.Separator))
	})
}

// rootHolds reports whether b's root holds e as b's seal has it: Contents,
// or a framework's Versions and links.
func (b bundle) rootHolds(e fs.DirEntry) bool {
	if b.framework {
		return e.Name() == "Versions" || e.Type()&fs.ModeSymlink != 0
	}
	return e.Name() == "Contents"
}

// unsealed is what codesign says of b's root holding what b's seal leaves
// out.
func (b bundle) unsealed() string {
	if b.framework {
		return unsealedFramework
	}
	return unsealedApp
}

// The kinds of bundle the Mac models, by extension: those whose parts are
// in a Contents folder, and a framework.
func contentsBundles() []string { return []string{".app", ".appex", ".xpc", ".bundle"} }

// bundleAt is the bundle at path, and whether path is one: a folder named,
// in any case, as a kind of bundle the Mac models. A bundle the Mac can't
// read, of a kind or a shape it doesn't model, is an error, never a guess:
// any other folder named with an extension that holds an Info.plist where a
// bundle does is one.
func bundleAt(path string) (bundle, bool, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return bundle{}, false, nil //nolint:nilerr // what isn't a folder is no bundle
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case slices.Contains(contentsBundles(), ext):
		return contentsBundle(path)
	case ext == ".framework":
		return framework(path)
	case ext != "" && (exists(filepath.Join(path, "Contents", "Info.plist")) || exists(filepath.Join(path, "Resources", "Info.plist"))):
		return bundle{}, false, unmodelled(path, "a kind of bundle it doesn't simulate")
	}
	return bundle{}, false, nil
}

// contentsBundle is the bundle at path whose parts are in its Contents, its
// main executable in Contents/MacOS.
func contentsBundle(path string) (bundle, bool, error) {
	contents := filepath.Join(path, "Contents")
	if !isFolder(contents) {
		return bundle{}, false, unmodelled(path, "a bundle without a Contents folder")
	}
	name, err := executable(path, filepath.Join(contents, "Info.plist"))
	if err != nil {
		return bundle{}, false, err
	}
	return bundle{
		path:     path,
		contents: contents,
		own:      filepath.Join(contents, "_CodeSignature"),
		main:     filepath.Join(contents, "MacOS", name),
	}, true, nil
}

// framework is the framework at path: its parts in Versions/<version>,
// which Versions/Current links to by name, its main executable there.
func framework(path string) (bundle, bool, error) {
	current, err := os.Readlink(filepath.Join(path, "Versions", "Current"))
	if err != nil || !isFileName(current) {
		return bundle{}, false, unmodelled(path, "a framework without a Versions/Current link to a version's name")
	}
	version := filepath.Join(path, "Versions", current)
	if !isFolder(version) {
		return bundle{}, false, unmodelled(path, "a framework whose Versions/Current links to no version")
	}
	name, err := executable(path, filepath.Join(version, "Resources", "Info.plist"))
	if err != nil {
		return bundle{}, false, err
	}
	return bundle{
		path:      path,
		contents:  version,
		own:       filepath.Join(version, "_CodeSignature"),
		main:      filepath.Join(version, name),
		framework: true,
	}, true, nil
}

// executable is the name of the main executable of the bundle at path, as
// the Info.plist at plist names it, XML or JSON, else, where it names none,
// the bundle's. An Info.plist that's missing or can't be read, or names
// what's no file's name, is a bundle the Mac doesn't model.
func executable(path, plist string) (string, error) {
	rel, _ := filepath.Rel(path, plist)
	data, err := os.ReadFile(plist)
	if err != nil {
		return "", unmodelled(path, "a bundle without "+rel)
	}
	v, err := readPlist(string(data))
	switch {
	case err != nil:
		return "", unmodelled(path, "a bundle whose "+rel+" can't be read: "+err.Error())
	case v.kind != "dict":
		return "", unmodelled(path, "a bundle whose "+rel+" holds no dict")
	}
	name, named := v.dict["CFBundleExecutable"]
	switch {
	case !named:
		return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), nil
	case name.kind != "string" || !isFileName(name.text):
		return "", unmodelled(path, "a bundle whose "+rel+" names no file's name as its CFBundleExecutable")
	}
	return name.text, nil
}

// isFileName reports whether name names a file in a folder, and nothing
// beyond it.
func isFileName(name string) bool {
	return name != "" && name != "." && !strings.ContainsRune(name, filepath.Separator) && !strings.Contains(name, "..")
}

// isFolder reports whether path is a folder, not a link to one.
func isFolder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// resolves reports whether what's at path, followed where it's a link,
// is there.
func resolves(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// unmodelled is the error of a path whose shape the Mac doesn't model.
func unmodelled(path, why string) error {
	return fmt.Errorf("fakemac doesn't model %s: %s", path, why)
}

// recordOf is where what's known of path is kept: path itself for a file,
// in its own signature's folder for a bundle, and "" for a folder that's
// no bundle, of which nothing is known.
func recordOf(path string) (string, error) {
	b, isBundle, err := bundleAt(path)
	switch {
	case err != nil:
		return "", err
	case isBundle:
		return b.record(), nil
	case isFolder(path):
		return "", nil
	}
	return path, nil
}
