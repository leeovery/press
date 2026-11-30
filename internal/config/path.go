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
	dir, _ := Folder(getenv, home)
	return dir
}

// Folder is the config folder, as Dir finds it, and whether
// PRESS_CONFIG_DIR named it.
func Folder(getenv func(string) string, home string) (dir string, named bool) {
	if given := getenv("PRESS_CONFIG_DIR"); given != "" {
		if p, ok := expand(given, home); ok {
			return p, true
		}
		return given, true
	}
	return filepath.Join(home, ".config", "press"), false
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

// ShownPath is path as press says it: from ~/ where it's under home, as a
// config writes it.
func ShownPath(p, home string) string {
	if home == "" {
		return p
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return p
}

// inRepo reports whether p is a path inside a repository: relative, clean,
// and never climbing out with "..".
func inRepo(p string) bool {
	if p == "" || path.IsAbs(p) || path.Clean(p) != p || p == "." {
		return false
	}
	return !slices.Contains(strings.Split(p, "/"), "..")
}
