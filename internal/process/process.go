// Package process is a project's process: the workflows press run runs, each
// an ordered list of blocks, taken from the user's processes.toml or written
// in the project's .press.toml, and checked by the order rules
// (docs/phase-2-plan.md §9.3). Press holds no process of its own: what this
// package knows is each block's route, its chain's order and what it needs.
package process

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

// Process is a project's process, resolved and checked.
type Process struct {
	// Name is the process in processes.toml the project names, "" where the
	// project writes its own workflows.
	Name string
	// Source is the file the workflows are in: processes.toml, or the
	// project's .press.toml.
	Source    string
	Workflows []Workflow
}

// Workflow is a named, ordered list of blocks, as press run <workflow> runs
// it.
type Workflow struct {
	Name   string
	Blocks []config.Block
}

// Resolve is p's process: the one ps names p picks, or p's own workflows,
// checked by the order rules for what p builds and ships. A project with
// neither has no process, the zero Process, and no error: each block runs
// alone on it.
func Resolve(p config.Project, ps config.Processes) (Process, error) {
	if p.Process == "" && p.Workflows == nil {
		return Process{}, nil
	}
	proc, err := pick(p, ps)
	if err != nil {
		return Process{}, err
	}
	if err := proc.check(p); err != nil {
		return Process{}, err
	}
	return proc, nil
}

// BuildWorkflow is the one workflow that builds and keeps, up to keep: the
// blocks press runs again to build a tag whose kept build doesn't fit it.
// It's false where no one workflow builds and keeps, as in a process that
// doesn't publish.
func (proc Process) BuildWorkflow() (Workflow, bool) {
	found := proc.buildingAndKeeping()
	if len(found) != 1 {
		return Workflow{}, false
	}
	w := found[0]
	return Workflow{Name: w.Name, Blocks: slices.Clone(w.Blocks[:slices.Index(w.Blocks, config.BlockKeep)+1])}, true
}

// pick is the process p takes: the one it names in ps, or its own.
func pick(p config.Project, ps config.Processes) (Process, error) {
	if p.Process == "" {
		return Process{Source: p.Source, Workflows: copied(p.Workflows)}, nil
	}
	if !ps.Found {
		return Process{}, refuse(
			fmt.Sprintf("%s names process %s, and %s has no processes.toml", p.Source, p.Process, filepath.Dir(ps.Path)),
			fmt.Sprintf("write %s, with [%s] and its workflows (docs/phase-2-plan.md §9.2)", ps.Path, p.Process),
		)
	}
	named, ok := ps.Find(p.Process)
	if !ok {
		return Process{}, refuse(fmt.Sprintf("%s has no process %s, which %s names", ps.Path, p.Process, p.Source), lacking(ps, p.Process))
	}
	return Process{Name: named.Name, Source: ps.Path, Workflows: copied(named.Workflows)}, nil
}

// lacking is the fix where ps lacks the process name: the ones it has.
func lacking(ps config.Processes, name string) string {
	if len(ps.Named) == 0 {
		return "add [" + name + "] to it, with its workflows"
	}
	return "it has " + strings.Join(ps.Names(), ", ") + ": name one of them, or add [" + name + "] to it"
}

// copied are workflows as the process holds them, each list its own.
func copied(workflows []config.Workflow) []Workflow {
	out := make([]Workflow, len(workflows))
	for i, w := range workflows {
		out[i] = Workflow{Name: w.Name, Blocks: slices.Clone(w.Blocks)}
	}
	return out
}

// check refuses proc where it breaks an order rule for p: each workflow's
// blocks of p's route, in their chain's order, and holding what each needs
// where it builds; then one workflow that builds and keeps where proc
// publishes; then a tap where p ships a formula or cask, and only there.
func (proc Process) check(p config.Project) error {
	for _, w := range proc.Workflows {
		if err := proc.checkWorkflow(p, w); err != nil {
			return err
		}
	}
	if err := proc.checkPublishing(); err != nil {
		return err
	}
	return proc.checkTap(p)
}

