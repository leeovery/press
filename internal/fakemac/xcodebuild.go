package fakemac

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
)

// appType is an app target's PRODUCT_TYPE.
const appType = "com.apple.product-type.application"

// uploadedAt is when Xcode uploads an archive, as it records it.
const uploadedAt = "2026-11-26T09:45:00Z"

// Xcode is what xcodebuild finds and makes: Xcode itself, the projects it
// reads where it runs, the App Store Connect key's access, and what it
// uploaded.
type Xcode struct {
	// Version is what xcodebuild -version prints; "" where only the Command
	// Line Tools are installed, with which every xcodebuild fails.
	Version string
	// Projects are the Xcode projects xcodebuild reads, by their path in the
	// folder it runs in, where that folder holds them.
	Projects map[string]*Project
	// Signer, where it's set, is the identity an archive is signed with in
	// place of the Apple Development identity of its team in the keychain
	// OTHER_CODE_SIGN_FLAGS names, as a namesake in another keychain can be.
	Signer *Identity
	// AppManager is an App Store Connect key with App Manager access alone,
	// with which Xcode's cloud signing can't make the distribution
	// certificate an export needs.
	AppManager bool
	// UploadRefused, where it's set, is what an upload says as App Store
	// Connect refuses it.
	UploadRefused string
	// Uploads are the archives uploaded, in order.
	Uploads []Upload
}

// Project is an Xcode project: its schemes, and the targets each builds.
type Project struct {
	Schemes []string
	Targets []Target
}

// Target is one of a project's targets, as its Release build settings have
// it.
type Target struct {
	Name string
	// Type is its PRODUCT_TYPE.
	Type string
	// BundleID is its PRODUCT_BUNDLE_IDENTIFIER; Version its
	// MARKETING_VERSION.
	BundleID, Version string
	// Team is its DEVELOPMENT_TEAM. TeamFile, where it's given, is the file
	// in the folder xcodebuild runs in that sets it in Team's place, as a
	// gitignored xcconfig does: without that file, the target has none.
	Team, TeamFile string
	// Build, where it's given, is the CFBundleVersion its Info.plist sets
	// itself, whatever CURRENT_PROJECT_VERSION is.
	Build string
}

// Upload is an archive uploaded: what its app is, and whether it's for
// internal testing alone.
type Upload struct {
	BundleID, Version, Build string
	InternalOnly             bool
}

// newXcode is Xcode 26.1, reading Ferry's project: one scheme building one
// app, com.example.ferry, its team set by Config/Local.xcconfig.
func newXcode() *Xcode {
	return &Xcode{
		Version: "Xcode 26.1\nBuild version 17B55",
		Projects: map[string]*Project{"Ferry.xcodeproj": {
			Schemes: []string{"Ferry"},
			Targets: []Target{{Name: "Ferry", Type: appType, BundleID: "com.example.ferry", Version: "1.2", TeamFile: "Config/Local.xcconfig"}},
		}},
	}
}

// xcodeError is a failure of xcodebuild's: the code it exits with, and what
// it says.
type xcodeError struct {
	code int
	said string
}

func (e *xcodeError) Error() string { return e.said }

// xcodeFailed is the run err, met simulating xcodebuild, comes to.
func xcodeFailed(err error) runner.Result {
	if e, isXcode := errors.AsType[*xcodeError](err); isXcode {
		return failed(e.code, e.said)
	}
	return failed(1, "fakemac: "+err.Error())
}

// xcodebuild simulates xcodebuild: -version, -list, -showBuildSettings,
// archive and -exportArchive, in the folder it runs in.
func (m *Mac) xcodebuild(c runner.Command) runner.Result {
	x, args := m.Xcode, c.Args
	switch {
	case x.Version == "":
		return failed(1, "xcode-select: error: tool 'xcodebuild' requires Xcode, but active developer directory '/Library/Developer/CommandLineTools' is a command line tools instance")
	case slices.Equal(args, []string{"-version"}):
		return ok(x.Version + "\n")
	case len(args) == 4 && slices.Equal(args[:3], []string{"-list", "-json", "-project"}):
		return x.list(c.Dir, args[3])
	case len(args) == 8 && args[0] == "-showBuildSettings" && args[1] == "-json" && args[2] == "-project" && args[4] == "-scheme" && args[6] == "-configuration" && args[7] == "Release":
		return x.showSettings(c.Dir, args[3], args[5])
	case len(args) > 0 && args[0] == "archive":
		return m.archive(c)
	case len(args) > 0 && args[0] == "-exportArchive":
		return m.exportArchive(c)
	}
	return m.unexpected(c)
}

