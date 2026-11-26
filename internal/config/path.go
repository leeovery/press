package config

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Dir is the folder account.toml and machine.toml are in: the one
// PRESS_CONFIG_DIR names, from ~/ where it says so, else ~/.config/press.
func Dir(getenv func(string) string, home string) string {
	if given := getenv("PRESS_CONFIG_DIR"); given != "" {
		if p, ok := expand(given, home); ok {
			return p
		}
		return given
	}
	return filepath.Join(home, ".config", "press")
}

// expand is p with ~/ read as home, and whether it's then absolute: a
// config's paths are absolute or from ~/.
func expand(p, home string) (string, bool) {
	switch {
	case p == "~":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	}
	return p, filepath.IsAbs(p)
}

// inRepo reports whether p is a path inside a repository: relative, clean,
// and never climbing out with "..".
func inRepo(p string) bool {
	if p == "" || path.IsAbs(p) || path.Clean(p) != p || p == "." {
		return false
	}
	return !slices.Contains(strings.Split(p, "/"), "..")
}
