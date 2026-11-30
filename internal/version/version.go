// Package version is the one owner of what a release's version is: its shape,
// where it comes from when none is given, its tag, the version an app carries
// without its pre-release suffix, and App Store Connect's build numbers.
package version

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/leeovery/press/internal/failure"
)

// The shapes a version takes. A release's is 1.2.3, or 1.2.3 with a
// pre-release suffix; an App Store project's own MARKETING_VERSION, as Apple
// reads it, is up to three numbers.
const (
	releasePattern   = `[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?`
	marketingPattern = `[0-9]+(?:\.[0-9]+){0,2}`
)

var (
	release   = regexp.MustCompile(`^` + releasePattern + `$`)
	marketing = regexp.MustCompile(`^` + marketingPattern + `$`)
	named     = regexp.MustCompile(`^(?:` + releasePattern + `|` + marketingPattern + `)$`)
)

// buildNumber is the layout of App Store Connect's build number: the time
// to the minute, yyMMddHHmm, which rises with every upload.
const buildNumber = "0601021504"

// Check refuses a version press can't release: none, or one not shaped as
// 1.2.3 or 1.2.3-check.
func Check(v string) error {
	if v == "" {
		return failure.Fail("no version", "mint gives it as MINT_NEW_VERSION; by hand, give it, as press prepare 0.0.0-check")
	}
	if !release.MatchString(v) {
		return failure.Failf("%s isn't a version, as 1.2.3 or 1.2.3-check", v)
	}
	return nil
}

// IsMarketing reports whether s is a version Apple reads as an app's
// MARKETING_VERSION: up to three numbers, as 1.2 or 1.2.3.
func IsMarketing(s string) bool { return marketing.MatchString(s) }

// IsRelease reports whether s names a release: a version, or an App Store
// project's own marketing version, as a kept release's folder and its log
// are named.
func IsRelease(s string) bool { return named.MatchString(s) }

// Plain is v without its pre-release suffix: the version an app's Info.plist
// carries, which Apple reads as numbers.
func Plain(v string) string {
	plain, _, _ := strings.Cut(v, "-")
	return plain
}

// Prerelease reports whether v has a pre-release suffix, as 1.2.3-rc.1 has.
func Prerelease(v string) bool { return strings.Contains(v, "-") }

// Newer reports whether a is a later version than b, both shaped as Check
// takes them, by their numbers, then a release over a pre-release of the
// same numbers. Pre-releases of the same numbers are neither. Where either
// isn't a version, it's false.
func Newer(a, b string) bool {
	if !release.MatchString(a) || !release.MatchString(b) {
		return false
	}
	if c := slices.Compare(numbers(a), numbers(b)); c != 0 {
		return c > 0
	}
	return !Prerelease(a) && Prerelease(b)
}

// numbers are the three numbers of v, shaped as Check takes it.
func numbers(v string) []int {
	var out []int
	for part := range strings.SplitSeq(Plain(v), ".") {
		n, _ := strconv.Atoi(part) // the shape is checked, so it reads: one too large reads as the largest int
		out = append(out, n)
	}
	return out
}

// Resolve is the version and tag a run is of: given, tagged v<given>; else
// mint's, MINT_NEW_VERSION, tagged MINT_VERSION_TAG or v<version>. With no
// version, the tag is MINT_VERSION_TAG's alone, as the Python press had it.
func Resolve(given string, getenv func(string) string) (version, tag string) {
	if given != "" {
		return given, "v" + given
	}
	version, tag = getenv("MINT_NEW_VERSION"), getenv("MINT_VERSION_TAG")
	if tag == "" && version != "" {
		tag = "v" + version
	}
	return version, tag
}

// Placeholder stands for the version in a tag pattern, and in a line
// pattern of a project's bookkeeping.
const Placeholder = "{version}"

// DefaultTag is the tag pattern of a project that gives none: v1.2.3.
const DefaultTag = "v" + Placeholder

// Tag is pattern, a project's tag pattern, filled with version: DefaultTag's
// where pattern is "", as a schema 1 project gives none.
func Tag(pattern, version string) string {
	if pattern == "" {
		pattern = DefaultTag
	}
	return strings.Replace(pattern, Placeholder, version, 1)
}

// BuildNumber is App Store Connect's build number for an archive made at t:
// the time in UTC to the minute, as yyMMddHHmm. UTC never goes back, as a
// Mac's zone does in the hour its clocks go back, or after a move west, so
// a number stamped later is never lower, and Apple never sees one again.
func BuildNumber(t time.Time) string {
	return t.UTC().Format(buildNumber)
}