// project is the project at path in dir, refused as xcodebuild refuses it
// where dir doesn't hold it.
func (x *Xcode) project(dir, path string) (*Project, error) {
	p, known := x.Projects[path]
	if !known || !isFolder(filepath.Join(dir, path)) {
		return nil, &xcodeError{66, "xcodebuild: error: '" + path + "' does not exist."}
	}
	return p, nil
}

// scheme is the project at path in dir, holding scheme.
func (x *Xcode) scheme(dir, path, scheme string) (*Project, error) {
	p, err := x.project(dir, path)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(p.Schemes, scheme) {
		name := strings.TrimSuffix(filepath.Base(path), ".xcodeproj")
		return nil, &xcodeError{65, fmt.Sprintf(`xcodebuild: error: The project named %q does not contain a scheme named %q. The "-list" option can be used to find the names of the schemes in the project.`, name, scheme)}
	}
	return p, nil
}

func (x *Xcode) list(dir, path string) runner.Result {
	p, err := x.project(dir, path)
	if err != nil {
		return xcodeFailed(err)
	}
	var targets []string
	for _, t := range p.Targets {
		targets = append(targets, t.Name)
	}
	listed := map[string]any{"project": map[string]any{
		"configurations": []string{"Debug", "Release"},
		"name":           strings.TrimSuffix(filepath.Base(path), ".xcodeproj"),
		"schemes":        p.Schemes,
		"targets":        targets,
	}}
	return printJSON(listed)
}

func (x *Xcode) showSettings(dir, path, scheme string) runner.Result {
	p, err := x.scheme(dir, path, scheme)
	if err != nil {
		return xcodeFailed(err)
	}
	var targets []any
	for _, t := range p.Targets {
		targets = append(targets, map[string]any{"action": "build", "target": t.Name, "buildSettings": t.settings(dir)})
	}
	return printJSON(targets)
}

// settings are t's Release build settings, its team read in dir.
func (t Target) settings(dir string) map[string]string {
	return map[string]string{
		"CONFIGURATION":             "Release",
		"DEVELOPMENT_TEAM":          t.team(dir),
		"MARKETING_VERSION":         t.Version,
		"PRODUCT_BUNDLE_IDENTIFIER": t.BundleID,
		"PRODUCT_NAME":              t.Name,
		"PRODUCT_TYPE":              t.Type,
		"TARGET_NAME":               t.Name,
	}
}

