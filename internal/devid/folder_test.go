package devid_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/pipeline"
)

// inFolder has j work on a folder of the checkout, built, holding what
// layout lays out there, unsigned, and is the folder.
func inFolder(t *testing.T, j *job.Job, layout func(t *testing.T, folder string)) string {
	t.Helper()
	folder := filepath.Join(j.Repo.Root, "built")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	layout(t, folder)
	layEntitlements(t, j, j.Repo.Root)
	j.Folder = folder
	return folder
}

// sitrepApp lays SitRep.app out in folder, as its build script leaves it.
func sitrepApp(j *job.Job) func(t *testing.T, folder string) {
	return func(t *testing.T, folder string) {
		t.Helper()
		layApp(t, filepath.Join(folder, "SitRep.app"), j.Project.Apps[0], j.Version)
	}
}

func TestSignFolder_InsideOutForEverydayUse(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	app := filepath.Join(inFolder(t, j, sitrepApp(j)), "SitRep.app")
	j.Dev = true

	err := devid.SignFolder(t.Context(), j)

	flags := []string{"codesign", "--force", "--options", "runtime", "--timestamp=none", "--keychain", m.Keychain.Path, "--sign", fakemac.DeveloperIDSHA1}
	want := [][]string{
		slices.Concat(flags, []string{"--identifier", "com.example.sitrep.cli", "--entitlements", filepath.Join(m.Repo.Root, "app", "CLI.entitlements"), filepath.Join(app, "Contents", "Resources", "Plugin", "bin", "sitrep")}),
		slices.Concat(flags, []string{filepath.Join(app, "Contents", "Helpers", "SitRepNotices.app")}),
		slices.Concat(flags, []string{"--entitlements", filepath.Join(m.Repo.Root, "app", "SitRep.entitlements"), app}),
	}
	if got := signArgvs(m, 0); err != nil || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("SignFolder() --dev = %v, signing\n%q\nwant\n%q", err, got, want)
	}
}

func TestSignFolder_LogsEachRunApart(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	inFolder(t, j, sitrepApp(j))
	j.Folder, j.Dev, j.Version = "built", true, ""

	for _, at := range []time.Time{time.Date(2026, 11, 22, 10, 20, 0, 0, time.UTC), time.Date(2026, 11, 22, 10, 21, 0, 0, time.UTC)} {
		j.Now = func() time.Time { return at }
		if err := pipeline.Alone(t.Context(), j, config.BlockSign); err != nil {
			t.Fatalf("press sign --dev built at %v = %v", at, err)
		}
	}

	entries, err := os.ReadDir(j.Machine.Logs)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"sitrep-sign-20261122-102000.log", "sitrep-sign-20261122-102100.log"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("two runs of press sign --dev built logged to %q, %v, want %q", names, err, want)
	}
}

func TestSignFolder_FindsEachMacBinaryInItsTargetsFolderElseAtTheTopForThisMacsChip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		intel bool
		// folder and top are the targets whose binaries are laid in their
		// target's folder and at the top; want, where each is signed.
		folder, top int
		want        []string
	}{
		{name: "this Mac's chip at the top", folder: 1, top: 0, want: []string{"kit", "darwin_amd64/kit"}},
		{name: "another chip at the top", folder: 0, top: 1, want: []string{"darwin_arm64/kit"}},
		{name: "this Intel Mac's chip at the top", intel: true, folder: 0, top: 1, want: []string{"darwin_arm64/kit", "kit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			m.Builds.Intel = tt.intel
			j, _ := newSigningJob(t, m, kitProject)
			targets := j.Project.Binary.Targets
			folder := inFolder(t, j, func(t *testing.T, folder string) {
				t.Helper()
				layBinary(t, filepath.Join(folder, targets[tt.folder].Dir(), "kit"), targets[tt.folder])
				layBinary(t, filepath.Join(folder, "kit"), targets[tt.top])
			})

			err := devid.SignFolder(t.Context(), j)

			var signed []string
			for _, argv := range signArgvs(m, 0) {
				rel, _ := filepath.Rel(folder, argv[len(argv)-1])
				signed = append(signed, filepath.ToSlash(rel))
			}
			if err != nil || !slices.Equal(signed, tt.want) {
				t.Errorf("SignFolder() = %v, signing %q, want %q", err, signed, tt.want)
			}
		})
	}
}

