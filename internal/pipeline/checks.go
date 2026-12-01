package pipeline

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/release"
	"github.com/leeovery/press/internal/version"
)

// Section is the section of press check's lines an item's findings are
// said in.
type Section int

// The sections, in the order press check says them.
const (
	// SectionMac is the Mac's, headed "the Mac".
	SectionMac Section = iota
	// SectionProject is the project's, headed with its name.
	SectionProject
)

// Scope is what's checked: the project, the zero Project outside one, and
// the blocks to run, whose items are checked.
type Scope struct {
	Project config.Project
	Blocks  []config.Block
	// Builds reports whether what's checked builds: a block of Blocks
	// builds, or the project has no process, so whatever builds it is a
	// block alone. Its checkout and worktree files are checked.
	Builds bool
}

// ScopeOf is p with blocks to run.
func ScopeOf(p config.Project, blocks []config.Block) Scope {
	return Scope{Project: p, Blocks: blocks, Builds: slices.ContainsFunc(blocks, process.Builds)}
}

// runs reports whether s runs any of blocks.
func (s Scope) runs(blocks ...config.Block) bool {
	return slices.ContainsFunc(s.Blocks, func(b config.Block) bool { return slices.Contains(blocks, b) })
}

// tools are git, which every block in a project runs, then the programs
// s's blocks run, each once; none where there are no blocks, outside a
// project.
func (s Scope) tools() []string {
	if len(s.Blocks) == 0 && !inProject(s) {
		return nil
	}
	needs := []string{"git"}
	for _, b := range s.Blocks {
		for _, tool := range tools(b, s.Project) {
			if !slices.Contains(needs, tool) {
				needs = append(needs, tool)
			}
		}
	}
	return needs
}

// CheckItem is one thing press check checks: Name says what, Applies
// whether it does for a scope, and Run checks it, returning the lines it
// says, or none where it only fails.
type CheckItem struct {
	Name    string
	Section Section
	Applies func(Scope) bool
	Run     func(context.Context, *job.Job) ([]job.Finding, error)
}

// Checks are the items press checks for s, in order: those of each block
// s runs, once each, and, in a project, its config.
func Checks(s Scope) []CheckItem {
	var applying []CheckItem
	for _, item := range checkItems(s) {
		if item.Applies(s) {
			applying = append(applying, item)
		}
	}
	return applying
}

func checkItems(s Scope) []CheckItem {
	return []CheckItem{
		{Name: "tools", Section: SectionMac, Applies: hasTools, Run: checkTools(s.tools())},
		{Name: "worktree files there", Section: SectionProject, Applies: hasIncludes, Run: checkIncludesThere},
		{Name: "keychain", Section: SectionMac, Applies: signs, Run: checkKeychain},
		{Name: "Developer ID", Section: SectionMac, Applies: signs, Run: checkDeveloperID},
		{Name: "trial signing", Section: SectionMac, Applies: signs, Run: checkTrialSigning},
		{Name: "notary", Section: SectionMac, Applies: running(config.BlockNotarise), Run: devid.CheckNotary},
		{Name: "App Store Mac", Section: SectionMac, Applies: running(config.BlockArchive), Run: appstore.CheckMac},
		{Name: "GOFLAGS", Section: SectionMac, Applies: buildsGo, Run: devid.CheckGoflags},
		{Name: "config", Section: SectionProject, Applies: inProject, Run: checkConfig},
		{Name: "App Store app", Section: SectionProject, Applies: running(config.BlockArchive, config.BlockTestFlight), Run: appstore.CheckApp},
		{Name: "checkout", Section: SectionProject, Applies: buildsProject, Run: checkCheckoutItem},
		{Name: "worktree files", Section: SectionProject, Applies: hasIncludes, Run: checkIncludes},
		{Name: "github", Section: SectionProject, Applies: inProjectRunning(config.BlockGitHubRelease, config.BlockTap), Run: checkGitHub(s)},
		{Name: "tap", Section: SectionProject, Applies: inProjectRunning(config.BlockTap), Run: release.CheckTap},
	}
}

func hasTools(s Scope) bool { return len(s.tools()) > 0 }

// checkGitHub checks, for s, origin names the GitHub repository the
// release is on: github-release uploads to it, and tap, without it, reads
// what it serves, but not of a pre-release, which the tap isn't told of.
func checkGitHub(s Scope) func(context.Context, *job.Job) ([]job.Finding, error) {
	if s.runs(config.BlockGitHubRelease) {
		return release.CheckGitHub
	}
	return func(ctx context.Context, j *job.Job) ([]job.Finding, error) {
		if version.Prerelease(j.Version) {
			return nil, nil
		}
		return release.CheckGitHub(ctx, j)
	}
}

// signs reports whether s signs: its sign block, or its build where an app
// is embedded, which the build signs.
func signs(s Scope) bool {
	return s.runs(config.BlockSign) || (s.runs(config.BlockBuild) && len(s.Project.Embedded()) > 0)
}

// running is whether a scope runs any of blocks.
func running(blocks ...config.Block) func(Scope) bool {
	return func(s Scope) bool { return s.runs(blocks...) }
}

// inProjectRunning is whether a scope is a project's, running any of
// blocks.
func inProjectRunning(blocks ...config.Block) func(Scope) bool {
	return func(s Scope) bool { return inProject(s) && s.runs(blocks...) }
}

func buildsGo(s Scope) bool {
	p := s.Project
	return s.runs(config.BlockBuild) && p.Binary != nil && p.Binary.Kind == config.BinaryKindGo
}

func inProject(s Scope) bool { return !s.Project.IsZero() }

func buildsProject(s Scope) bool { return inProject(s) && s.Builds }

func hasIncludes(s Scope) bool { return buildsProject(s) && len(s.Project.WorktreeInclude) > 0 }

