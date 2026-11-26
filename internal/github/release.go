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

// Upload uploads files to tag's release. It replaces none: gh refuses a
// name the release lists already.
func (c Client) Upload(ctx context.Context, tag string, files []string) error {
	args := append([]string{"release", "upload", tag}, files...)
	_, err := runner.Must(ctx, c.R, c.gh(args...), "gh couldn't upload to "+tag)
	return err
}

// Download writes the asset name of tag's release to the file at path, as
// GitHub serves it. gh takes --pattern as a glob, matched as Go's
// filepath.Match matches one, so the name goes with its glob characters
// escaped, and matches itself alone.
func (c Client) Download(ctx context.Context, tag, name, path string) error {
	_, err := runner.Must(ctx, c.R, c.gh("release", "download", tag, "--pattern", literalGlob(name), "--output", path), "gh couldn't download "+name+" from "+tag)
	return err
}

// literalGlob is a glob that matches name alone.
func literalGlob(name string) string {
	var b strings.Builder
	for _, r := range name {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Asset is an asset a release lists: its size, and its state, which is
// uploaded once GitHub holds the whole of it.
type Asset struct {
	Size  int64
	State string
}

// Uploaded reports whether GitHub holds the whole asset: one in any other
// state is an upload not finished.
func (a Asset) Uploaded() bool { return a.State == "uploaded" }

// Assets are the assets tag's release lists, by name.
func (c Client) Assets(ctx context.Context, tag string) (map[string]Asset, error) {
	why := "gh can't read the release " + tag
	res, err := runner.Must(ctx, c.R, c.ask("api", "repos/{owner}/{repo}/releases/tags/"+tag), why)
	if err != nil {
		return nil, err
	}
	var release struct {
		Assets []struct {
			Name  string `json:"name"`
			Size  int64  `json:"size"`
			State string `json:"state"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &release); err != nil {
		return nil, fmt.Errorf("%s: %w", why, err)
	}
	listed := make(map[string]Asset, len(release.Assets))
	for _, a := range release.Assets {
		listed[a.Name] = Asset{Size: a.Size, State: a.State}
	}
	return listed, nil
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