// checkWorkflow refuses w where a block isn't of p's route, runs out of its
// chain's order, or, where w builds, lacks a block it needs.
func (proc Process) checkWorkflow(p config.Project, w Workflow) error {
	route := p.Route()
	order := chain(route)
	for i, b := range w.Blocks {
		if !runsOn(b, route) {
			return refuse(
				fmt.Sprintf("%s: %s holds %s, %s block, and %s is %s project", proc.Source, proc.key(w), b, routed(other(route)), p.Name, routed(route)),
				fmt.Sprintf("%s project's blocks are %s", routed(route), join(order)),
			)
		}
		if i > 0 && slices.Index(order, b) < slices.Index(order, w.Blocks[i-1]) {
			return refuse(
				fmt.Sprintf("%s: %s runs %s before %s", proc.Source, proc.key(w), w.Blocks[i-1], b),
				fmt.Sprintf("run %s project's blocks in their order, any left out: %s", routed(route), join(order)),
			)
		}
	}
	if !w.builds() {
		return nil
	}
	// The blocks are in their chain's order by now, and each need comes
	// before its block in the chain, so a need held is a need held before.
	for _, b := range w.Blocks {
		for _, n := range needs(b) {
			if n.when.holds(p) && !slices.Contains(w.Blocks, n.block) {
				return refuse(
					fmt.Sprintf("%s: %s builds, so %s needs %s before it%s", proc.Source, proc.key(w), b, n.block, n.when.because(p)),
					fmt.Sprintf("add %s to %s, before %s", n.block, proc.key(w), b),
				)
			}
		}
	}
	return nil
}

// checkPublishing refuses a process that publishes without exactly one
// workflow that builds and keeps, which press runs again to build a tag.
func (proc Process) checkPublishing() error {
	if !slices.ContainsFunc(proc.Workflows, Workflow.publishes) {
		return nil
	}
	found := proc.buildingAndKeeping()
	if len(found) == 1 {
		return nil
	}
	why := "no workflow builds and keeps"
	if len(found) > 1 {
		names := make([]string, len(found))
		for i, w := range found {
			names[i] = w.Name
		}
		why = strings.Join(names, ", ") + " each build and keep"
	}
	return refuse(
		fmt.Sprintf("%s: %s publishes, and %s", proc.Source, proc.table(), why),
		"build and keep in exactly one workflow: press runs it again to build a tag its kept build doesn't fit",
	)
}

// checkTap refuses a tap with no formula or cask to push, and a formula or
// cask no workflow taps.
func (proc Process) checkTap(p config.Project) error {
	i := slices.IndexFunc(proc.Workflows, func(w Workflow) bool { return slices.Contains(w.Blocks, config.BlockTap) })
	out := p.Outputs.Tap()
	switch {
	case i >= 0 && out == nil:
		key := proc.key(proc.Workflows[i])
		return refuse(
			fmt.Sprintf("%s: %s holds tap, and %s has no formula or cask for it to push", proc.Source, key, p.Name),
			"give "+p.Name+" an [output.formula] or [output.cask], or take tap out of "+key,
		)
	case i < 0 && out != nil:
		return refuse(
			fmt.Sprintf("%s ships a %s, and no workflow of %s holds tap to push it", p.Source, out.Kind, proc.named()),
			fmt.Sprintf("add tap to the workflow that publishes, after github-release, or take [output.%s] out", out.Kind),
		)
	}
	return nil
}

// buildingAndKeeping are proc's workflows that build and keep.
func (proc Process) buildingAndKeeping() []Workflow {
	var found []Workflow
	for _, w := range proc.Workflows {
		if w.builds() && slices.Contains(w.Blocks, config.BlockKeep) {
			found = append(found, w)
		}
	}
	return found
}

// table is the table proc's workflows are in: the process's name, or
// workflows, the project's own.
func (proc Process) table() string {
	if proc.Name == "" {
		return "workflows"
	}
	return proc.Name
}

// key is w as its file names it: go-tool.prepare, or workflows.prepare.
func (proc Process) key(w Workflow) string { return proc.table() + "." + w.Name }

// named is proc as a message about the project names it: process go-tool in
// processes.toml, or its own [workflows].
func (proc Process) named() string {
	if proc.Name == "" {
		return "its own [workflows]"
	}
	return "process " + proc.Name + " in " + proc.Source
}

// builds reports whether w holds a block that builds.
func (w Workflow) builds() bool { return slices.ContainsFunc(w.Blocks, builds) }

// publishes reports whether w holds a block that publishes.
func (w Workflow) publishes() bool { return slices.ContainsFunc(w.Blocks, publishes) }

// other is the route that isn't route.
func other(route config.Route) config.Route {
	if route == config.RouteAppStore {
		return config.RouteDeveloperID
	}
	return config.RouteAppStore
}

// routed is route with its article: "a Developer ID", "an App Store".
func routed(route config.Route) string {
	if route == config.RouteAppStore {
		return "an " + route.String()
	}
	return "a " + route.String()
}

// join lists blocks as a message does: "build, sign, notarise".
func join(blocks []config.Block) string {
	words := make([]string, len(blocks))
	for i, b := range blocks {
		words[i] = string(b)
	}
	return strings.Join(words, ", ")
}

// refuse is a config error saying what, with fix.
func refuse(what, fix string) error {
	return &failure.Error{Kind: failure.KindConfig, What: what, Fix: fix}
}
