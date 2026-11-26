package logs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// keepFor is how long a log is kept, as a kept release is.
const keepFor = 30 * 24 * time.Hour

// release is what a release's log is named after: a version, or an App Store
// project's own marketing version of up to three numbers.
const release = `(?:[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?|[0-9]+(?:\.[0-9]+){0,2})`

// stamp is the layout of the time in a log's name that isn't a release's.
const stamp = "20060102-150405"

// ReleasePath is a release's log, in the logs folder dir: one every verb of
// the release shares, named after the project and the version.
func ReleasePath(dir, name, version string) string {
	return filepath.Join(dir, name+"-"+version+".log")
}

// RunPath is the log of a run that's no release's, such as sign --dev's,
// named after the project, the verb and when it began, as the Mac's clock
// read at.
func RunPath(dir, name, verb string, at time.Time) string {
	return filepath.Join(dir, name+"-"+verb+"-"+at.Format(stamp)+".log")
}

// Prune removes the logs of the project name in dir last written more than 30
// days before now, a release's and every other run's, but keep, the log being
// written. No other file goes, another project's logs included. A dir that
// isn't there holds nothing to prune.
func Prune(dir, name, keep string, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("prune the logs: %w", err)
	}
	mine := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `(?:-` + release + `|-[a-z]+-[0-9]{8}-[0-9]{6})?\.log$`)
	var errs []error
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if path == keep || !e.Type().IsRegular() || !mine.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if now.Sub(info.ModTime()) <= keepFor {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("prune the logs: %w", err)
	}
	return nil
}
