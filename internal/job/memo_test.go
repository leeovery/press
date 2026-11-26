package job_test

import (
	"errors"
	"testing"

	"github.com/leeovery/press/internal/job"
)

type (
	nameKey  struct{ of string }
	countKey struct{ of string }
)

// counted is a read that counts each time it reads, giving v.
func counted(reads *int, v string) func() (string, error) {
	return func() (string, error) {
		*reads++
		return v, nil
	}
}

func TestRemember_ReadsOnceAndGivesWhatItRead(t *testing.T) {
	t.Parallel()
	m := &job.Memo{}
	reads := 0

	first, err1 := job.Remember(m, nameKey{"ferry"}, counted(&reads, "Ferry"))
	again, err2 := job.Remember(m, nameKey{"ferry"}, counted(&reads, "another"))

	if first != "Ferry" || again != "Ferry" || err1 != nil || err2 != nil || reads != 1 {
		t.Errorf("Remember() twice = %q, %q, %v, %v, read %d times, want Ferry twice, read once", first, again, err1, err2, reads)
	}
}

func TestRemember_EachKeyIsItsOwn(t *testing.T) {
	t.Parallel()
	m := &job.Memo{}
	reads := 0

	name, _ := job.Remember(m, nameKey{"ferry"}, counted(&reads, "Ferry"))
	other, _ := job.Remember(m, nameKey{"other"}, counted(&reads, "Other"))
	count, _ := job.Remember(m, countKey{"ferry"}, func() (int, error) { reads++; return 2, nil })

	if name != "Ferry" || other != "Other" || count != 2 || reads != 3 {
		t.Errorf("Remember() of three keys = %q, %q, %d, read %d times, want each read once", name, other, count, reads)
	}
}

func TestRemember_AReadThatFailsIsReadAgain(t *testing.T) {
	t.Parallel()
	m := &job.Memo{}
	failed := errors.New("xcodebuild failed")

	_, err := job.Remember(m, nameKey{"ferry"}, func() (string, error) { return "", failed })
	got, again := job.Remember(m, nameKey{"ferry"}, func() (string, error) { return "Ferry", nil })

	if !errors.Is(err, failed) || got != "Ferry" || again != nil {
		t.Errorf("Remember() after a failed read = %q, %v (first %v), want Ferry read again", got, again, err)
	}
}

func TestRemember_NoMemoReadsEachTime(t *testing.T) {
	t.Parallel()
	reads := 0

	for range 2 {
		if _, err := job.Remember(nil, nameKey{"ferry"}, counted(&reads, "Ferry")); err != nil {
			t.Fatal(err)
		}
	}

	if reads != 2 {
		t.Errorf("Remember() with no memo read %d times, want each asking read", reads)
	}
}
