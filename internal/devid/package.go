package devid

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/job"
	"github.com/leeovery/press/internal/runner"
)

// VerifyFunc checks each part of the archive a, unpacked in unpacked.
type VerifyFunc func(ctx context.Context, j *job.Job, unpacked string, a config.Archive) error

// Package makes the archives, then unpacks each and checks it with verify.
func Package(ctx context.Context, j *job.Job, verify VerifyFunc) error {
	for _, a := range j.Project.Archives(j.Version) {
		if err := packageOne(ctx, j, a, verify); err != nil {
			return err
		}
		j.Log.Say("Packaged " + a.Name)
	}
	return nil
}

// packageOne makes the archive a in dist from a stage holding what it
// ships, then checks it as it ships.
func packageOne(ctx context.Context, j *job.Job, a config.Archive, verify VerifyFunc) error {
	w := j.Work
	into := filepath.Join(w.Dist, a.Name)
	if err := os.Remove(into); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("package %s: %w", a.Name, err)
	}
	names := archiveNames(j.Project, a)
	if err := stage(ctx, j, a); err != nil {
		return err
	}
	pack := archive.Zip
	if archive.IsTar(a.Name) {
		pack = archive.Tar
	}
	if err := pack(ctx, j.Runner, into, w.Stage, names); err != nil {
		return err
	}
	if err := os.RemoveAll(w.Stage); err != nil {
		return fmt.Errorf("package %s: %w", a.Name, err)
	}
	return checkArchive(ctx, j, into, a, verify)
}

// archiveNames are what the archive a holds at its root: the binary, named
// as the project, then each app.
func archiveNames(p config.Project, a config.Archive) []string {
	var names []string
	if a.Binary != nil {
		names = append(names, p.Name)
	}
	for _, app := range a.Apps {
		names = append(names, app.Path)
	}
	return names
}

// stage lays out in an empty stage what the archive a ships: its binary,
// and a copy of each app.
func stage(ctx context.Context, j *job.Job, a config.Archive) error {
	w := j.Work
	if err := emptyFolder(w.Stage); err != nil {
		return fmt.Errorf("stage %s: %w", a.Name, err)
	}
	if a.Binary != nil {
		if err := copyBinary(w.Binary(*a.Binary, j.Project.Name), filepath.Join(w.Stage, j.Project.Name)); err != nil {
			return fmt.Errorf("stage %s: %w", a.Name, err)
		}
	}
	for _, app := range a.Apps {
		c := runner.Command{Name: "ditto", Args: []string{filepath.Join(w.Apps, app.Path), filepath.Join(w.Stage, app.Path)}}
		if _, err := runner.Must(ctx, j.Runner, c, "ditto couldn't copy "+app.Path); err != nil {
			return err
		}
	}
	return nil
}

// checkArchive unpacks the archive at path, as it ships, refusing one whose
// root holds other than what a ships, and has verify check each part. The
// flags the archive is made with keep AppleDouble files out of it: unpacking
// folds any back into extended attributes, so none would show here.
func checkArchive(ctx context.Context, j *job.Job, path string, a config.Archive, verify VerifyFunc) error {
	unpacked := j.Work.Unpacked
	if err := emptyFolder(unpacked); err != nil {
		return fmt.Errorf("unpack %s: %w", a.Name, err)
	}
	if err := archive.Unpack(ctx, j.Runner, path, unpacked); err != nil {
		return err
	}
	entries, err := os.ReadDir(unpacked)
	if err != nil {
		return fmt.Errorf("unpack %s: %w", a.Name, err)
	}
	found := make([]string, len(entries))
	for i, e := range entries {
		found[i] = e.Name()
	}
	want := slices.Sorted(slices.Values(archiveNames(j.Project, a)))
	if !slices.Equal(found, want) {
		return failure.Fail(fmt.Sprintf("%s holds %s at its root, not %s", a.Name, listOr(found, "nothing"), strings.Join(want, ", ")), "")
	}
	if err := verify(ctx, j, unpacked, a); err != nil {
		return err
	}
	if err := os.RemoveAll(unpacked); err != nil {
		return fmt.Errorf("unpack %s: %w", a.Name, err)
	}
	return nil
}

// listOr is names, a comma between each, or none where there are none.
func listOr(names []string, none string) string {
	if len(names) == 0 {
		return none
	}
	return strings.Join(names, ", ")
}

// emptyFolder makes dir an empty folder.
func emptyFolder(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

// copyBinary copies the binary from to to with its mode and modification
// time, as the archive then records them.
func copyBinary(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, werr := io.Copy(dst, src)
	if err := errors.Join(werr, dst.Close()); err != nil {
		return err
	}
	if err := os.Chmod(to, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
