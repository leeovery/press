package fakemac

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/url"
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
	// Served are the bytes GitHub serves of each asset uploaded or put, by
	// tag, then name: an asset Made lists alone has none fakemac knows.
	Served map[string]map[string][]byte
	// Unfinished are the assets of each tag GitHub lists in the state open,
	// an upload not finished, by name: any other is uploaded.
	Unfinished map[string]map[string]bool
	// Repo is the GitHub repository, owner/name, the releases are in: gh
	// asked of another finds none.
	Repo string
}

func newReleases() *Releases {
	return &Releases{
		Made: map[string]map[string]int64{}, Served: map[string]map[string][]byte{}, Unfinished: map[string]map[string]bool{},
		Repo: "example/example",
	}
}

// Put has tag's release, made already, serve data as the asset name, as an
// upload from another Mac would leave it.
func (r *Releases) Put(tag, name string, data []byte) {
	r.Made[tag][name] = int64(len(data))
	r.served(tag)[name] = data
}

// PutUnfinished has tag's release list data as the asset name in the state
// open, as an upload cut short leaves it.
func (r *Releases) PutUnfinished(tag, name string, data []byte) {
	r.Put(tag, name, data)
	if r.Unfinished[tag] == nil {
		r.Unfinished[tag] = map[string]bool{}
	}
	r.Unfinished[tag][name] = true
}

func (r *Releases) served(tag string) map[string][]byte {
	if r.Served[tag] == nil {
		r.Served[tag] = map[string][]byte{}
	}
	return r.Served[tag]
}

// Make makes tag's release, with no assets, as a release tool's publish
// does.
func (r *Releases) Make(tag string) {
	r.Made[tag] = map[string]int64{}
}

// ghRelease simulates gh release view, upload and download, each naming
// its repository with -R, and gh api's release by its tag. A repository
// other than Repo holds no release.
func (m *Mac) ghRelease(c runner.Command) runner.Result {
	r, args := m.Releases, c.Args
	if len(args) > 0 && args[0] == "release" {
		if len(args) < 4 || args[2] != "-R" {
			return m.unexpected(c)
		}
		if args[3] != r.Repo {
			return failed(1, "release not found")
		}
		args = append(slices.Clone(args[:2]), args[4:]...)
	}
	switch {
	case len(args) == 3 && args[0] == "release" && args[1] == "view":
		return r.view(args[2])
	case len(args) >= 4 && args[0] == "release" && args[1] == "upload":
		return r.upload(args[2], args[3:])
	case len(args) == 7 && slices.Equal(args[:2], []string{"release", "download"}) && args[3] == "--pattern" && args[5] == "--output":
		return m.download(args[2], args[4], args[6])
	case len(args) == 2 && args[0] == "api":
		if escaped, ok := strings.CutPrefix(args[1], "repos/"+r.Repo+"/releases/tags/"); ok && !strings.Contains(escaped, "/") {
			tag, err := url.PathUnescape(escaped)
			if err != nil {
				return failed(1, "gh: Not Found (HTTP 404)")
			}
			return r.api(tag)
		}
		return failed(1, "gh: Not Found (HTTP 404)")
	}
	return m.unexpected(c)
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
	read := map[string][]byte{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return failed(1, "open "+f+": no such file or directory")
		}
		read[filepath.Base(f)] = data
	}
	for _, f := range files {
		if _, held := assets[filepath.Base(f)]; held && !clobber {
			return failed(1, "asset under the same name already exists: ["+filepath.Base(f)+"]")
		}
	}
	for name, data := range read {
		assets[name] = int64(len(data))
		r.served(tag)[name] = data
	}
	return ok("")
}

// download writes the asset of tag's release that pattern matches to the
// file out, as gh does: it matches each name with filepath.Match, a
// malformed pattern matching none, and writes one asset alone to a file.
func (m *Mac) download(tag, pattern, out string) runner.Result {
	r := m.Releases
	assets, made := r.Made[tag]
	if !made {
		return failed(1, "release not found")
	}
	var matched []string
	for _, name := range slices.Sorted(maps.Keys(assets)) {
		if ok, err := filepath.Match(pattern, name); err == nil && ok {
			matched = append(matched, name)
		}
	}
	switch {
	case len(matched) == 0:
		return failed(1, "no assets match the file pattern")
	case len(matched) > 1:
		return failed(1, fmt.Sprintf("unable to write more than one asset with `--output`, got %d assets", len(matched)))
	}
	name := matched[0]
	if r.Unfinished[tag][name] {
		m.t.Errorf("fakemac doesn't model downloading %s on %s, an upload not finished", name, tag)
		return failed(1, "fakemac doesn't model downloading an upload not finished")
	}
	data, known := r.Served[tag][name]
	if !known {
		m.t.Errorf("fakemac doesn't model the bytes of %s on %s, which Made lists alone: Put it", name, tag)
		return failed(1, "fakemac doesn't model the bytes of "+name)
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return failed(1, err.Error())
	}
	return ok("")
}

// api is the release of tag as gh api gives it, each asset's name, size
// and state.
func (r *Releases) api(tag string) runner.Result {
	assets, made := r.Made[tag]
	if !made {
		return failed(1, "gh: Not Found (HTTP 404)")
	}
	type asset struct {
		Name  string `json:"name"`
		Size  int64  `json:"size"`
		State string `json:"state"`
	}
	listed := []asset{}
	for _, name := range slices.Sorted(maps.Keys(assets)) {
		state := "uploaded"
		if r.Unfinished[tag][name] {
			state = "open"
		}
		listed = append(listed, asset{Name: name, Size: assets[name], State: state})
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
