package gitrepo

import "regexp"

// commitName is a commit's name in full: a SHA-1, or a SHA-256.
var commitName = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// IsCommit reports whether name is a commit's name in full, as a kept
// release's commit file holds it: a SHA-1 or a SHA-256.
func IsCommit(name string) bool { return commitName.MatchString(name) }
