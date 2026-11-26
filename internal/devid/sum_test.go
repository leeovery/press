package devid_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/fakemac"
)

// The sums of "arm64\n" and "amd64\n", as shasum -a 256 gives them.
const (
	arm64Sum = "c1669e1d8edca98769c37d494b76442a1d6e5ffffd7b4da1fb63aef8ebaf6f01"
	amd64Sum = "d54d20eadbec9c9cc5ac6e0e371abc96d64a0d724d1cf45297fab6098026a69d"
)

func TestSum_AsShasumWritesThemSortedByName(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := distJob(t, m, distKit)
	built(t, j)
	writeFile(t, filepath.Join(j.Work.Dist, "kit_1.2.3_darwin_arm64.tar.gz"), "arm64\n", 0o644)
	writeFile(t, filepath.Join(j.Work.Dist, "kit_1.2.3_darwin_amd64.tar.gz"), "amd64\n", 0o644)

	if err := devid.Sum(t.Context(), j); err != nil {
		t.Fatalf("Sum() error = %v", err)
	}

	want := amd64Sum + "  kit_1.2.3_darwin_amd64.tar.gz\n" + arm64Sum + "  kit_1.2.3_darwin_arm64.tar.gz\n"
	if got := readFile(t, filepath.Join(j.Work.Dist, "kit_1.2.3_checksums.txt")); got != want {
		t.Errorf("Sum() wrote\n%s\nwant\n%s", got, want)
	}
	if got := lines(said); !slices.Equal(got, []string{"Summed into kit_1.2.3_checksums.txt"}) {
		t.Errorf("Sum() said %q", got)
	}
}

func TestSum_ADotSha256EachWithoutAChecksumsName(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := distJob(t, m, strings.Replace(distKit, "checksums = \"kit_{version}_checksums.txt\"\n", "", 1))
	built(t, j)
	writeFile(t, filepath.Join(j.Work.Dist, "kit_1.2.3_darwin_arm64.tar.gz"), "arm64\n", 0o644)
	writeFile(t, filepath.Join(j.Work.Dist, "kit_1.2.3_darwin_amd64.tar.gz"), "amd64\n", 0o644)

	if err := devid.Sum(t.Context(), j); err != nil {
		t.Fatalf("Sum() error = %v", err)
	}

	for name, want := range map[string]string{
		"kit_1.2.3_darwin_arm64.tar.gz.sha256": arm64Sum + "  kit_1.2.3_darwin_arm64.tar.gz\n",
		"kit_1.2.3_darwin_amd64.tar.gz.sha256": amd64Sum + "  kit_1.2.3_darwin_amd64.tar.gz\n",
	} {
		if got := readFile(t, filepath.Join(j.Work.Dist, name)); got != want {
			t.Errorf("Sum() wrote %s as %q, want %q", name, got, want)
		}
	}
	entries, err := os.ReadDir(j.Work.Dist)
	if err != nil || len(entries) != 4 {
		t.Errorf("Sum() left dist holding %d files, %v, want the two archives and a .sha256 each", len(entries), err)
	}
	if got := lines(said); !slices.Equal(got, []string{"Summed each archive into its .sha256"}) {
		t.Errorf("Sum() said %q", got)
	}
}
