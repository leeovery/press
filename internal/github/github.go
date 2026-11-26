// Package github is press's gh: the project's GitHub releases and their
// assets, and the tap's dispatches, runs and files.
package github

import "github.com/leeovery/press/internal/runner"

// Client runs gh in the repository at Dir.
type Client struct {
	R   runner.Runner
	Dir string
}

// Run is a workflow's run: its ID, and the title it shows.
type Run struct {
	ID    int64
	Title string
}

// gh is gh run with args in the repository.
func (c Client) gh(args ...string) runner.Command {
	return runner.Command{Name: "gh", Args: args, Dir: c.Dir}
}
