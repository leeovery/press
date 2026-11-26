package xcode

import (
	"context"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/shell"
)

// ArchiveArgs say what to archive, and how.
type ArchiveArgs struct {
	// Project and Scheme are what's archived, for a generic iOS device.
	Project, Scheme string
	// Path is the .xcarchive made.
	Path string
	// DerivedData is Xcode's derived data for the run; Packages its Swift
	// package cache, which outlives each run.
	DerivedData, Packages string
	// Version is the app's MARKETING_VERSION; Build its
	// CURRENT_PROJECT_VERSION.
	Version, Build string
	// Keychain is the signing keychain, which codesign is told by name, so
	// the archive can't take a key off the search list that the check never
	// tried.
	Keychain string
	// Key signs Xcode in to App Store Connect, to update the provisioning
	// profiles.
	Key config.ASCKey
}

// Archive archives a.Scheme into a.Path, streaming what xcodebuild says to
// the log.
func (x Tool) Archive(ctx context.Context, a ArchiveArgs) error {
	args := []string{
		"archive",
		"-project", a.Project,
		"-scheme", a.Scheme,
		"-configuration", "Release",
		"-destination", "generic/platform=iOS",
		"-archivePath", a.Path,
		"-derivedDataPath", a.DerivedData,
		"-clonedSourcePackagesDirPath", a.Packages,
		"MARKETING_VERSION=" + a.Version,
		"CURRENT_PROJECT_VERSION=" + a.Build,
		"OTHER_CODE_SIGN_FLAGS=$(inherited) --keychain " + shell.Quote(a.Keychain),
	}
	args = append(args, Auth(a.Key)...)
	c := x.command(append(args, "-quiet")...)
	c.Stream = true
	_, err := x.must(ctx, c, "archiving "+a.Scheme+" failed", "")
	return err
}

// ExportArgs say what to export, and how a failure is said.
type ExportArgs struct {
	// Archive is the .xcarchive exported; Options its ExportOptions plist,
	// which says where it goes; Out the folder xcodebuild writes into.
	Archive, Options, Out string
	// Key signs Xcode in to App Store Connect, for its cloud signing and
	// the upload.
	Key config.ASCKey
	// Why is press's words for the export, said where it fails; Fix how to
	// put that right, where the cloud signing's fix isn't the one, nor
	// Reused.
	Why, Fix string
	// Reused, where it's set, is how to put right an upload Apple refuses
	// as of a build number it has already.
	Reused string
}

// Export exports e.Archive as e.Options says: an .ipa into e.Out, or
// uploaded to App Store Connect.
func (x Tool) Export(ctx context.Context, e ExportArgs) error {
	args := append([]string{"-exportArchive", "-archivePath", e.Archive, "-exportOptionsPlist", e.Options, "-exportPath", e.Out}, Auth(e.Key)...)
	var known []knownFailure
	if e.Reused != "" {
		for _, says := range numberUsed {
			known = append(known, knownFailure{says, e.Reused})
		}
	}
	_, err := x.must(ctx, x.command(args...), e.Why, e.Fix, known...)
	return err
}

// Auth are xcodebuild's arguments that sign it in to App Store Connect with
// key, letting it update the provisioning profiles.
func Auth(key config.ASCKey) []string {
	return []string{
		"-allowProvisioningUpdates",
		"-authenticationKeyPath", key.Path,
		"-authenticationKeyID", key.KeyID,
		"-authenticationKeyIssuerID", key.Issuer,
	}
}
