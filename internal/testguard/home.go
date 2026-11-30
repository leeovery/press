package testguard

import (
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// press's real things in a home: its config folder and the files in it; the
// folder Apple's tools and press find App Store Connect keys in; and the
// signing keychain kit's apple-signing step makes.
var (
	configDir       = filepath.Join(".config", "press")
	configFiles     = []string{"account.toml", "machine.toml", "processes.toml"}
	keysDir         = filepath.Join(".appstoreconnect", "private_keys")
	signingKeychain = filepath.Join("Library", "Keychains", "signing.keychain-db")
)

// watcher watches something of the real Mac's, and says how the tests changed
// it, a line each.
type watcher interface {
	changes() []string
}

// watchers are what testguard watches of the real Mac.
type watchers []watcher

// changes are how the tests changed what's watched, a line each, and once:
// PRESS_CONFIG_DIR may name the home's own config folder.
func (ws watchers) changes() []string {
	var lines []string
	for _, w := range ws {
		for _, line := range w.changes() {
			if !slices.Contains(lines, line) {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

// watchReal notes, before the tests begin, what the real Mac holds of
// press's: account.toml, machine.toml and processes.toml, in home's config
// folder and in the folder PRESS_CONFIG_DIR names, as getenv reads it;
// everything in home's App Store Connect keys folder; and home's signing
// keychain. Nothing running
// alongside the tests writes any of them, but kit apply or a key put in by
// hand, so any change is a test's. The cache and log folders aren't watched:
// a real release running alongside writes there, and the OS sandbox denies a
// test any write there anyway.
func watchReal(home string, getenv func(string) string) watchers {
	var ws watchers
	for _, dir := range configPlaces(home, getenv) {
		for _, file := range configFiles {
			ws = append(ws, watchContents(dir.in(file)))
		}
	}
	if home != "" {
		ws = append(ws, watchContents(inHome(home, keysDir)), watchContents(inHome(home, signingKeychain)))
	}
	return ws
}

// configPlaces are where press's config folder is: by default in home, and
// where PRESS_CONFIG_DIR says. A relative one names none testguard can know,
// as it's relative to wherever press runs.
func configPlaces(home string, getenv func(string) string) []place {
	var places []place
	if home != "" {
		places = append(places, inHome(home, configDir))
	}
	if dir := getenv("PRESS_CONFIG_DIR"); filepath.IsAbs(dir) {
		places = append(places, named(dir))
	}
	return places
}

// place is somewhere of the real Mac's: where it is, its symlinks resolved as
// the tests began, so a link changed since changes nothing, and how a report
// names it.
type place struct {
	path  string
	shown string
}

// inHome is the place dir is in home, named from the home, as in
// ~/.config/press.
func inHome(home, dir string) place {
	return place{path: resolve(filepath.Join(home, dir)), shown: "~/" + filepath.ToSlash(dir)}
}

// named is the place at where, named as the environment names it.
func named(where string) place {
	return place{path: resolve(where), shown: filepath.ToSlash(where)}
}

// in is the place named name in p, named from p.
func (p place) in(name string) place {
	return place{path: resolve(filepath.Join(p.path, name)), shown: path.Join(p.shown, filepath.ToSlash(name))}
}

// contents watches what's at a place, and everything under it, links
// followed: a config kept elsewhere, such as with dotfiles, and linked in is
// the real one all the same.
type contents struct {
	place
	before snapshot
}

func watchContents(p place) contents {
	c := contents{place: p}
	c.before = c.take()
	return c
}

func (c contents) changes() []string {
	return diff(c.before, c.take())
}

// take notes what the place holds. One that isn't there holds nothing.
func (c contents) take() snapshot {
	s := make(snapshot)
	_ = filepath.WalkDir(c.path, func(p string, _ fs.DirEntry, walkErr error) error {
		// What can't be read, as a link to nothing, holds nothing to note.
		if info, err := os.Stat(p); walkErr == nil && err == nil {
			rel, _ := filepath.Rel(c.path, p)
			s[path.Join(c.shown, filepath.ToSlash(rel))] = statOf(info)
		}
		return nil
	})
	return s
}

// snapshot is what a place holds, by how a report names each path.
type snapshot map[string]stat

// stat is what's at a path: its type, size and modification time.
type stat struct {
	kind    fs.FileMode
	size    int64
	modTime int64
}

func statOf(info fs.FileInfo) stat {
	return stat{kind: info.Mode().Type(), size: info.Size(), modTime: info.ModTime().UnixNano()}
}

// diff lists what differs from before to after, a line a path, in order.
func diff(before, after snapshot) []string {
	paths := make(map[string]bool)
	for p := range before {
		paths[p] = true
	}
	for p := range after {
		paths[p] = true
	}
	var lines []string
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		was, wasThere := before[p]
		is, isThere := after[p]
		switch {
		case !wasThere:
			lines = append(lines, "the real "+p+" was created")
		case !isThere:
			lines = append(lines, "the real "+p+" was removed")
		case was != is:
			lines = append(lines, "the real "+p+" was modified")
		}
	}
	return lines
}
