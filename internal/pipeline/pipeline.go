// Package pipeline runs a project's blocks: the block table, each block's
// run and whether it holds the work folder, and the check items each block
// needs; press run of a workflow of the project's process, a block alone,
// and press check, each holding the work folder while it changes it. A
// rebuild of a tag runs its process's build workflow.
package pipeline

import (
	"context"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/release"
)

// Step is a block as press runs it: what runs it, and whether it holds the
// work folder while it runs. A block that publishes holds none: what builds
// a tag again holds it itself.
type Step struct {
	Block config.Block
	Run   job.StepFunc
	Holds bool
}

// Steps are the blocks press has, github-release and testflight building a
// tag again with rebuild where what's kept doesn't fit it.
func Steps(rebuild job.StepFunc) []Step {
	return []Step{
		{Block: config.BlockBuild, Run: inTree(buildDeveloperID), Holds: true},
		{Block: config.BlockSign, Run: devid.Sign, Holds: true},
		{Block: config.BlockNotarise, Run: devid.Notarise, Holds: true},
		{Block: config.BlockStaple, Run: devid.Staple, Holds: true},
		{Block: config.BlockVerify, Run: verifyBuilt, Holds: true},
		{Block: config.BlockPackage, Run: packageArchives, Holds: true},
		{Block: config.BlockSum, Run: devid.Sum, Holds: true},
		{Block: config.BlockKeep, Run: keep, Holds: true},
		{Block: config.BlockArchive, Run: inTree(appstore.Build), Holds: true},
		{Block: config.BlockGitHubRelease, Run: func(ctx context.Context, j *job.Job) error { return release.Upload(ctx, j, rebuild) }},
		{Block: config.BlockTap, Run: release.Tap},
		{Block: config.BlockTestFlight, Run: func(ctx context.Context, j *job.Job) error { return appstore.Upload(ctx, j, rebuild) }},
	}
}

// folderSteps are the blocks that, given a folder, sign or verify the parts
// found there in place of what's built.
func folderSteps() map[config.Block]job.StepFunc {
	return map[config.Block]job.StepFunc{config.BlockSign: devid.SignFolder, config.BlockVerify: devid.VerifyFolder}
}

func buildDeveloperID(ctx context.Context, j *job.Job) error {
	return devid.Build(ctx, j, devid.Embed)
}

func verifyBuilt(ctx context.Context, j *job.Job) error {
	return devid.Verify(ctx, j, devid.CheckBinary)
}

func packageArchives(ctx context.Context, j *job.Job) error {
	return devid.Package(ctx, j, verifyArchive)
}

func verifyArchive(ctx context.Context, j *job.Job, unpacked string, a config.Archive) error {
	return devid.VerifyArchive(ctx, j, unpacked, a, devid.CheckBinary)
}

// keep keeps what's built by its route's rule: an App Store project's
// archive and .ipa, any other's archives and sums.
func keep(ctx context.Context, j *job.Job) error {
	if j.Project.Route() == config.RouteAppStore {
		return appstore.Keep(ctx, j)
	}
	return devid.Keep(ctx, j)
}

// tools are the programs block runs for p, which must be on the PATH.
func tools(b config.Block, p config.Project) []string {
	switch b {
	case config.BlockBuild:
		switch {
		case p.Binary == nil:
		case p.Binary.Kind == config.BinaryKindGo:
			return []string{"go"}
		default:
			return []string{"lipo"}
		}
	case config.BlockSign:
		return []string{"codesign", "security"}
	case config.BlockNotarise, config.BlockStaple:
		return []string{"xcrun"}
	case config.BlockVerify:
		return []string{"codesign", "xcrun", "spctl", "xattr", "ditto"}
	case config.BlockPackage:
		return []string{"tar", "ditto", "plutil"}
	case config.BlockGitHubRelease, config.BlockTap:
		return []string{"gh"}
	case config.BlockArchive:
		return []string{"xcodebuild", "xcrun", "security", "codesign", "plutil"}
	case config.BlockTestFlight:
		return []string{"xcodebuild", "plutil"}
	case config.BlockSum, config.BlockKeep:
	}
	return nil
}
