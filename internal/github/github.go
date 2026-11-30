// Package github is press's gh: the project's GitHub releases and their
// assets, in the repository its origin names.
package github

import (
	"regexp"
	"strings"
	"time"

	"github.com/leeovery/press/internal/runner"
)

// askTimeout bounds each question gh asks of GitHub: a gh that hangs is a
// question unanswered, not a wait that never ends.
const askTimeout = 30 * time.Second

// Client runs gh in the checkout at Dir, on the GitHub repository Repo,
// owner/name, which every call names rather than leaving gh to guess it
// among the checkout's remotes.
type Client struct {
	R    runner.Runner
	Dir  string
	Repo string
}

// remote is a URL git reaches a GitHub repository by: git@github.com:,
// ssh://git@github.com/ or https://github.com/, a user before the host or
// not, then owner/name, with or without .git and a closing /. An ssh host
// alias names no host press can read as GitHub.
var remote = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com/|https://(?:[^@/]+@)?github\.com/)([A-Za-z0-9-]+)/([A-Za-z0-9._-]+?)(?:\.git)?/?$`)

// RepoOf is the GitHub repository, owner/name, that url names, and whether
// it names one.
func RepoOf(url string) (string, bool) {
	m := remote.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil || m[2] == "." || m[2] == ".." {
		return "", false
	}
	return m[1] + "/" + m[2], true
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
