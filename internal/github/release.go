package github

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/runner"
)

// ReleaseExists reports whether tag has a GitHub release: gh failing to
// view it is none, as the Python press had it, and what gh said is in the
// log. A gh that runs out of time has found nothing either way, so fails.
func (c Client) ReleaseExists(ctx context.Context, tag string) (bool, error) {
	res := c.R.Run(ctx, c.ask("release", "view", tag))
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("find the GitHub release %s: %w", tag, err)
	}
	if res.Code == runner.CodeTimedOut {
		return false, failure.Failf("gh can't find the GitHub release %s: %s", tag, res.Both())
	}
	return res.OK(), nil
}

// Upload uploads files to tag's release, replacing any of the same name.
func (c Client) Upload(ctx context.Context, tag string, files []string) error {
	args := append(append([]string{"release", "upload", tag}, files...), "--clobber")
	_, err := runner.Must(ctx, c.R, c.gh(args...), "gh couldn't upload to "+tag)
	return err
}

// Assets are the sizes of tag's release's assets, by name.
func (c Client) Assets(ctx context.Context, tag string) (map[string]int64, error) {
	why := "gh can't read the release " + tag
	res, err := runner.Must(ctx, c.R, c.ask("api", "repos/{owner}/{repo}/releases/tags/"+tag), why)
	if err != nil {
		return nil, err
	}
	var release struct {
		Assets []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &release); err != nil {
		return nil, fmt.Errorf("%s: %w", why, err)
	}
	sizes := make(map[string]int64, len(release.Assets))
	for _, a := range release.Assets {
		sizes[a.Name] = a.Size
	}
	return sizes, nil
}

// Latest is the tag of the repository's latest release.
func (c Client) Latest(ctx context.Context) (string, error) {
	res, err := runner.Must(ctx, c.R, c.ask("release", "view", "--json", "tagName", "--jq", ".tagName"),
		"gh can't find the latest release")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(res.Stdout), nil
}
