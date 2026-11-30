package job_test

import (
	"slices"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/job"
)

func TestTagRelease_TheTagsOwnBookkeeping(t *testing.T) {
	t.Parallel()
	listed := []config.Bookkeeping{{Path: "CHANGELOG.md"}}
	tests := []struct {
		name string
		// commit is the job's: the tag's, whose config it has, or "" where it
		// has the checkout's, as the tag holds no .press.toml.
		commit string
		want   []config.Bookkeeping
	}{
		{name: "the tag's config", commit: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", want: listed},
		{name: "the checkout's config, the tag holding none", commit: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			j := &job.Job{Project: config.Project{Bookkeeping: listed}, Version: "1.2.3", Tag: "v1.2.3", Commit: tt.commit}

			r := j.TagRelease()

			if r.Tag != "v1.2.3" || r.Version != "1.2.3" || !slices.Equal(r.Bookkeeping, tt.want) {
				t.Errorf("TagRelease() with %s = %+v, want v1.2.3, 1.2.3 and the bookkeeping %+v", tt.name, r, tt.want)
			}
		})
	}
}
