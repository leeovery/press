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

// ReleaseVersion is the version and tag of an App Store build, given to
// verb: given, tagged by the project's tag pattern; else the project's own
// MARKETING_VERSION, read in the checkout, for a test build between
// releases, with no tag.
func ReleaseVersion(ctx context.Context, j *job.Job, verb, given string) (v, tag string, err error) {
	if given != "" {
		if err := version.Check(given); err != nil {
			return "", "", err
		}
		return given, version.Tag(j.Project.Tag, given), nil
	}
	s, err := settings(ctx, j, j.Repo.Root)
	if err != nil {
		return "", "", err
	}
	own, err := marketingVersion(verb, j.Project, s)
	return own, "", err
}

// marketingVersion is the project's own MARKETING_VERSION, as its settings s
// give it, refused where it isn't a version Apple reads, saying to give one
// to verb.
func marketingVersion(verb string, p config.Project, s map[string]string) (string, error) {
	got := s["MARKETING_VERSION"]
	if !version.IsMarketing(got) {
		return "", failure.Fail(
			fmt.Sprintf("no version: %s's MARKETING_VERSION is %s, not a version Apple reads, as 1.2 or 1.2.3", p.Xcode.Project, cmp.Or(got, "unset")),
			"give it, as press "+verb+" 1.2.3",
		)
	}
	return got, nil
}
