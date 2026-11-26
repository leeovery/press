// Package buildinfo holds press's own version, stamped when it's built.
package buildinfo

// Version is press's version, set by the release build with -ldflags
// "-X github.com/leeovery/press/internal/buildinfo.Version=<version>": the
// linker stamps only a package variable. A build from a checkout says "dev".
var Version = "dev"
