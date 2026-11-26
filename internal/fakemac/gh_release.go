package fakemac

import (
	"encoding/json/v2"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// Releases are the project's GitHub releases and their assets.
type Releases struct {
	// Made are the tags with a release, each with its assets' sizes by name.
	Made map[string]map[string]int64
	// Latest is the tag of the release GitHub names the latest, "" for none.
	Latest string
}

func newReleases() *Releases { return &Releases{Made: map[string]map[string]int64{}} }

// Make makes tag's release, with no assets, as mint's publish does, and so
// the latest: gh names the newest release not flagged a pre-release, and
// mint flags none, a tag such as v1.3.0-rc.1 among them.
func (r *Releases) Make(tag string) {
	r.Made[tag] = map[string]int64{}
	r.Latest = tag
}

// releasesAPI is gh api's path to a release by its tag.
const releasesAPI = "repos/{owner}/{repo}/releases/tags/"

// ghRelease simulates gh release view and upload, and gh api's release by
// its tag.
func (m *Mac) ghRelease(c runner.Command) runner.Result {
	r, args := m.Releases, c.Args
	switch {
	case slices.Equal(args, []string{"release", "view", "--json", "tagName", "--jq", ".tagName"}):
		return r.latest()
	case len(args) == 3 && args[0] == "release" && args[1] == "view":
		return r.view(args[2])
	case len(args) >= 4 && args[0] == "release" && args[1] == "upload":
		return r.upload(args[2], args[3:])
	case len(args) == 2 && args[0] == "api" && strings.HasPrefix(args[1], releasesAPI):
		return r.api(strings.TrimPrefix(args[1], releasesAPI))
	}
	return m.unexpected(c)
}

func (r *Releases) latest() runner.Result {
	if r.Latest == "" {
		return failed(1, "release not found")
	}
	return ok(r.Latest + "\n")
}

func (r *Releases) view(tag string) runner.Result {
	if _, made := r.Made[tag]; !made {
		return failed(1, "release not found")
	}
	return ok("title:\t" + tag + "\ntag:\t" + tag + "\n")
}

// upload adds files to tag's release, as gh does: it opens every file, then
// refuses a name the release holds already unless told to clobber it, and
// a refusal uploads none.
func (r *Releases) upload(tag string, args []string) runner.Result {
	assets, made := r.Made[tag]
	if !made {
		return failed(1, "release not found")
	}
	clobber := slices.Contains(args, "--clobber")
	files := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--clobber" })
	sizes := map[string]int64{}
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			return failed(1, "open "+f+": no such file or directory")
		}
		sizes[filepath.Base(f)] = info.Size()
	}
	for _, f := range files {
		if _, held := assets[filepath.Base(f)]; held && !clobber {
			return failed(1, "asset under the same name already exists: ["+filepath.Base(f)+"]")
		}
	}
	maps.Copy(assets, sizes)
	return ok("")
}

// api is the release of tag as gh api gives it, its assets by name.
func (r *Releases) api(tag string) runner.Result {
	assets, made := r.Made[tag]
	if !made {
		return failed(1, "gh: Not Found (HTTP 404)")
	}
	type asset struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	listed := []asset{}
	for _, name := range slices.Sorted(maps.Keys(assets)) {
		listed = append(listed, asset{Name: name, Size: assets[name]})
	}
	data, err := json.Marshal(struct {
		TagName string  `json:"tag_name"`
		Assets  []asset `json:"assets"`
	}{tag, listed})
	if err != nil {
		return failed(1, err.Error())
	}
	return ok(string(data) + "\n")
}
