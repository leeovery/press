package release_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/release"
)

func TestFits_WhatDoesntFit(t *testing.T) {
	t.Parallel()
	elsewhere := strings.Repeat("c", 40)
	arm64, amd64 := "kit_1.2.3_darwin_arm64.tar.gz", "kit_1.2.3_darwin_amd64.tar.gz"
	tests := []struct {
		name string
		// set changes the release kept in kept, or the repository.
		set func(t *testing.T, m *fakemac.Mac, kept string)
		// want is why it doesn't fit, {kept} the folder it's kept in.
		want string
	}{
		{name: "the tag's release", set: func(*testing.T, *fakemac.Mac, string) {}, want: ""},
		{
			name: "no commit",
			set:  func(t *testing.T, _ *fakemac.Mac, kept string) { remove(t, kept, "commit") },
			want: "{kept} has no commit",
		},
		{
			name: "no sums",
			set:  func(t *testing.T, _ *fakemac.Mac, kept string) { remove(t, kept, "kit_1.2.3_checksums.txt") },
			want: "{kept} has no kit_1.2.3_checksums.txt",
		},
		{
			name: "an archive missing",
			set:  func(t *testing.T, _ *fakemac.Mac, kept string) { remove(t, kept, amd64) },
			want: "{kept} has no " + amd64,
		},
		{
			name: "an archive the sums don't list",
			set: func(t *testing.T, _ *fakemac.Mac, kept string) {
				writeSums(t, kept, "kit_1.2.3_checksums.txt", []string{arm64})
			},
			want: "{kept}'s sums don't list " + amd64,
		},
		{
			name: "an archive changed since it was summed",
			set:  func(t *testing.T, _ *fakemac.Mac, kept string) { writeFile(t, filepath.Join(kept, arm64), "changed\n") },
			want: arm64 + " doesn't match its sum",
		},
		{
			name: "nothing notarised",
			set:  func(t *testing.T, _ *fakemac.Mac, kept string) { writeFile(t, filepath.Join(kept, "notarised"), "\n") },
			want: "{kept} has no notarised, the submission Apple accepted, so what's kept may be a build Apple never saw",
		},
		{
			name: "no commit in its commit",
			set:  func(t *testing.T, _ *fakemac.Mac, kept string) { writeFile(t, filepath.Join(kept, "commit"), "HEAD\n") },
			want: "{kept}/commit holds no commit",
		},
		{
			name: "a commit the tag isn't on",
			set: func(t *testing.T, m *fakemac.Mac, kept string) {
				m.Repo.Child(fakemac.Commit, elsewhere, map[string]string{})
				writeFile(t, filepath.Join(kept, "commit"), elsewhere+"\n")
			},
			want: elsewhere + ", the commit built, isn't under v1.2.3",
		},
		{
			name: "a tag changing more than its bookkeeping",
			set: func(_ *testing.T, m *fakemac.Mac, _ string) {
				m.Repo.Commits[tagCommit]["main.go"] = "package main\n"
			},
			want: "v1.2.3, since " + fakemac.Commit + ", the commit built, changes more than its bookkeeping:\nmain.go",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := uploadJob(t, m, releaseKit)
			keepRelease(t, j, fakemac.Commit, "built")
			kept := j.Work.Kept("1.2.3")
			tt.set(t, m, kept)

			got, err := release.Fits(t.Context(), j)

			if want := strings.ReplaceAll(tt.want, "{kept}", kept); err != nil || got != want {
				t.Errorf("Fits() = %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestFits_ATagChangingOnlyBookkeepingFits(t *testing.T) {
	t.Parallel()
	listed := strings.Replace(releaseKit, `bookkeeping = ["CHANGELOG.md"]`, `bookkeeping = ["CHANGELOG.md", { path = "VERSION", line = "VERSION = {version}" }]`, 1)
	built := "x\nVERSION = 1.2.2\n"
	tests := []struct {
		name string
		// atTag is VERSION at v1.2.3, which the commit built holds as built.
		atTag string
	}{
		{name: "the changelog, listed whole", atTag: built},
		{name: "the changelog, and the version file on its version line", atTag: "x\nVERSION = 1.2.3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Repo.Track("VERSION", built)
			j, _ := uploadJob(t, m, listed)
			m.Repo.Commits[tagCommit]["VERSION"] = tt.atTag
			keepRelease(t, j, fakemac.Commit, "built")

			if got, err := release.Fits(t.Context(), j); err != nil || got != "" {
				t.Errorf("Fits() of a tag changing %s = %q, %v, want it to fit", tt.name, got, err)
			}
		})
	}
}

func TestFits_ATagHoldingNoConfigListsNone(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, releaseKit)
	for _, commit := range []string{fakemac.Commit, tagCommit} {
		delete(m.Repo.Commits[commit], ".press.toml")
	}
	// The checkout's config is j's, listing CHANGELOG.md, as an upload
	// readies it where the tag holds none.
	j.Commit = ""
	keepRelease(t, j, fakemac.Commit, "built")

	got, err := release.Fits(t.Context(), j)

	if want := "v1.2.3, since " + fakemac.Commit + ", the commit built, changes more than its bookkeeping:\nCHANGELOG.md"; err != nil || got != want {
		t.Errorf("Fits() of a tag holding no .press.toml, the checkout's listing CHANGELOG.md = %q, %v, want %q", got, err, want)
	}
}

func TestFits_ASchema1TagListsNone(t *testing.T) {
	t.Parallel()
	const v1 = `name = "kit"

[binary]
identifier = "com.example.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = "go build -o {out} ./cmd/kit"
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"

[tap]
kind = "formula"
`
	m := fakemac.New(t, t.TempDir())
	j, _ := uploadJob(t, m, v1)
	keepRelease(t, j, fakemac.Commit, "built")

	got, err := release.Fits(t.Context(), j)

	if want := "v1.2.3, since " + fakemac.Commit + ", the commit built, changes more than its bookkeeping:\nCHANGELOG.md"; err != nil || got != want {
		t.Errorf("Fits() of a schema 1 tag changing CHANGELOG.md = %q, %v, want %q", got, err, want)
	}
}

func remove(t *testing.T, kept, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(kept, name)); err != nil {
		t.Fatal(err)
	}
}