// checkTools checks each of tools is on the PATH.
func checkTools(tools []string) func(context.Context, *job.Job) ([]job.Finding, error) {
	return func(_ context.Context, j *job.Job) ([]job.Finding, error) {
		var missing []string
		for _, tool := range tools {
			if _, found := j.Finder.Find(tool, j.Getenv("PATH")); !found {
				missing = append(missing, tool)
			}
		}
		switch len(missing) {
		case 0:
			return nil, nil
		case 1:
			return nil, failure.Failf("press needs %s, which isn't on the PATH", missing[0])
		}
		return nil, failure.Failf("press needs %s, which aren't on the PATH", strings.Join(missing, ", "))
	}
}

func checkKeychain(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	if err := j.Keychain.Unlock(ctx); err != nil {
		return nil, err
	}
	return []job.Finding{{Label: "signing keychain", Text: "opens, first on the search list"}}, nil
}

func checkDeveloperID(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	id, err := j.Keychain.One(ctx, j.Account.DeveloperID, j.Account.Team)
	if err != nil {
		return nil, err
	}
	_, holder, _ := strings.Cut(id.Name, ": ")
	return []job.Finding{{Label: "Developer ID", Text: holder}}, nil
}

func checkTrialSigning(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	id, err := j.Keychain.One(ctx, j.Account.DeveloperID, j.Account.Team)
	if err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp(j.Temp, "press-check-")
	if err != nil {
		return nil, fmt.Errorf("make a folder for a trial signing: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	if err := j.Keychain.TrySigning(ctx, id, scratch); err != nil {
		return nil, err
	}
	return []job.Finding{{Label: "codesign", Text: "signs with it, asking nothing"}}, nil
}

// checkConfig says what the config holds, and the commit it's read from,
// as is the template the tap is sent; and, for schema 2, its process, where
// it came from and each workflow's blocks, the tag and the bookkeeping.
func checkConfig(_ context.Context, j *job.Job) ([]job.Finding, error) {
	p := j.Project
	found := ConfigFindings(p, cmp.Or(j.Ref, "HEAD"), j.Commit)
	if p.Schema == 1 {
		return found, nil
	}
	found = append(found, ProcessFindings(j.Process, j.Home)...)
	return append(found, TagFindings(p, cmp.Or(j.Tag, p.Tag))...), nil
}

// ConfigFindings say p, read from ref, at commit, as press check says it:
// what it builds and ships; and, for schema 1, that its blocks run alone.
func ConfigFindings(p config.Project, ref, commit string) []job.Finding {
	found := []job.Finding{{Label: "config", Text: fmt.Sprintf("schema %d from %s, %s: %s", p.Schema, ref, gitrepo.Short(commit), p.Describe())}}
	if p.Schema == 1 {
		found = append(found, job.Finding{Label: "config", Text: "schema 1: its blocks run alone, as before; press run needs schema 2 (" + failure.Doc("reference/press-toml.md") + ")"})
	}
	return found
}

// ProcessFindings say proc, as press check says it: its name and where it
// came from, said from home as ~/, then each workflow's blocks.
func ProcessFindings(proc process.Process, home string) []job.Finding {
	from := proc.Name + ", from " + config.ShownPath(proc.Source, home)
	switch {
	case proc.IsZero():
		return []job.Finding{{Label: "process", Text: "none: press run has nothing to run"}}
	case proc.Name == "":
		from = "its own, from " + configFile
	}
	found := []job.Finding{{Label: "process", Text: from}}
	for _, w := range proc.Workflows {
		found = append(found, WorkflowFinding("  ", w.Name, w.Blocks))
	}
	return found
}

// WorkflowFinding says the workflow name and its blocks, its label indented
// by indent.
func WorkflowFinding(indent, name string, blocks []config.Block) job.Finding {
	return job.Finding{Label: indent + name, Text: config.JoinBlocks(blocks)}
}

// TagFindings say p's tag, tag, and its bookkeeping, as press check says
// them.
func TagFindings(p config.Project, tag string) []job.Finding {
	found := []job.Finding{{Label: "tag", Text: tag}}
	if len(p.Bookkeeping) > 0 {
		paths := make([]string, len(p.Bookkeeping))
		for i, b := range p.Bookkeeping {
			paths[i] = b.Path
		}
		found = append(found, job.Finding{Label: "bookkeeping", Text: strings.Join(paths, ", ")})
	}
	return found
}

// checkCheckoutItem checks the checkout as a build of HEAD would: not where
// a ref is to be built.
func checkCheckoutItem(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	if j.Ref != "" {
		return nil, nil
	}
	text, err := checkCheckout(ctx, j)
	if err != nil {
		return nil, err
	}
	return []job.Finding{{Label: "checkout", Text: text}}, nil
}

// checkIncludesThere refuses a worktree_include file missing from the
// checkout, or a link there that doesn't resolve from the worktree, before
// any item reads the checkout's build settings: such a file can set them, as a git-ignored
// xcconfig sets DEVELOPMENT_TEAM, so without it a later item would blame
// the settings it left unset.
func checkIncludesThere(_ context.Context, j *job.Job) ([]job.Finding, error) {
	for _, path := range j.Project.WorktreeInclude {
		info, err := includeInfo(j.Repo.Root, path)
		if err != nil {
			return nil, err
		}
		if err := checkResolves(j.Repo.Root, path, info); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func checkIncludes(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	for _, path := range j.Project.WorktreeInclude {
		if err := checkInclude(ctx, j, path); err != nil {
			return nil, err
		}
	}
	return []job.Finding{{Label: "worktree files", Text: strings.Join(j.Project.WorktreeInclude, ", ") + ", untracked and ignored"}}, nil
}
