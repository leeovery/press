package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Block is a building block of a release, as processes.toml and .press.toml
// name it. What each one does and needs is internal/process's; this is the
// word alone, so a file naming no block press has is refused as it's read.
type Block string

// The blocks press has.
const (
	BlockBuild         Block = "build"
	BlockSign          Block = "sign"
	BlockNotarise      Block = "notarise"
	BlockStaple        Block = "staple"
	BlockVerify        Block = "verify"
	BlockPackage       Block = "package"
	BlockSum           Block = "sum"
	BlockKeep          Block = "keep"
	BlockArchive       Block = "archive"
	BlockGitHubRelease Block = "github-release"
	BlockTap           Block = "tap"
	BlockTestFlight    Block = "testflight"
)

// Blocks are the blocks press has, the Developer ID route's in the order they
// run, then the App Store's, then the publishing ones.
func Blocks() []Block {
	return []Block{
		BlockBuild, BlockSign, BlockNotarise, BlockStaple, BlockVerify, BlockPackage, BlockSum, BlockKeep,
		BlockArchive, BlockGitHubRelease, BlockTap, BlockTestFlight,
	}
}

// Workflow is a named, ordered list of blocks, as press run <workflow> runs
// it.
type Workflow struct {
	Name   string
	Blocks []Block
}

// Process is a named set of workflows in processes.toml.
type Process struct {
	Name      string
	Workflows []Workflow
}

// Processes is processes.toml: the user's named processes, which a project
// picks one of by name.
type Processes struct {
	// Path is the file read, or where press looked for it.
	Path string
	// Found reports whether the file is there. It's optional: without it, a
	// project that names a process is refused once its process is resolved.
	Found bool
	// Named are the processes, in the file's order.
	Named []Process
}

// Find is the process named name, and whether ps has it.
func (ps Processes) Find(name string) (Process, bool) {
	i := slices.IndexFunc(ps.Named, func(p Process) bool { return p.Name == name })
	if i < 0 {
		return Process{}, false
	}
	return ps.Named[i], true
}

// Names are the processes' names, in the file's order.
func (ps Processes) Names() []string {
	names := make([]string, len(ps.Named))
	for i, p := range ps.Named {
		names[i] = p.Name
	}
	return names
}

// LoadProcesses reads processes.toml in the config folder dir. It's optional:
// where it isn't there, it's no processes, Found false.
func LoadProcesses(dir string) (Processes, error) {
	path := filepath.Join(dir, "processes.toml")
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Processes{Path: path}, nil
	}
	if err != nil {
		return Processes{}, configError(path+": can't be read: "+err.Error(), "")
	}
	d, root, err := parse(path, text)
	if err != nil {
		return Processes{}, err
	}
	checkSchema2(d, root, "processes.toml")
	ps := Processes{Path: path, Found: true}
	for _, name := range root.keys() {
		if name == "schema" {
			continue
		}
		ps.Named = append(ps.Named, readProcess(root, name))
	}
	if d.err != nil {
		return Processes{}, d.err
	}
	return ps, nil
}

// readProcess reads the process root's key name gives: a table of workflows.
func readProcess(root table, name string) Process {
	t, ok := root.m[name].(map[string]any)
	if _, list := root.m[name].([]any); list {
		root.d.failFix("put it under its process's name, as [go-tool]", "%s is a workflow outside a process: a process is a table of workflows", name)
		return Process{}
	}
	if !ok {
		root.d.fail("unknown key %s", name)
		return Process{}
	}
	if !slugRule.MatchString(name) {
		root.d.fail("%s names a process, and must be lower-case letters, digits and -, as go-tool", name)
	}
	return Process{Name: name, Workflows: readWorkflows(root.child(name, t))}
}

// readWorkflows reads t's workflows, in the file's order: each a list of
// blocks press has, at least one, each once.
func readWorkflows(t table) []Workflow {
	names := t.keys()
	if len(names) == 0 {
		t.d.failFix(`give it one, as prepare = ["build", "sign"]`, "%s holds no workflow", strings.TrimSuffix(t.prefix, "."))
	}
	workflows := make([]Workflow, 0, len(names))
	for _, name := range names {
		if !slugRule.MatchString(name) {
			t.d.fail("%s names a workflow, and must be lower-case letters, digits and -, as prepare", t.name(name))
		}
		workflows = append(workflows, Workflow{Name: name, Blocks: readBlocks(t, name)})
	}
	return workflows
}

// readBlocks reads the workflow t's key gives.
func readBlocks(t table, key string) []Block {
	given := t.anyStrs(key)
	if t.d.err == nil && len(given) == 0 {
		t.d.fail("%s holds no block: give at least one", t.name(key))
	}
	blocks := make([]Block, 0, len(given))
	for _, g := range given {
		b := Block(g)
		switch {
		case g == "":
			t.d.failFix("name each block as press does, as build", "%s holds an empty block", t.name(key))
		case !slices.Contains(Blocks(), b):
			t.d.fail("%s holds %s, which isn't one of press's blocks: %s", t.name(key), g, JoinBlocks(Blocks()))
		case slices.Contains(blocks, b):
			t.d.fail("%s holds %s twice: each block runs once in a workflow", t.name(key), g)
		}
		blocks = append(blocks, b)
	}
	return blocks
}

// JoinBlocks lists blocks as a message does: "build, sign, notarise".
func JoinBlocks(blocks []Block) string {
	words := make([]string, len(blocks))
	for i, b := range blocks {
		words[i] = string(b)
	}
	return strings.Join(words, ", ")
}
