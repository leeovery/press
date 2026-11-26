package tap_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/tap"
)

func TestPayload_IsWhatTheWorkflowReads(t *testing.T) {
	t.Parallel()
	p := tap.Payload{
		Tool: "kit", Kind: config.TapKindFormula, Version: "1.2.3",
		Content:  "class Kit < Formula\n  version \"1.2.3\"\nend\n",
		Dispatch: "0123abcd",
	}
	golden := filepath.Join("testdata", "payload.golden")
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}

	got, err := p.JSON("write-formula")

	if err != nil {
		t.Fatalf("JSON() error = %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("JSON() =\n%s\nwant %s:\n%s", got, golden, want)
	}
}

// githubPayloadCap is what GitHub documents a dispatch's whole JSON payload
// must stay under: 64 KB.
const githubPayloadCap = 64 << 10

func TestPayload_TheLargestFileRenderedFitsADispatch(t *testing.T) {
	t.Parallel()
	p := tap.Payload{
		Tool: strings.Repeat("t", 40), Kind: config.TapKindFormula, Version: "100.200.300",
		Content: strings.Repeat("#", tap.MaxRendered), Dispatch: "0123abcd",
	}

	body, err := p.JSON("write-formula")

	if err != nil {
		t.Fatalf("JSON() error = %v", err)
	}
	if n := len(body); n >= githubPayloadCap {
		t.Errorf("the dispatch of a %d-byte file is %d bytes, not under GitHub's %d", tap.MaxRendered, n, githubPayloadCap)
	}
}

func TestNewDispatch_IsEightHexDigitsEachTime(t *testing.T) {
	t.Parallel()
	hex := regexp.MustCompile(`^[0-9a-f]{8}$`)

	first, second := tap.NewDispatch(), tap.NewDispatch()

	if !hex.MatchString(first) || !hex.MatchString(second) || first == second {
		t.Errorf("NewDispatch() = %q, then %q; want 8 hex digits, different each time", first, second)
	}
}

func TestRunTitle_NamesTheDispatch(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		p    tap.Payload
		want string
	}{
		{name: "a formula", p: tap.Payload{Tool: "kit", Kind: config.TapKindFormula, Version: "1.2.3", Dispatch: "0123abcd"}, want: "Write formula kit v1.2.3 (0123abcd)"},
		{name: "a cask", p: tap.Payload{Tool: "sitrep", Kind: config.TapKindCask, Version: "0.12.0", Dispatch: "ffff0000"}, want: "Write cask sitrep v0.12.0 (ffff0000)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.p.RunTitle(); got != tt.want {
				t.Errorf("RunTitle() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFile_IsWhereTheWorkflowWritesIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind  config.TapKind
		token string
		want  string
	}{
		{kind: config.TapKindFormula, token: "kit", want: "Formula/kit.rb"},
		{kind: config.TapKindCask, token: "sitrep", want: "Casks/sitrep.rb"},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			t.Parallel()
			if got := tap.File(tt.kind, tt.token); got != tt.want {
				t.Errorf("File(%s, %s) = %q, want %q", tt.kind, tt.token, got, tt.want)
			}
		})
	}
}
