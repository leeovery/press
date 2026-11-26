package devid

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/job"
)

// Sum writes the archives' SHA-256 sums: into the project's checksums file,
// or, without one, each archive's into its own .sha256, kept but never
// uploaded.
func Sum(_ context.Context, j *job.Job) error {
	var archives []string
	for _, a := range j.Project.Archives(j.Version) {
		archives = append(archives, a.Name)
	}
	if name := j.Project.ChecksumsName(j.Version); name != "" {
		if err := writeSums(j.Work.Dist, name, archives); err != nil {
			return err
		}
		j.Log.Say("Summed into " + name)
		return nil
	}
	for _, a := range archives {
		if err := writeSums(j.Work.Dist, a+".sha256", []string{a}); err != nil {
			return err
		}
	}
	j.Log.Say("Summed each archive into its .sha256")
	return nil
}

// writeSums writes the sums of the archives in dist into the file name
// there.
func writeSums(dist, name string, archives []string) error {
	text, err := archive.SumsText(dist, archives)
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := os.WriteFile(filepath.Join(dist, name), []byte(text), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}
