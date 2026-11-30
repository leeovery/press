package appstore_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/appstore"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
)

// later is a commit of the fits tests, a child of fakemac.Commit, HEAD.
var later = strings.Repeat("b", 40)

// ferryBookkept is Ferry listing what's written between its build and its
// tag: its changelog whole, and its version file on its version line alone.
var ferryBookkept = strings.Replace(ferry, "name = \"Ferry\"\n",
	"name = \"Ferry\"\nbookkeeping = [\"CHANGELOG.md\", { path = \"Ferry/Version.swift\", line = 'let version = \"{version}\"' }]\n", 1)

// releasing readies j to upload 1.2.3, tagged v1.2.3, Ferry's build of it
// kept as built from HEAD, and is where.
func releasing(t *testing.T, j *job.Job, a fakemac.Archive) string {
	t.Helper()
	use(t, j, ferry)
	j.Version, j.Tag = "1.2.3", "v1.2.3"
	return keep(t, j, a, fakemac.Commit)
}

// tagLater tags v1.2.3 at later, HEAD's files with files over them.
func tagLater(m *fakemac.Mac, files map[string]string) {
	tagged := maps.Clone(m.Repo.Commits[fakemac.Commit])
	maps.Copy(tagged, files)
	m.Repo.Tags["v1.2.3"] = m.Repo.Child(fakemac.Commit, later, tagged)
}

func TestFits_WhatDoesntFit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		arrange func(t *testing.T, m *fakemac.Mac, j *job.Job, kept string)
		// want says <kept> for the kept release's folder.
		want string
	}{
		{
			name: "no archive",
			arrange: func(t *testing.T, _ *fakemac.Mac, _ *job.Job, kept string) {
				t.Helper()
				if err := os.RemoveAll(filepath.Join(kept, "Ferry.xcarchive")); err != nil {
					t.Fatal(err)
				}
			},
			want: "<kept> has no Ferry.xcarchive",
		},
		{
			name: "no commit",
			arrange: func(t *testing.T, _ *fakemac.Mac, _ *job.Job, kept string) {
				t.Helper()
				if err := os.Remove(filepath.Join(kept, "commit")); err != nil {
					t.Fatal(err)
				}
			},
			want: "<kept> has no commit, the one built",
		},
		{
			name: "a commit file naming none",
			arrange: func(t *testing.T, _ *fakemac.Mac, _ *job.Job, kept string) {
				t.Helper()
				write(t, filepath.Join(kept, "commit"), "HEAD\n")
			},
			want: "<kept> has no commit, the one built",
		},
		{
			name: "an archive naming no app",
			arrange: func(t *testing.T, _ *fakemac.Mac, _ *job.Job, kept string) {
				t.Helper()
				a := ferryArchive()
				a.BundleID = ""
				if err := fakemac.WriteArchive(filepath.Join(kept, "Ferry.xcarchive"), a); err != nil {
					t.Fatal(err)
				}
			},
			want: "Ferry.xcarchive names no app",
		},
		{
			name: "another version",
			arrange: func(t *testing.T, _ *fakemac.Mac, _ *job.Job, kept string) {
				t.Helper()
				a := ferryArchive()
				a.Version = "1.2.2"
				if err := fakemac.WriteArchive(filepath.Join(kept, "Ferry.xcarchive"), a); err != nil {
					t.Fatal(err)
				}
			},
			want: "Ferry.xcarchive holds version 1.2.2, not 1.2.3",
		},
		{
			name: "a commit not under the tag",
			arrange: func(t *testing.T, m *fakemac.Mac, _ *job.Job, kept string) {
				t.Helper()
				m.Repo.Child(fakemac.Commit, later, m.Repo.Commits[fakemac.Commit])
				m.Repo.Tags["v1.2.3"] = fakemac.Commit
				write(t, filepath.Join(kept, "commit"), later+"\n")
			},
			want: later + ", the commit built, isn't under v1.2.3",
		},
		{
			name: "a tag changing more since",
			arrange: func(_ *testing.T, m *fakemac.Mac, _ *job.Job, _ string) {
				tagLater(m, map[string]string{"Ferry/App.swift": "// changed\n"})
			},
			want: "v1.2.3, since " + fakemac.Commit + ", the commit built, changes more than its bookkeeping:\nFerry/App.swift",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferry)
			j, _ := newJob(t, m, s, nil)
			kept := releasing(t, j, ferryArchive())
			tt.arrange(t, m, j, kept)

			got, err := appstore.Fits(t.Context(), j)

			if want := strings.ReplaceAll(tt.want, "<kept>", kept); err != nil || got != want {
				t.Errorf("Fits() = %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestFits_ATagChangingOnlyBookkeepingFits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		version string
		arrange func(*fakemac.Mac)
	}{
		{name: "the tag at the commit built", version: "1.2.3", arrange: func(m *fakemac.Mac) { m.Repo.Tags["v1.2.3"] = fakemac.Commit }},
		{
			name:    "its bookkeeping since",
			version: "1.2.3",
			arrange: func(m *fakemac.Mac) {
				tagLater(m, map[string]string{
					"CHANGELOG.md":        "## 1.2.3\n",
					"Ferry/Version.swift": "// The version the release writes.\nlet version = \"1.2.3\"\n",
				})
			},
		},
		{name: "a release not yet tagged", version: "1.2.3", arrange: func(*fakemac.Mac) {}},
		{name: "a pre-release, archived at its plain version", version: "1.2.3-rc.1", arrange: func(*fakemac.Mac) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, s := newMac(t, ferryBookkept)
			m.Repo.Track("Ferry/Version.swift", "// The version the release writes.\nlet version = \"1.2.2\"\n")
			j, _ := newJob(t, m, s, nil)
			use(t, j, ferryBookkept)
			j.Version, j.Tag = tt.version, "v"+tt.version
			keep(t, j, ferryArchive(), fakemac.Commit)
			tt.arrange(m)
			// The tag's config is j's, as an upload readies it.
			j.Commit = m.Repo.Tags[j.Tag]

			if got, err := appstore.Fits(t.Context(), j); err != nil || got != "" {
				t.Errorf("Fits() = %q, %v, want it to fit", got, err)
			}
		})
	}
}