func TestSignFolder_NothingThereSaysWhere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		run  func(t *testing.T, j *job.Job) error
		want string
	}{
		{name: "sign", run: func(t *testing.T, j *job.Job) error { return devid.SignFolder(t.Context(), j) }, want: "nothing .press.toml signs is in "},
		{name: "verify", run: func(t *testing.T, j *job.Job) error { return devid.VerifyFolder(t.Context(), j) }, want: "nothing .press.toml checks is in "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := newSigningJob(t, m, sitrepProject)
			folder := inFolder(t, j, func(*testing.T, string) {})

			err := tt.run(t, j)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.What != tt.want+folder || len(m.Commands()) != 0 {
				t.Errorf("press %s of an empty folder = %v, running %d commands, want %q", tt.name, err, len(m.Commands()), tt.want+folder)
			}
		})
	}
}

func TestVerifyDev_ChecksAFoldersSignaturesWithoutATicket(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	inFolder(t, j, sitrepApp(j))
	j.Dev = true
	if err := devid.SignFolder(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	dev := devid.VerifyFolder(t.Context(), j)
	j.Dev = false
	release := devid.VerifyFolder(t.Context(), j)

	if dev != nil {
		t.Errorf("VerifyFolder() --dev of what --dev signed = %v", dev)
	}
	for _, argv := range m.Argvs("") {
		if argv[0] == "spctl" || argv[0] == "xattr" || slices.Equal(argv[:2], []string{"xcrun", "stapler"}) {
			t.Errorf("VerifyFolder() --dev ran %q", argv)
		}
	}
	if release == nil || !strings.HasSuffix(release.Error(), "isn't signed as .press.toml says: no secure timestamp") {
		t.Errorf("VerifyFolder() of what --dev signed = %v, want no secure timestamp", release)
	}
}

func TestVerifyFolder_JudgesACopyOfItsOwn(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	app := filepath.Join(inFolder(t, j, sitrepApp(j)), "SitRep.app")
	if err := devid.SignFolder(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if err := m.Notary.Accept(app); err != nil {
		t.Fatal(err)
	}
	if res := m.Run(t.Context(), runCommand("xcrun", "stapler", "staple", app)); !res.OK() {
		t.Fatal(res)
	}
	another := filepath.Join(j.Work.Temp, "gatekeeper", "another-run")
	putText(t, another, "")

	err := devid.VerifyFolder(t.Context(), j)

	judged := m.Argvs("spctl")
	if err != nil || len(judged) != 1 {
		t.Fatalf("VerifyFolder() = %v, judging %q, want one copy judged", err, judged)
	}
	copied := judged[0][len(judged[0])-1]
	if !strings.HasPrefix(copied, filepath.Join(j.Temp, "press-gatekeeper-")) || filepath.Base(copied) != "SitRep.app" {
		t.Errorf("VerifyFolder() judged %s, want a copy in a folder of its own in %s", copied, j.Temp)
	}
	if isThere(copied) || !isThere(another) {
		t.Errorf("VerifyFolder() left its copy, %v, or removed the work folder's, %v", isThere(copied), !isThere(another))
	}
}

func TestVerifyFolder_ChecksNoVersions(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := newSigningJob(t, m, sitrepProject)
	inFolder(t, j, func(t *testing.T, folder string) {
		t.Helper()
		layApp(t, filepath.Join(folder, "SitRep.app"), j.Project.Apps[0], "0.0.1")
	})
	j.Dev = true
	if err := devid.SignFolder(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	err := devid.VerifyFolder(t.Context(), j)

	if read := argvsOf(m, "plutil", "-extract", "CFBundleShortVersionString"); err != nil || len(read) != 0 {
		t.Errorf("VerifyFolder() of an app at 0.0.1 = %v, reading %q, want no version read", err, read)
	}
}
