package appstore

import (
	"cmp"
	"context"
	"fmt"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/version"
)

// ReleaseVersion is the version and tag of an App Store build: given, else
// mint's; else the project's own MARKETING_VERSION, read in the checkout,
// for a test build between releases, with no tag.
func ReleaseVersion(ctx context.Context, j *job.Job, given string) (v, tag string, err error) {
	if v, tag = version.Resolve(given, j.Getenv); v != "" {
		if err := version.Check(v); err != nil {
			return "", "", err
		}
		return v, tag, nil
	}
	s, err := settings(ctx, j, j.Repo.Root)
	if err != nil {
		return "", "", err
	}
	own, err := marketingVersion(j.Project, s)
	return own, "", err
}

// marketingVersion is the project's own MARKETING_VERSION, as its settings s
// give it, refused where it isn't a version Apple reads.
func marketingVersion(p config.Project, s map[string]string) (string, error) {
	got := s["MARKETING_VERSION"]
	if !version.IsMarketing(got) {
		return "", failure.Fail(
			fmt.Sprintf("no version: %s's MARKETING_VERSION is %s, not a version Apple reads, as 1.2 or 1.2.3", p.Xcode.Project, cmp.Or(got, "unset")),
			"mint gives it as MINT_NEW_VERSION; by hand, give it, as press prepare 1.2.3",
		)
	}
	return got, nil
}