func TestFits_ATagHoldingNoConfigListsNone(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferryBookkept)
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferryBookkept)
	j.Version, j.Tag = "1.2.3", "v1.2.3"
	keep(t, j, ferryArchive(), fakemac.Commit)
	delete(m.Repo.Commits[fakemac.Commit], ".press.toml")
	tagLater(m, map[string]string{"CHANGELOG.md": "## 1.2.3\n"})

	got, err := appstore.Fits(t.Context(), j)

	if want := "v1.2.3, since " + fakemac.Commit + ", the commit built, changes more than its bookkeeping:\nCHANGELOG.md"; err != nil || got != want {
		t.Errorf("Fits() of a tag holding no .press.toml, the checkout's listing CHANGELOG.md = %q, %v, want %q", got, err, want)
	}
}

func TestFits_ASchema1TagListsNone(t *testing.T) {
	t.Parallel()
	m, s := newMac(t, ferryV1)
	j, _ := newJob(t, m, s, nil)
	use(t, j, ferryV1)
	j.Version, j.Tag = "1.2.3", "v1.2.3"
	keep(t, j, ferryArchive(), fakemac.Commit)
	tagLater(m, map[string]string{"CHANGELOG.md": "## 1.2.3\n"})

	got, err := appstore.Fits(t.Context(), j)

	if want := "v1.2.3, since " + fakemac.Commit + ", the commit built, changes more than its bookkeeping:\nCHANGELOG.md"; err != nil || got != want {
		t.Errorf("Fits() of a schema 1 tag changing CHANGELOG.md = %q, %v, want %q", got, err, want)
	}
}
