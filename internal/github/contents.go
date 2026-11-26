package github

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// Readable reports whether gh can read repo: not where GitHub answers 404,
// as it does alike for none of that name and none gh's token can see. Any
// other failure, as a timeout or GitHub's own, fails in gh's words.
func (c Client) Readable(ctx context.Context, repo string) (bool, error) {
	res, err := runner.Must(ctx, c.R, c.ask("api", "repos/"+repo, "--silent"), "gh can't read "+repo)
	if err != nil && ctx.Err() == nil && notFound(res) {
		return false, nil
	}
	return err == nil, err
}

// notFound reports whether gh's run failed as GitHub's 404.
func notFound(res runner.Result) bool { return strings.Contains(res.Stderr, "(HTTP 404)") }

// Contents is the file at path on repo's default branch, and whether repo
// has it there.
func (c Client) Contents(ctx context.Context, repo, path string) (text string, found bool, err error) {
	why := "gh can't read " + path + " in " + repo
	res, err := runner.Must(ctx, c.R, c.ask("api", "repos/"+repo+"/contents/"+path, "--jq", ".content"), why)
	if err != nil {
		if ctx.Err() == nil && notFound(res) {
			return "", false, nil
		}
		return "", false, err
	}
	// GitHub breaks the base64 into lines.
	data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(res.Stdout), ""))
	if err != nil {
		return "", false, failure.Failf("%s: GitHub's base64 doesn't decode: %v", why, err)
	}
	return string(data), true, nil
}
