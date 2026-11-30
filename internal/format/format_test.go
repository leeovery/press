package format_test

import (
	"slices"
	"testing"
	"time"

	"github.com/leeovery/press/internal/format"
)

func TestSeconds_WordsALimitInWholeSeconds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		d    time.Duration
		want string
	}{
		{d: 30 * time.Second, want: "30 seconds"},
		{d: 15 * time.Minute, want: "900 seconds"},
		{d: time.Second, want: "1 seconds"},
		{d: 1500 * time.Millisecond, want: "1 seconds"},
	}
	for _, tt := range tests {
		t.Run(tt.d.String(), func(t *testing.T) {
			t.Parallel()
			if got := format.Seconds(tt.d); got != tt.want {
				t.Errorf("Seconds(%v) = %q, want %q", tt.d, got, tt.want)
			}
		})
	}
}

func TestMinutes_WordsAWaitInWholeMinutes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		d    time.Duration
		want string
	}{
		{d: 15 * time.Minute, want: "15 minutes"},
		{d: time.Minute, want: "1 minute"},
		{d: 90 * time.Second, want: "1 minute"},
		{d: 30 * time.Minute, want: "30 minutes"},
	}
	for _, tt := range tests {
		t.Run(tt.d.String(), func(t *testing.T) {
			t.Parallel()
			if got := format.Minutes(tt.d); got != tt.want {
				t.Errorf("Minutes(%v) = %q, want %q", tt.d, got, tt.want)
			}
		})
	}
}

func TestTime_ReadsAsALogsHeaderSaysIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		at   time.Time
		want string
	}{
		{at: time.Date(2026, time.November, 26, 14, 3, 12, 0, time.UTC), want: "Thu Nov 26 14:03:12 2026"},
		{at: time.Date(2026, time.December, 1, 9, 5, 0, 0, time.UTC), want: "Tue Dec  1 09:05:00 2026"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := format.Time(tt.at); got != tt.want {
				t.Errorf("Time(%v) = %q, want %q", tt.at, got, tt.want)
			}
		})
	}
}

func TestWrap_FitsTheWidthAndNeverCutsAWord(t *testing.T) {
	t.Parallel()
	address := "https://github.com/leeovery/press/blob/main/docs/reference/account-toml.md"
	tests := []struct {
		name, text string
		width      int
		want       []string
	}{
		{name: "words", text: "one two three four", width: 9, want: []string{"one two", "three", "four"}},
		{name: "a word wider than the width", text: "write one (" + address + "); PRESS_CONFIG_DIR names another", width: 30, want: []string{"write one", "(" + address + ");", "PRESS_CONFIG_DIR names another"}},
		{name: "spaces run together", text: "  one   two  ", width: 80, want: []string{"one two"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := format.Wrap(tt.text, tt.width); !slices.Equal(got, tt.want) {
				t.Errorf("Wrap(%q, %d) = %q, want %q", tt.text, tt.width, got, tt.want)
			}
		})
	}
}
