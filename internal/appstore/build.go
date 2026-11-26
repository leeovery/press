package appstore

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/version"
	"github.com/leeovery/press/internal/work"
	"github.com/leeovery/press/internal/xcode"
)

// Build archives the app in the worktree, or a schema 1 project's in the
// checkout, at the version with the build's number, signed from the signing
// keychain; refuses, and removes, an archive that isn't what press asked
// for or that another key than the check's signed; and exports an .ipa
// beside it.
func Build(ctx context.Context, j *job.Job) error {
	p, w := j.Project, j.Work
	state, err := numbered(j)
	if err != nil {
		return err
	}
	dir := w.Tree
	if p.BuildInCheckout {
		dir = j.Repo.Root
	}
	bundle, err := bundleOf(ctx, j, dir)
	if err != nil {
		return err
	}
	id, err := j.Keychain.One(ctx, j.Account.Development, j.Account.Team)
	if err != nil {
		return err
	}
	x, number, archive := xcodebuild(j, dir), state.BuildNumber, archivePath(w.Dist, p)
	j.Log.Sayf("Archiving %s %s, build %s, from %s", p.Name, j.Version, number, j.Commit)
	err = x.Archive(ctx, xcode.ArchiveArgs{
		Project: p.Xcode.Project, Scheme: p.Xcode.Scheme,
		Path:        archive,
		DerivedData: w.Derived, Packages: w.Packages,
		Version: version.Plain(j.Version), Build: number,
		Keychain: j.Machine.Keychain,
		Key:      j.Account.ASC,
	})
	if err != nil {
		return err
	}
	want := xcode.App{BundleID: bundle, Version: version.Plain(j.Version), Build: number, Team: j.Account.Team}
	if err := checkArchive(ctx, j, archive, want, id); err != nil {
		discard(j, archive)
		return err
	}
	j.Log.Sayf("Archived %s", filepath.Base(archive))
	ipa, err := export(ctx, j, x, archive)
	if err != nil {
		return err
	}
	j.Log.Sayf("Exported %s", ipa)
	return nil
}

// numbered is the build's state, its number as the state has it from the
// start; one stamped now, and saved, where the state has none.
func numbered(j *job.Job) (work.State, error) {
	state, err := j.Work.Load()
	if err != nil || state.BuildNumber != "" {
		return state, err
	}
	state.BuildNumber = version.BuildNumber(j.Now())
	return state, j.Work.Save(state)
}

// bundleOf is the bundle ID of the app the build archives, its settings
// read in dir, where it archives: a worktree holds the commit's files and
// those it's given, not the checkout's others, which can set another.
func bundleOf(ctx context.Context, j *job.Job, dir string) (string, error) {
	s, err := settings(ctx, j, dir)
	if err != nil {
		return "", err
	}
	return bundleID(j.Project, s)
}

// discard removes the archive at archive, which press won't keep, and says
// so.
func discard(j *job.Job, archive string) {
	if err := os.RemoveAll(archive); err != nil {
		j.Log.Sayf("Couldn't remove %s, which press won't keep: %v", archive, err)
		return
	}
	j.Log.Sayf("Removed %s, which press won't keep", archive)
}

// checkArchive refuses the archive at archive where its app isn't want, or
// isn't signed with id, the identity the check tried.
func checkArchive(ctx context.Context, j *job.Job, archive string, want xcode.App, id keychain.Identity) error {
	info, err := xcode.ReadInfo(ctx, j.Runner, archive)
	if err != nil {
		return err
	}
	app, err := appIn(archive, info.App)
	if err != nil {
		return err
	}
	if err := checkArchived(filepath.Base(archive), info.App, want); err != nil {
		return err
	}
	return checkSigner(ctx, j, archive, app, id)
}

// checkArchived refuses got, the app the archive named holds, where it isn't
// want: its bundle ID, its version without a pre-release suffix, its build
// number and its team.
func checkArchived(name string, got, want xcode.App) error {
	var wrong []string
	for _, f := range []struct{ key, got, want string }{
		{"CFBundleIdentifier", got.BundleID, want.BundleID},
		{"CFBundleShortVersionString", got.Version, want.Version},
		{"CFBundleVersion", got.Build, want.Build},
		{"Team", got.Team, want.Team},
	} {
		if f.got != f.want {
			wrong = append(wrong, fmt.Sprintf("its %s is %s, not %s", f.key, cmp.Or(f.got, "missing"), f.want))
		}
	}
	if len(wrong) == 0 {
		return nil
	}
	return failure.Fail(
		name+" holds an app press didn't ask for: "+strings.Join(wrong, "; "),
		"the app's Info.plist takes its identifier, version and build number from $(PRODUCT_BUNDLE_IDENTIFIER), $(MARKETING_VERSION) and $(CURRENT_PROJECT_VERSION), which press archives with",
	)
}

// export exports an .ipa of the archive into the release, through the work
// folder's temp, and is its name.
func export(ctx context.Context, j *job.Job, x xcode.Tool, archive string) (string, error) {
	w, name := j.Work, filepath.Base(archive)
	options := filepath.Join(w.Temp, "ExportOptions-export.plist")
	opts := xcode.Options{Team: j.Account.Team, InternalOnly: internalOnly(j.Project), Destination: xcode.DestinationExport}
	if err := os.WriteFile(options, opts.Plist(), 0o600); err != nil {
		return "", fmt.Errorf("write the ExportOptions: %w", err)
	}
	out := filepath.Join(w.Temp, "out")
	if err := x.Export(ctx, xcode.ExportArgs{Archive: archive, Options: options, Out: out, Key: j.Account.ASC, Why: "exporting " + name + " failed"}); err != nil {
		return "", err
	}
	ipas, err := filepath.Glob(filepath.Join(out, "*.ipa"))
	if err != nil || len(ipas) != 1 {
		return "", failure.Fail(fmt.Sprintf("exporting %s left %d .ipa files in %s, not one", name, len(ipas), out), "")
	}
	ipa := filepath.Base(ipas[0])
	if err := os.Rename(ipas[0], filepath.Join(w.Dist, ipa)); err != nil {
		return "", fmt.Errorf("keep %s: %w", ipa, err)
	}
	return ipa, emptied(w.Temp)
}

// internalOnly reports whether p's builds are for internal testing alone.
func internalOnly(p config.Project) bool {
	return p.Outputs.TestFlight != nil && p.Outputs.TestFlight.InternalOnly
}
