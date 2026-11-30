package process

import (
	"slices"

	"github.com/leeovery/press/internal/config"
)

// Chain is the order route's blocks run in, any of them left out: every
// block a project of route runs.
func Chain(route config.Route) []config.Block {
	switch route {
	case config.RouteDeveloperID:
		return []config.Block{
			config.BlockBuild, config.BlockSign, config.BlockNotarise, config.BlockStaple, config.BlockVerify,
			config.BlockPackage, config.BlockSum, config.BlockKeep, config.BlockGitHubRelease, config.BlockTap,
		}
	case config.RouteAppStore:
		return []config.Block{config.BlockArchive, config.BlockKeep, config.BlockTestFlight}
	}
	return nil
}

// OnRoute reports whether a project of route runs b: it's in route's chain.
func OnRoute(b config.Block, route config.Route) bool {
	return slices.Contains(Chain(route), b)
}

// Builds reports whether b makes a build of its own, which the blocks after
// it in a workflow work on.
func Builds(b config.Block) bool {
	return b == config.BlockBuild || b == config.BlockArchive
}

// Publishes reports whether b sends a release out of the Mac.
func Publishes(b config.Block) bool {
	return b == config.BlockGitHubRelease || b == config.BlockTap || b == config.BlockTestFlight
}

// when is where a project needs a block before another.
type when int

// The projects a need holds for. Always is the zero: most needs are every
// project's.
const (
	whenAlways when = iota
	// whenAppShips is a project with an app that ships as itself, which
	// must be stapled.
	whenAppShips
	// whenNotarised is a project with anything Apple notarises.
	whenNotarised
	whenDeveloperID
	whenAppStore
)

// holds reports whether p needs what's needed when w.
func (w when) holds(p config.Project) bool {
	switch w {
	case whenAlways:
		return true
	case whenAppShips:
		return len(p.Shipped()) > 0
	case whenNotarised:
		return p.NeedsNotarising()
	case whenDeveloperID:
		return p.Route() == config.RouteDeveloperID
	case whenAppStore:
		return p.Route() == config.RouteAppStore
	}
	return false
}

// because says why p needs what's needed when w, where it's p's alone: ", as
// kit ships an app".
func (w when) because(p config.Project) string {
	switch w {
	case whenAppShips:
		return ", as " + p.Name + " ships an app"
	case whenNotarised:
		return ", as " + p.Name + " has what Apple notarises"
	case whenAlways, whenDeveloperID, whenAppStore:
	}
	return ""
}

// need is a block a workflow that builds must hold before another, where
// the project is as when says.
type need struct {
	block config.Block
	when  when
}

// needs are what a workflow that builds must hold before b.
func needs(b config.Block) []need {
	switch b {
	case config.BlockSign:
		return []need{{block: config.BlockBuild}}
	case config.BlockNotarise:
		return []need{{block: config.BlockSign}}
	case config.BlockStaple:
		return []need{{block: config.BlockNotarise}}
	case config.BlockVerify, config.BlockPackage:
		return []need{{block: config.BlockSign}, {block: config.BlockStaple, when: whenAppShips}}
	case config.BlockSum:
		return []need{{block: config.BlockPackage}}
	case config.BlockKeep:
		return []need{
			{block: config.BlockSum, when: whenDeveloperID},
			{block: config.BlockNotarise, when: whenNotarised},
			{block: config.BlockArchive, when: whenAppStore},
		}
	case config.BlockGitHubRelease, config.BlockTap, config.BlockTestFlight:
		return []need{{block: config.BlockKeep}}
	case config.BlockBuild, config.BlockArchive:
	}
	return nil
}
