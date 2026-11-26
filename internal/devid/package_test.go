package devid_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/devid"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/runner"
)

// checked is what a fake VerifyFunc found of each archive it was handed:
// the names at its root, and the binary there.
type checked struct {
	archive string
	names   []string
	binary  string
}

// verifier is a VerifyFunc that notes what it was handed, failing the
// archive named fail.
type verifier struct {
	fail string
	seen []checked
}

func (v *verifier) verify(_ context.Context, j *job.Job, unpacked string, a config.Archive) error {
	entries, err := os.ReadDir(unpacked)
	if err != nil {
		return err
	}
	c := checked{archive: a.Name}
	for _, e := range entries {
		c.names = append(c.names, e.Name())
	}
	if binary, err := os.ReadFile(filepath.Join(unpacked, j.Project.Name)); err == nil {
		c.binary = string(binary)
	}
	v.seen = append(v.seen, c)
	if a.Name == v.fail {
		return errors.New("a part fails its check")
	}
	return nil
}

func TestPackage_TarWithReproducibleFlagsHoldingTheBinaryAndTheApp(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := distJob(t, m, distKit)
	built(t, j)
	v := &verifier{}

	if err := devid.Package(t.Context(), j, v.verify); err != nil {
		t.Fatalf("Package() error = %v", err)
	}

	var tars []runner.Command
	for _, c := range m.Commands() {
		if c.Name == "tar" && c.Args[0] == "--create" {
			tars = append(tars, c)
		}
	}
	want := []string{
		"--create", "--gzip", "--options", "gzip:!timestamp", "--file", filepath.Join(j.Work.Dist, "kit_1.2.3_darwin_arm64.tar.gz"), "--format", "ustar",
		"--no-mac-metadata", "--no-xattrs", "--no-acls", "--no-fflags",
		"--uid", "0", "--gid", "0", "--uname", "root", "--gname", "wheel",
		"--directory", j.Work.Stage, "kit", "Kit.app",
	}
	if len(tars) != 2 || !slices.Equal(tars[0].Args, want) || !slices.Equal(tars[0].Env, []string{"COPYFILE_DISABLE=1"}) {
		t.Fatalf("Package() ran tar %v, want twice, first %q with COPYFILE_DISABLE=1", tars, want)
	}
	if got := lines(said); !slices.Equal(got, []string{"Packaged kit_1.2.3_darwin_arm64.tar.gz", "Packaged kit_1.2.3_darwin_amd64.tar.gz"}) {
		t.Errorf("Package() said %q, want each archive packaged", got)
	}
	if exists(j.Work.Stage) || exists(j.Work.Unpacked) {
		t.Errorf("Package() left its stage or what it unpacked")
	}
}

func TestPackage_TheUnpackedArchiveIsChecked(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := distJob(t, m, distKit)
	built(t, j)
	v := &verifier{}

	if err := devid.Package(t.Context(), j, v.verify); err != nil {
		t.Fatalf("Package() error = %v", err)
	}

	want := []checked{
		{archive: "kit_1.2.3_darwin_arm64.tar.gz", names: []string{"Kit.app", "kit"}, binary: "kit for darwin/arm64\n"},
		{archive: "kit_1.2.3_darwin_amd64.tar.gz", names: []string{"Kit.app", "kit"}, binary: "kit for darwin/amd64\n"},
	}
	if !slices.EqualFunc(v.seen, want, func(a, b checked) bool {
		return a.archive == b.archive && slices.Equal(a.names, b.names) && a.binary == b.binary
	}) {
		t.Errorf("Package() had verify check %+v, want each archive unpacked, %+v", v.seen, want)
	}
}

func TestPackage_APartFailingItsCheckFails(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, said := distJob(t, m, distKit)
	built(t, j)
	v := &verifier{fail: "kit_1.2.3_darwin_arm64.tar.gz"}

	err := devid.Package(t.Context(), j, v.verify)

	if err == nil || err.Error() != "a part fails its check" {
		t.Errorf("Package() with a part failing its check = %v, want verify's failure", err)
	}
	if len(v.seen) != 1 || said.Len() != 0 {
		t.Errorf("Package() went on past the failure: checked %d archives, said %q", len(v.seen), said.String())
	}
}