// team is t's DEVELOPMENT_TEAM, as its TeamFile in dir sets it where it has
// one.
func (t Target) team(dir string) string {
	if t.TeamFile == "" {
		return t.Team
	}
	data, err := os.ReadFile(filepath.Join(dir, t.TeamFile))
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		if key, value, set := strings.Cut(line, "="); set && strings.TrimSpace(key) == "DEVELOPMENT_TEAM" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// app is the project's app target.
func (p *Project) app() (Target, bool) {
	i := slices.IndexFunc(p.Targets, func(t Target) bool { return t.Type == appType })
	if i < 0 {
		return Target{}, false
	}
	return p.Targets[i], true
}

// invocation is an archive's or an export's arguments: each flag's value,
// the switches given, and the build settings it sets.
type invocation struct {
	flags    map[string]string
	switches []string
	settings map[string]string
}

// readInvocation reads args, refusing an argument xcodebuild's archive and
// export as press runs them don't take.
func readInvocation(args []string) (invocation, bool) {
	valued := []string{
		"-project", "-scheme", "-configuration", "-destination", "-archivePath", "-derivedDataPath",
		"-clonedSourcePackagesDirPath", "-exportOptionsPlist", "-exportPath",
		"-authenticationKeyPath", "-authenticationKeyID", "-authenticationKeyIssuerID",
	}
	inv := invocation{flags: map[string]string{}, settings: map[string]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch key, value, isSetting := strings.Cut(arg, "="); {
		case slices.Contains(valued, arg) && i+1 < len(args):
			inv.flags[arg] = args[i+1]
			i++
		case arg == "-allowProvisioningUpdates" || arg == "-quiet":
			inv.switches = append(inv.switches, arg)
		case isSetting && !strings.HasPrefix(arg, "-"):
			inv.settings[key] = value
		default:
			return invocation{}, false
		}
	}
	return inv, true
}

// signsIn refuses inv where Xcode can't sign in to App Store Connect with a
// key, as press always has it, to update the provisioning profiles.
func (inv invocation) signsIn() error {
	path := inv.flags["-authenticationKeyPath"]
	if !slices.Contains(inv.switches, "-allowProvisioningUpdates") || inv.flags["-authenticationKeyID"] == "" || inv.flags["-authenticationKeyIssuerID"] == "" {
		return &xcodeError{65, "fakemac: xcodebuild signs in to App Store Connect with a key press gives it, -allowProvisioningUpdates and -authenticationKey*, which it wasn't given"}
	}
	if !isFile(path) {
		return &xcodeError{65, "xcodebuild: error: Unable to read the authentication key at " + path}
	}
	return nil
}

func (m *Mac) archive(c runner.Command) runner.Result {
	inv, read := readInvocation(c.Args[1:])
	if !read || inv.flags["-configuration"] != "Release" || inv.flags["-destination"] != "generic/platform=iOS" || inv.flags["-archivePath"] == "" {
		return m.unexpected(c)
	}
	if err := m.archiveIn(c.Dir, inv); err != nil {
		return xcodeFailed(err)
	}
	return ok("")
}

// archiveIn archives in dir what inv asks for, signed as Xcode would sign
// it.
func (m *Mac) archiveIn(dir string, inv invocation) error {
	p, err := m.Xcode.scheme(dir, inv.flags["-project"], inv.flags["-scheme"])
	if err != nil {
		return err
	}
	app, found := p.app()
	if !found {
		return &xcodeError{65, "error: the scheme " + inv.flags["-scheme"] + " builds no app to archive"}
	}
	team := app.team(dir)
	if team == "" {
		return &xcodeError{65, fmt.Sprintf("error: Signing for %q requires a development team. Select a development team in the Signing & Capabilities editor. (in target '%s' from project '%s')", app.Name, app.Name, app.Name)}
	}
	if err := inv.signsIn(); err != nil {
		return err
	}
	signer, err := m.archiveSigner(inv.settings["OTHER_CODE_SIGN_FLAGS"], team)
	if err != nil {
		return err
	}
	for _, folder := range []string{inv.flags["-derivedDataPath"], inv.flags["-clonedSourcePackagesDirPath"]} {
		if folder != "" {
			if err := os.MkdirAll(folder, 0o755); err != nil {
				return err
			}
		}
	}
	return WriteArchive(inv.flags["-archivePath"], Archive{
		Name:     app.Name,
		BundleID: app.BundleID,
		Version:  cmp.Or(inv.settings["MARKETING_VERSION"], app.Version),
		Build:    cmp.Or(app.Build, inv.settings["CURRENT_PROJECT_VERSION"], "1"),
		Team:     team,
		Signer:   signer,
	})
}

// archiveSigner is the identity Xcode signs an archive for team with: the
// Signer set, else the one Apple Development identity of team in the
// keychain flags name with --keychain, else in the first keychain on the
// search list holding one.
func (m *Mac) archiveSigner(flags, team string) (Identity, error) {
	if m.Xcode.Signer != nil {
		return *m.Xcode.Signer, nil
	}
	keychains := m.Keychain.SearchList
	if words, err := shell.Split(flags); err == nil {
		if i := slices.Index(words, "--keychain"); i >= 0 && i+1 < len(words) {
			keychains = []string{words[i+1]}
		}
	}
	for _, k := range keychains {
		for _, id := range m.Keychain.in(k) {
			if strings.HasPrefix(id.Name, "Apple Development: ") && id.Team == team {
				return id, nil
			}
		}
	}
	return Identity{}, &xcodeError{65, fmt.Sprintf(`error: No signing certificate "iOS Development" found: No "iOS Development" signing certificate matching team ID %q with a private key was found.`, team)}
}

// Archive is what an .xcarchive holds: its app's name, bundle ID, version
// and build number, the team it's signed for and the identity it's signed
// with, the SDK it's built with, as DTPlatformName names it, iphoneos where
// it's unset, and the build number Xcode uploaded it as, "" where it
// hasn't.
type Archive struct {
	Name, BundleID, Version, Build, Team string
	Signer                               Identity
	Platform                             string
	Uploaded                             string
}

// WriteArchive writes the archive a at path, as xcodebuild archive makes
// one: its Info.plist, and its app, flat as an iOS app is, signed by
// a.Signer, carrying its certificates.
func WriteArchive(path string, a Archive) error {
	app := filepath.Join(path, "Products", "Applications", a.Name+".app")
	if err := os.MkdirAll(filepath.Join(app, "_CodeSignature"), 0o755); err != nil {
		return err
	}
	info := map[string]any{
		"CFBundleExecutable": a.Name, "CFBundleIdentifier": a.BundleID, "CFBundleShortVersionString": a.Version, "CFBundleVersion": a.Build,
		"DTPlatformName": cmp.Or(a.Platform, "iphoneos"),
	}
	if err := WritePlist(filepath.Join(app, "Info.plist"), info); err != nil {
		return err
	}
	if err := WriteBuilt(filepath.Join(app, a.Name), Built{Archs: []string{"arm64"}}); err != nil {
		return err
	}
	certs, err := certificatesOf(a.Signer)
	if err != nil {
		return err
	}
	sig := AppSignature{Signature: Signature{Identifier: a.BundleID, Authority: a.Signer.Name, Team: a.Signer.Team}, Certificates: certs}
	if err := writeJSON(appRecord(app), sig); err != nil {
		return err
	}
	info = map[string]any{
		"ApplicationProperties": map[string]any{
			"ApplicationPath":            "Applications/" + a.Name + ".app",
			"Architectures":              []string{"arm64"},
			"CFBundleIdentifier":         a.BundleID,
			"CFBundleShortVersionString": a.Version,
			"CFBundleVersion":            a.Build,
			"SigningIdentity":            a.Signer.Name,
			"Team":                       a.Team,
		},
		"ArchiveVersion": 2,
		"CreationDate":   "2026-11-26T09:30:00Z",
		"Name":           a.Name,
		"SchemeName":     a.Name,
	}
	if a.Uploaded != "" {
		info["Distributions"] = []any{uploadOf(a.Uploaded)}
	}
	return WritePlist(filepath.Join(path, "Info.plist"), info)
}

// uploadOf is the distribution Xcode records in an archive as it uploads
// its build number.
func uploadOf(number string) map[string]any {
	return map[string]any{
		"destination":         "upload",
		"uploadEvent":         map[string]any{"date": uploadedAt, "state": "success"},
		"uploadedBuildNumber": number,
	}
}

func (m *Mac) exportArchive(c runner.Command) runner.Result {
	inv, read := readInvocation(c.Args[1:])
	if !read || inv.flags["-archivePath"] == "" || inv.flags["-exportOptionsPlist"] == "" || inv.flags["-exportPath"] == "" {
		return m.unexpected(c)
	}
	if err := m.export(c.Env, inv); err != nil {
		return xcodeFailed(err)
	}
	return ok("")
}

// export exports the archive inv names, as its ExportOptions say, xcodebuild
// running with env.
func (m *Mac) export(env []string, inv invocation) error {
	archive, out := inv.flags["-archivePath"], inv.flags["-exportPath"]
	info, err := readArchive(archive)
	if err != nil {
		return err
	}
	options, err := readOptions(inv.flags["-exportOptionsPlist"])
	if err != nil {
		return err
	}
	if err := inv.signsIn(); err != nil {
		return err
	}
	if at, found := m.Find("rsync", pathOf(env)); !found || at != "/usr/bin/rsync" {
		return &xcodeError{70, "error: exportArchive: Copy failed"}
	}
	if m.Xcode.AppManager {
		return &xcodeError{70, "error: exportArchive: Cloud signing permission error\nError Domain=IDEDistributionSigningAssetStepErrorDomain Code=0 \"Cloud signing permission error\" UserInfo={NSLocalizedDescription=Cloud signing permission error, NSLocalizedRecoverySuggestion=You haven't been given access to cloud-managed distribution certificates. Please contact your team's Account Holder or an Admin.}"}
	}
	props := dictOf(info["ApplicationProperties"])
	name := strings.TrimSuffix(filepath.Base(textOf(props["ApplicationPath"])), ".app")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "Packaging.log"), []byte("fakemac: packaged "+name+"\n"), 0o644); err != nil {
		return err
	}
	switch options.destination {
	case "export":
		return writeJSON(filepath.Join(out, name+".ipa"), props)
	case "upload":
		return m.upload(archive, info, options)
	}
	return &xcodeError{65, "error: exportArchive: fakemac doesn't model the destination " + options.destination}
}

