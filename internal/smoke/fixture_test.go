//go:build !smoke

package smoke_test

import (
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/smoke"
)

const fixture = "testdata/fixture"

func TestCopyFixture_KeepsEachFilesContentAndMode(t *testing.T) {
	t.Parallel()
	dst := filepath.Join(t.TempDir(), "fixture")

	if err := smoke.CopyFixture(fixture, dst); err != nil {
		t.Fatalf("CopyFixture(%s) error = %v", fixture, err)
	}

	for _, name := range []string{".press.toml", ".gitignore", "scripts/app", "scripts/plist.sh", "cmd/smoke/main.go", "packaging/homebrew/smoke.rb"} {
		want, err := os.Stat(filepath.Join(fixture, name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.Stat(filepath.Join(dst, name))
		if err != nil {
			t.Errorf("CopyFixture left out %s: %v", name, err)
			continue
		}
		if got.Mode() != want.Mode() || got.Size() != want.Size() {
			t.Errorf("CopyFixture wrote %s as %v, %d bytes, want %v, %d bytes", name, got.Mode(), got.Size(), want.Mode(), want.Size())
		}
	}
}

func TestCopyFixture_KeepsEachScriptExecutable(t *testing.T) {
	t.Parallel()
	dst := filepath.Join(t.TempDir(), "fixture")

	if err := smoke.CopyFixture(fixture, dst); err != nil {
		t.Fatalf("CopyFixture(%s) error = %v", fixture, err)
	}

	for _, script := range []string{"scripts/app", "scripts/notify-app"} {
		info, err := os.Stat(filepath.Join(dst, script))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("CopyFixture wrote %s as %v, want it executable", script, info.Mode())
		}
	}
}

// loadFixture is the fixture's .press.toml as press reads it.
func loadFixture(t *testing.T) config.Project {
	t.Helper()
	source := filepath.Join(fixture, ".press.toml")
	text, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	p, err := config.LoadProject(source, text)
	if err != nil {
		t.Fatalf("LoadProject(%s) error = %v", source, err)
	}
	return p
}

func TestFixture_HasAProcessOfItsOwnThatBuildsThenPublishes(t *testing.T) {
	t.Parallel()

	proc, err := process.Resolve(loadFixture(t), config.Processes{})

	if err != nil || !slices.Equal(proc.Names(), []string{"prepare", "publish"}) {
		t.Fatalf("the fixture's process = %q, %v, want prepare and publish, as the smoke test runs them", proc.Names(), err)
	}
	if w, ok := proc.BuildWorkflow(); !ok || w.Name != "prepare" {
		t.Errorf("the fixture's build workflow = %q, %v, want prepare", w.Name, ok)
	}
}

func TestFixture_SignsEveryShapePressShipsInsideTheApp(t *testing.T) {
	t.Parallel()
	p := loadFixture(t)

	want := []config.Part{
		{Path: "Contents/Frameworks/SmokeKit.framework", Identifier: "io.github.leeovery.press.smoke.kit"},
		{Path: "Contents/Resources/bin/smoke-cli", Identifier: "io.github.leeovery.press.smoke.cli", Entitlements: "app/cli.entitlements"},
		{Path: "Contents/Helpers/SmokeHelper.app", Identifier: "io.github.leeovery.press.smoke.helper"},
	}
	shipped := p.Shipped()
	if len(shipped) != 1 || shipped[0].Path != "Smoke.app" {
		t.Fatalf("the fixture ships apps %+v, want Smoke.app alone", shipped)
	}
	if got := shipped[0].Inside; !reflect.DeepEqual(got, want) {
		t.Errorf("Smoke.app holds parts %+v, want %+v", got, want)
	}
}

func TestFixture_EmbedsAnAppInTheBinaryAsSwitchboardDoes(t *testing.T) {
	t.Parallel()
	p := loadFixture(t)

	embedded := p.Embedded()
	if len(embedded) != 1 || embedded[0].Path != "SmokeNotify.app" || embedded[0].Embed != "cmd/smoke/SmokeNotify.app.zip" {
		t.Fatalf("the fixture embeds %+v, want SmokeNotify.app zipped into cmd/smoke/SmokeNotify.app.zip", embedded)
	}
	if p.Binary == nil || !slices.Equal(p.Binary.Tags, []string{"notifyapp"}) {
		t.Errorf("the fixture's binary = %+v, want it built with the notifyapp tag, which embeds the zip", p.Binary)
	}
}

func TestFixture_GitIgnoresTheEmbeddedZipSoGoStampsTheBinaryUnmodified(t *testing.T) {
	t.Parallel()
	ignored, err := os.ReadFile(filepath.Join(fixture, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}

	if want := "/cmd/smoke/SmokeNotify.app.zip"; !slices.Contains(strings.Split(string(ignored), "\n"), want) {
		t.Errorf("the fixture's .gitignore doesn't hold %s", want)
	}
}

func TestFixture_ShipsABinaryForBothChipsThroughAFormula(t *testing.T) {
	t.Parallel()
	p := loadFixture(t)

	want := []config.Target{{OS: "darwin", Arch: "arm64"}, {OS: "darwin", Arch: "amd64"}}
	if p.Binary == nil || !slices.Equal(p.Binary.Targets, want) {
		t.Errorf("the fixture's binary = %+v, want one for %v", p.Binary, want)
	}
	if p.Outputs.Formula == nil || p.Outputs.Formula.Template != "packaging/homebrew/smoke.rb" {
		t.Errorf("the fixture's formula = %+v, want one from packaging/homebrew/smoke.rb", p.Outputs.Formula)
	}
}

func TestFixture_ArchivesAreNamedAsTheSmokeTestExpects(t *testing.T) {
	t.Parallel()
	p := loadFixture(t)

	var got []string
	for _, a := range p.Archives("0.0.1") {
		got = append(got, a.Name)
	}
	if want := []string{"smoke_0.0.1_darwin_arm64.tar.gz", "smoke_0.0.1_darwin_amd64.tar.gz"}; !slices.Equal(got, want) {
		t.Errorf("the fixture's archives at 0.0.1 are %q, want %q", got, want)
	}
	if got, want := p.ChecksumsName("0.0.1"), "smoke_0.0.1_checksums.txt"; got != want {
		t.Errorf("the fixture's sums at 0.0.1 are %q, want %q", got, want)
	}
}

func TestFixture_TheFormulasURLsNameEachArchive(t *testing.T) {
	t.Parallel()
	template, err := os.ReadFile(filepath.Join(fixture, "packaging/homebrew/smoke.rb"))
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for line := range strings.Lines(string(template)) {
		if url, found := strings.CutPrefix(strings.TrimSpace(line), "url "); found {
			got = append(got, path.Base(strings.ReplaceAll(strings.Trim(url, `"`), "#{version}", "0.0.1")))
		}
	}
	if want := []string{"smoke_0.0.1_darwin_arm64.tar.gz", "smoke_0.0.1_darwin_amd64.tar.gz"}; !slices.Equal(got, want) {
		t.Errorf("the formula's URLs at 0.0.1 name %q, want %q", got, want)
	}
}

func TestFixture_EachEntitlementsFileIsInTheFixture(t *testing.T) {
	t.Parallel()
	for _, app := range loadFixture(t).Apps {
		for _, part := range append([]config.Part{app.Part}, app.Inside...) {
			if part.Entitlements == "" {
				continue
			}
			if _, err := os.Stat(filepath.Join(fixture, part.Entitlements)); err != nil {
				t.Errorf("%s's entitlements: %v", part.Path, err)
			}
		}
	}
}

func TestProjects_TheCheckoutsTheSweepBuilds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		given string
		want  []string
	}{
		{
			name:  "takes each Developer ID project in ~/Code by default",
			given: "",
			want: []string{
				"/Users/someone/Code/kit", "/Users/someone/Code/mint", "/Users/someone/Code/sitrep",
				"/Users/someone/Code/spaceman", "/Users/someone/Code/stitch", "/Users/someone/Code/switchboard",
			},
		},
		{
			name:  "takes those given, separated by spaces",
			given: " /Users/someone/a  /Users/someone/b ",
			want:  []string{"/Users/someone/a", "/Users/someone/b"},
		},
		{
			name:  "reads one given from ~/ as the home",
			given: "~/Code/kit",
			want:  []string{"/Users/someone/Code/kit"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := smoke.Projects(tt.given, "/Users/someone"); !slices.Equal(got, tt.want) {
				t.Errorf("Projects(%q) = %q, want %q", tt.given, got, tt.want)
			}
		})
	}
}
