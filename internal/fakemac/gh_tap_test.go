package fakemac_test

import (
	"encoding/base64"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/fakemac"
	"github.com/leeovery/press/internal/tap"
)

const formula = "class ExampleTool < Formula\n  version \"1.2.3\"\nend\n"

// dispatch sends the tap p, as gh api does with the body in a file.
func dispatch(t *testing.T, m *fakemac.Mac, p tap.Payload) {
	t.Helper()
	body, err := p.JSON("write-formula")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tap.json")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if res := run(t, m, "gh", "api", "repos/example/homebrew-tools/dispatches", "--method", "POST", "--input", path); !res.OK() {
		t.Fatalf("gh api …/dispatches = %+v, want it sent", res)
	}
}

func payload(tool string, kind config.TapKind, version, content string) tap.Payload {
	return tap.Payload{Tool: tool, Kind: kind, Version: version, Content: content, Dispatch: "0123abcd"}
}

func TestTap_ADispatchedRunIsListedByItsTitleThenWritesTheFile(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	m.Tap.Takes, m.Tap.Late = 1, 1

	dispatch(t, m, payload("example-tool", config.TapKindFormula, "1.2.3", formula))
	missed := run(t, m, "gh", "run", "list", "-R", "example/homebrew-tools", "--workflow", "write-formula.yml", "--event", "repository_dispatch", "--limit", "20", "--json", "databaseId,displayTitle")
	listed := run(t, m, "gh", "run", "list", "-R", "example/homebrew-tools", "--workflow", "write-formula.yml", "--event", "repository_dispatch", "--limit", "20", "--json", "databaseId,displayTitle")
	going := run(t, m, "gh", "run", "view", "7001", "-R", "example/homebrew-tools", "--json", "status,conclusion")
	done := run(t, m, "gh", "run", "view", "7001", "-R", "example/homebrew-tools", "--json", "status,conclusion")

	if missed.Stdout != "[]\n" || listed.Stdout != `[{"databaseId":7001,"displayTitle":"Write formula example-tool v1.2.3 (0123abcd)"}]`+"\n" {
		t.Errorf("gh run list = %q, then %q; want the run missed once, then listed by its title", missed.Stdout, listed.Stdout)
	}
	if going.Stdout != `{"conclusion":"","status":"in_progress"}`+"\n" || done.Stdout != `{"conclusion":"success","status":"completed"}`+"\n" {
		t.Errorf("gh run view = %q, then %q; want it in progress once, then succeeded", going.Stdout, done.Stdout)
	}
	if got := m.Tap.Files["Formula/example-tool.rb"]; got != formula {
		t.Errorf("the tap's Formula/example-tool.rb = %q, want %q", got, formula)
	}
}

func TestTap_TheWorkflowRefusesAsItsScriptDoes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		files map[string]string
		p     tap.Payload
		want  string
	}{
		{
			name:  "an older version than the tap's",
			files: map[string]string{"Formula/example-tool.rb": strings.Replace(formula, "1.2.3", "1.10.0", 1)},
			p:     payload("example-tool", config.TapKindFormula, "1.2.3", formula),
			want:  "Formula/example-tool.rb holds 1.10.0, newer than 1.2.3: the tap never goes back a version.",
		},
		{
			name:  "the tool's file in the other folder",
			files: map[string]string{"Casks/example-tool.rb": "cask \"example-tool\" do\nend\n"},
			p:     payload("example-tool", config.TapKindFormula, "1.2.3", formula),
			want:  "Casks/example-tool.rb is in the way: the tap holds example-tool as a cask, so it can't take it as a formula too.",
		},
		{
			name: "a pre-release",
			p:    payload("example-tool", config.TapKindFormula, "1.2.3-rc.1", formula),
			want: `the version "1.2.3-rc.1" isn't X.Y.Z: the tap takes no pre-release.`,
		},
		{
			name: "no line for the version sent",
			p:    payload("example-tool", config.TapKindFormula, "1.2.4", formula),
			want: `the formula has no line 'version "1.2.4"' for the version sent.`,
		},
		{
			name: "a class not the tool's",
			p:    payload("example-tool", config.TapKindFormula, "1.2.3", strings.Replace(formula, "ExampleTool", "Exampletool", 1)),
			want: "the formula has no line 'class ExampleTool < Formula' for the tool example-tool.",
		},
		{
			name: "a tool whose class would start with a digit",
			p:    payload("1kit", config.TapKindFormula, "1.2.3", strings.Replace(formula, "ExampleTool", "1kit", 1)),
			want: "the formula has no line 'class 1kit < Formula' for the tool 1kit.",
		},
		{
			name: "a cask not the tool's",
			p:    payload("example-app", config.TapKindCask, "1.2.3", "cask \"other-app\" do\n  version \"1.2.3\"\nend\n"),
			want: `the cask has no line 'cask "example-app" do' for the tool example-app.`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakemac.New(t, t.TempDir())
			maps.Copy(m.Tap.Files, tt.files)

			dispatch(t, m, tt.p)
			view := run(t, m, "gh", "run", "view", "7001", "-R", "example/homebrew-tools", "--json", "status,conclusion")
			log := run(t, m, "gh", "run", "view", "7001", "-R", "example/homebrew-tools", "--log-failed")

			if view.Stdout != `{"conclusion":"failure","status":"completed"}`+"\n" || !strings.HasSuffix(log.Stdout, "write-formula: "+tt.want+"\n") {
				t.Errorf("gh run view = %q, its log %q; want it failed, saying %s", view.Stdout, log.Stdout, tt.want)
			}
		})
	}
}

func TestTap_ContentsAreGitHubsBase64InLinesOf60(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())
	text := strings.Repeat("a formula of some length\n", 4)
	m.Tap.Files["Formula/example-tool.rb"] = text

	res := run(t, m, "gh", "api", "repos/example/homebrew-tools/contents/Formula/example-tool.rb", "--jq", ".content")

	lines := strings.Split(strings.TrimSuffix(res.Stdout, "\n"), "\n")
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(lines, ""))
	if err != nil || string(decoded) != text || len(lines[0]) != 60 {
		t.Errorf("gh api …/contents = %q, want %q in base64 lines of 60", res.Stdout, text)
	}
}

func TestTap_ContentsOfAMissingFileIsGitHubs404(t *testing.T) {
	t.Parallel()
	m := fakemac.New(t, t.TempDir())

	res := run(t, m, "gh", "api", "repos/example/homebrew-tools/contents/Formula/example-tool.rb", "--jq", ".content")

	if res.Code != 1 || res.Stderr != "gh: Not Found (HTTP 404)\n" {
		t.Errorf("gh api …/contents of a missing file = %+v, want gh's 404", res)
	}
}