// upload sends the archive whose Info.plist says info to App Store Connect,
// recording the upload in its Info.plist, as Xcode does.
func (m *Mac) upload(archive string, info map[string]any, options exportOptions) error {
	if m.Xcode.UploadRefused != "" {
		return &xcodeError{70, m.Xcode.UploadRefused}
	}
	props := dictOf(info["ApplicationProperties"])
	number := textOf(props["CFBundleVersion"])
	m.Xcode.Uploads = append(m.Xcode.Uploads, Upload{
		BundleID: textOf(props["CFBundleIdentifier"]), Version: textOf(props["CFBundleShortVersionString"]), Build: number,
		InternalOnly: options.internalOnly,
	})
	distributions, _ := info["Distributions"].([]any)
	info["Distributions"] = append(distributions, uploadOf(number))
	return WritePlist(filepath.Join(archive, "Info.plist"), info)
}

// readArchive is what the archive at path's Info.plist says, as JSON, which
// the Mac writes archives' in.
func readArchive(path string) (map[string]any, error) {
	data, err := os.ReadFile(filepath.Join(path, "Info.plist"))
	if err != nil {
		return nil, &xcodeError{65, "error: exportArchive: archive not found at path '" + path + "'"}
	}
	var info map[string]any
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("doesn't model an archive whose Info.plist isn't JSON, as %s's: %w", path, err)
	}
	return info, nil
}

