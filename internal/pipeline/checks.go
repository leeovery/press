package pipeline

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/release"
)

// Block is the block of press check's lines an item's findings are said
// in.
type Block int

// The blocks, in the order press check says them.
const (
	// BlockMac is the Mac's, headed "the Mac".
	BlockMac Block = iota
	// BlockProject is the project's, headed with its name.
	BlockProject
)

// CheckItem is one thing press check checks: Name says what, Applies
// whether it does for a project (the zero Project outside one), and Run
// checks it, returning the lines it says, or none where it only fails.
type CheckItem struct {
	Name    string
	Block   Block
	Applies func(config.Project) bool
	Run     func(context.Context, *job.Job) ([]job.Finding, error)
}

// Checks are the items press check checks for p, the zero Project outside
// a project, in order.
func Checks(p config.Project) []CheckItem {
	var applying []CheckItem
	for _, item := range checkItems() {
		if item.Applies(p) {
			applying = append(applying, item)
		}
	}
	return applying
}

func checkItems() []CheckItem {
	return []CheckItem{
		{Name: "tools", Block: BlockMac, Applies: always, Run: checkTools},
		{Name: "keychain", Block: BlockMac, Applies: developerIDOrNone, Run: checkKeychain},
		{Name: "Developer ID", Block: BlockMac, Applies: developerIDOrNone, Run: checkDeveloperID},
		{Name: "trial signing", Block: BlockMac, Applies: developerIDOrNone, Run: checkTrialSigning},
		{Name: "notary", Block: BlockMac, Applies: developerIDOrNone, Run: devid.CheckNotary},
		{Name: "App Store Mac", Block: BlockMac, Applies: isAppStore, Run: appstore.CheckMac},
		{Name: "GOFLAGS", Block: BlockMac, Applies: hasGoBinary, Run: devid.CheckGoflags},
		{Name: "config", Block: BlockProject, Applies: inProject, Run: checkConfig},
		{Name: "App Store app", Block: BlockProject, Applies: isAppStore, Run: appstore.CheckApp},
		{Name: "checkout", Block: BlockProject, Applies: inProject, Run: checkCheckoutItem},
		{Name: "worktree files", Block: BlockProject, Applies: hasIncludes, Run: checkIncludes},
		{Name: "tap", Block: BlockProject, Applies: hasTap, Run: release.CheckTap},
	}
}

func developerIDOrNone(p config.Project) bool {
	return p.IsZero() || p.Route() == config.RouteDeveloperID
}

func isAppStore(p config.Project) bool { return !p.IsZero() && p.Route() == config.RouteAppStore }

func inProject(p config.Project) bool { return !p.IsZero() }

func hasGoBinary(p config.Project) bool {
	return p.Binary != nil && p.Binary.Kind == config.BinaryKindGo
}

func hasIncludes(p config.Project) bool { return len(p.WorktreeInclude) > 0 }

func hasTap(p config.Project) bool { return p.Outputs.Tap() != nil }

// tools are the programs a project's route runs, which must be on the PATH.
func tools(p config.Project) []string {
	if isAppStore(p) {
		return []string{"xcodebuild", "xcrun", "security", "codesign", "plutil", "git"}
	}
	needs := []string{"codesign", "xcrun", "ditto", "tar", "plutil", "spctl", "xattr", "security", "git", "gh"}
	switch {
	case p.Binary == nil:
	case p.Binary.Kind == config.BinaryKindGo:
		needs = append(needs, "go")
	default:
		needs = append(needs, "lipo")
	}
	return needs
}

func checkTools(_ context.Context, j *job.Job) ([]job.Finding, error) {
	var missing []string
	for _, tool := range tools(j.Project) {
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
// as is the template the tap is sent.
func checkConfig(_ context.Context, j *job.Job) ([]job.Finding, error) {
	p := j.Project
	found := []job.Finding{{Label: "config", Text: fmt.Sprintf("schema %d from %s, %s: %s", p.Schema, cmp.Or(j.Ref, "HEAD"), gitrepo.Short(j.Commit), p.Describe())}}
	if p.Schema == 1 {
		found = append(found, job.Finding{Label: "config", Text: "schema 1: press reads it as before; schema 2 is in docs/phase-2-plan.md §2.4"})
	}
	return found, nil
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

func checkIncludes(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	for _, path := range j.Project.WorktreeInclude {
		if err := checkInclude(ctx, j, path); err != nil {
			return nil, err
		}
	}
	return []job.Finding{{Label: "worktree files", Text: strings.Join(j.Project.WorktreeInclude, ", ") + ", untracked and ignored"}}, nil
}