func TestPackage_AnArchiveHoldingTheWrongNamesFails(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// set changes what tar unpacked into the folder into.
		set  func(t *testing.T, into string)
		want string
	}{
		{
			name: "a name missing",
			set: func(t *testing.T, into string) {
				if err := os.RemoveAll(filepath.Join(into, "Kit.app")); err != nil {
					t.Fatal(err)
				}
			},
			want: "kit_1.2.3_darwin_arm64.tar.gz holds kit at its root, not Kit.app, kit",
		},
		{
			name: "a name of its own",
			set: func(t *testing.T, into string) {
				if err := os.Rename(filepath.Join(into, "kit"), filepath.Join(into, "kit-darwin-arm64")); err != nil {
					t.Fatal(err)
				}
			},
			want: "kit_1.2.3_darwin_arm64.tar.gz holds Kit.app, kit-darwin-arm64 at its root, not Kit.app, kit",
		},
		{
			name: "nothing",
			set: func(t *testing.T, into string) {
				for _, name := range []string{"kit", "Kit.app"} {
					if err := os.RemoveAll(filepath.Join(into, name)); err != nil {
						t.Fatal(err)
					}
				}
			},
			want: "kit_1.2.3_darwin_arm64.tar.gz holds nothing at its root, not Kit.app, kit",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			j, _ := distJob(t, m, distKit)
			built(t, j)
			m.On(fakemac.Argv("tar", "-xzf"), func(c runner.Command) runner.Result {
				r := m.Simulate(c)
				tt.set(t, c.Args[3])
				return r
			})
			v := &verifier{}

			err := devid.Package(t.Context(), j, v.verify)

			e, ok := errors.AsType[*failure.Error](err)
			if !ok || e.What != tt.want || e.Fix != "" {
				t.Errorf("Package() of an archive holding the wrong names = %v, want %q", err, tt.want)
			}
			if len(v.seen) != 0 {
				t.Errorf("Package() checked the parts of an archive holding the wrong names")
			}
		})
	}
}

// cleanZip is ditto zipping without resource forks, extended attributes,
// quarantine or ACLs, then args.
func cleanZip(args ...string) []string {
	return append([]string{"ditto", "-c", "-k", "--norsrc", "--noextattr", "--noqtn", "--noacl"}, args...)
}

func TestPackage_AZipWithCleanFlags(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := distJob(t, m, distSpaceman)
	built(t, j)

	if err := devid.Package(t.Context(), j, (&verifier{}).verify); err != nil {
		t.Fatalf("Package() error = %v", err)
	}

	want := cleanZip("--keepParent", filepath.Join(j.Work.Stage, "Spaceman.app"), filepath.Join(j.Work.Dist, "Spaceman-1.2.3.zip"))
	if !slices.ContainsFunc(m.Argvs("ditto"), func(argv []string) bool { return slices.Equal(argv, want) }) {
		t.Errorf("Package() ran ditto %q, want %q", m.Argvs("ditto"), want)
	}
}

func TestPackage_AZipOfSeveralNamesZipsWhatTheStageHolds(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	j, _ := distJob(t, m, strings.Replace(distSpaceman, "[package]", `[binary]
kind = "other"
identifier = "com.example.spaceman.cli"
targets = ["darwin/arm64"]
build = "make cli {out}"
version = "spaceman {version}"

[package]`, 1))
	built(t, j)
	v := &verifier{}

	if err := devid.Package(t.Context(), j, v.verify); err != nil {
		t.Fatalf("Package() error = %v", err)
	}

	want := cleanZip(j.Work.Stage, filepath.Join(j.Work.Dist, "Spaceman-1.2.3.zip"))
	if !slices.ContainsFunc(m.Argvs("ditto"), func(argv []string) bool { return slices.Equal(argv, want) }) {
		t.Errorf("Package() ran ditto %q, want %q", m.Argvs("ditto"), want)
	}
	if len(v.seen) != 1 || !slices.Equal(v.seen[0].names, []string{"Spaceman.app", "spaceman"}) {
		t.Errorf("Package() unpacked %+v, want the binary and the app at the zip's root", v.seen)
	}
}