// exportOptions are what an export's ExportOptions say: where it goes, and
// whether it's for internal testing alone.
type exportOptions struct {
	destination  string
	internalOnly bool
}

// readOptions reads the ExportOptions plist at path, refusing a method
// other than App Store Connect's.
func readOptions(path string) (exportOptions, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return exportOptions{}, &xcodeError{65, "error: exportArchive: exportOptionsPlist error for key 'method': expected one of {}, but no value was provided"}
	}
	v, err := readPlist(string(data))
	if err != nil || v.kind != "dict" {
		return exportOptions{}, &xcodeError{65, "error: exportArchive: the exportOptionsPlist at " + path + " can't be read"}
	}
	if method := v.dict["method"]; method.text != "app-store-connect" {
		return exportOptions{}, &xcodeError{65, "error: exportArchive: fakemac doesn't model the method " + method.text}
	}
	return exportOptions{destination: v.dict["destination"].text, internalOnly: v.dict["testFlightInternalTestingOnly"].kind == "true"}, nil
}

// pathOf is the PATH env gives a command, "" where it gives none.
func pathOf(env []string) string {
	path := ""
	for _, kv := range env {
		if value, isPath := strings.CutPrefix(kv, "PATH="); isPath {
			path = value
		}
	}
	return path
}

// printJSON is a run that printed v as JSON.
func printJSON(v any) runner.Result {
	data, err := json.Marshal(v, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return failed(1, "fakemac: "+err.Error())
	}
	return ok(string(data) + "\n")
}

// writeJSON writes v at path as JSON.
func writeJSON(path string, v any) error {
	data, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func dictOf(v any) map[string]any {
	d, _ := v.(map[string]any)
	return d
}

func textOf(v any) string {
	s, _ := v.(string)
	return s
}

// isFile reports whether path is a file.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
