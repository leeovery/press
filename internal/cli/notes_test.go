package cli_test

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/runner"
)

func TestPrepare_LeavesMintsNotesFileOutOfTheCheckoutsChanges(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// notes is MINT_NOTES_FILE, with {root} the checkout's top, "" for
		// none; lay, the untracked file, NEXT_RELEASE.md where it's "";
		// during, whether it appears as the build runs, not before.
		notes, lay string
		during     bool
		wantCode   int
		wantSaid   string
	}{
		{name: "there before", notes: "{root}/NEXT_RELEASE.md"},
		{name: "named, appearing only during the build", notes: "{root}/NEXT_RELEASE.md", during: true, wantCode: 1, wantSaid: "press: the checkout changed during the release"},
		{name: "a folder named", notes: "{root}/notes", lay: "notes/NEXT_RELEASE.md", wantCode: 1, wantSaid: "press: the checkout has changes"},
		{name: "named from the checkout", notes: "NEXT_RELEASE.md"},
		{name: "not named", wantCode: 1, wantSaid: "press: the checkout has changes"},
		{name: "not named, appearing during the build", during: true, wantCode: 1, wantSaid: "press: the checkout changed during the release"},
		{name: "another file named", notes: "{root}/OTHER.md", wantCode: 1, wantSaid: "press: the checkout has changes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBench(t)
				projectNamed(t, "kit", 2).on(t, b)
				b.env["MINT_NOTES_FILE"] = strings.ReplaceAll(tt.notes, "{root}", b.m.Repo.Root)
				lay := cmp.Or(tt.lay, "NEXT_RELEASE.md")
				notes := filepath.Join(b.m.Repo.Root, lay)
				if !tt.during {
					b.m.Repo.Untracked(lay, "## 1.2.3\n")
				} else {
					b.m.On(fakemac.Argv("xcrun", "notarytool", "submit"), func(c runner.Command) runner.Result {
						if err := os.WriteFile(notes, []byte("## 1.2.3\n"), 0o644); err != nil {
							t.Error(err)
						}
						return b.m.Simulate(c)
					})
				}

				code, _, stderr := b.press(t.Context(), "prepare", "1.2.3")

				if code != tt.wantCode || !strings.Contains(stderr, tt.wantSaid) {
					t.Errorf("press prepare 1.2.3 with MINT_NOTES_FILE %q = %d, saying\n%s\nwant %d, saying %q", tt.notes, code, stderr, tt.wantCode, tt.wantSaid)
				}
			})
		})
	}
}
