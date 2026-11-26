// Package pipeline is a project's pipeline as data: the steps of its route
// and the items press check checks, and the verbs that run them, check,
// prepare, a step alone and upload, each holding the work folder while it
// changes it.
package pipeline

import (
	"context"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/job"
)

// Verb is a step's verb, as press's command line names it.
type Verb string

// The verbs a step can be.
const (
	VerbBuild    Verb = "build"
	VerbSign     Verb = "sign"
	VerbNotarise Verb = "notarise"
	VerbStaple   Verb = "staple"
	VerbVerify   Verb = "verify"
	VerbPackage  Verb = "package"
	VerbSum      Verb = "sum"
	VerbKeep     Verb = "keep"
)

// Step is one step of a pipeline: its verb, what it does, whether run alone
// it needs the check items first, and what runs it.
type Step struct {
	Verb           Verb
	Does           string
	NeedsPreflight func(config.Project) bool
	Run            job.StepFunc
}

// Plan is the steps of p's route, in the order prepare runs them.
func Plan(p config.Project) []Step {
	if p.Route() == config.RouteAppStore {
		return appStoreSteps()
	}
	return developerIDSteps()
}

func developerIDSteps() []Step {
	return []Step{
		{Verb: VerbBuild, Does: "build each app and binary in a worktree of the commit", NeedsPreflight: hasEmbedded, Run: inTree(buildDeveloperID)},
		{Verb: VerbSign, Does: "sign each app inside out, then each Mac binary", NeedsPreflight: never, Run: devid.Sign},
		{Verb: VerbNotarise, Does: "send what ships to Apple's notary service and wait for its verdict", NeedsPreflight: never, Run: devid.Notarise},
		{Verb: VerbStaple, Does: "staple Apple's ticket to each app that ships", NeedsPreflight: never, Run: devid.Staple},
		{Verb: VerbVerify, Does: "check signatures, versions, tickets and Gatekeeper", NeedsPreflight: never, Run: verifyBuilt},
		{Verb: VerbPackage, Does: "make the archives and check them unpacked", NeedsPreflight: never, Run: packageArchives},
		{Verb: VerbSum, Does: "write the SHA-256 sums", NeedsPreflight: never, Run: devid.Sum},
		{Verb: VerbKeep, Does: "keep the release with its commit, pruning old ones", NeedsPreflight: never, Run: devid.Keep},
	}
}

func appStoreSteps() []Step {
	return []Step{
		{Verb: VerbBuild, Does: "archive in a worktree of the commit, signed from the signing keychain, and export an .ipa", NeedsPreflight: always, Run: inTree(appstore.Build)},
		{Verb: VerbKeep, Does: "keep the archive and the .ipa with their commit", NeedsPreflight: never, Run: appstore.Keep},
	}
}

// folderSteps are the steps that, given a folder, sign or verify the parts
// found there in place of what's built.
func folderSteps() map[Verb]job.StepFunc {
	return map[Verb]job.StepFunc{VerbSign: devid.SignFolder, VerbVerify: devid.VerifyFolder}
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

// hasEmbedded is a project with an app that ships in its binaries, which
// the build signs, so needs the keychain checked first.
func hasEmbedded(p config.Project) bool { return len(p.Embedded()) > 0 }

func always(config.Project) bool { return true }

func never(config.Project) bool { return false }
