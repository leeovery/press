// Package github is press's gh: the project's GitHub releases and their
// assets, and the tap's dispatches, runs and files.
package github

import (
	"time"

	"github.com/leeovery/press/internal/runner"
)

// askTimeout bounds each question gh asks of GitHub: a gh that hangs is a
// question unanswered, not a wait that never ends.
const askTimeout = 30 * time.Second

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

// gh is gh run with args in the repository, with no deadline but the run's:
// for a write GitHub can't tell sent twice from two, which one cut short
// would leave unknown.
func (c Client) gh(args ...string) runner.Command {
	return runner.Command{Name: "gh", Args: args, Dir: c.Dir}
}

// ask is gh asking GitHub args, a read, within askTimeout.
func (c Client) ask(args ...string) runner.Command {
	cmd := c.gh(args...)
	cmd.Timeout = askTimeout
	return cmd
}
