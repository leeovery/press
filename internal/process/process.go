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
// checked by every order rule for what p builds and ships, each block once
// in a workflow among them. A project with neither has no process, the zero
// Process, and no error: each block runs alone on it.
func Resolve(p config.Project, ps config.Processes) (Process, error) {
	if p.Process == "" && p.Workflows == nil {
		return Process{}, nil
	}
	proc, err := pick(p, ps)
	if err != nil {
		return Process{}, err
	}
	c := checker{proc: proc, p: p, others: slices.DeleteFunc(ps.Names(), func(n string) bool { return n == proc.Name })}
	if err := c.check(); err != nil {
		return Process{}, err
	}
	return proc, nil
}

// BuildWorkflow is the one workflow that builds and keeps, up to keep: in a
// process that publishes, the blocks press runs again to build a tag whose
// kept build doesn't fit it. It's false where no workflow, or more than one,
// builds and keeps, as only a process that doesn't publish may have.
func (proc Process) BuildWorkflow() (Workflow, bool) {
	found := proc.buildingAndKeeping()
	if len(found) != 1 {
		return Workflow{}, false
	}
	w := found[0]
	return Workflow{Name: w.Name, Blocks: slices.Clone(w.Blocks[:slices.Index(w.Blocks, config.BlockKeep)+1])}, true
}

// IsZero reports whether proc is no process: the project's config names
// none and writes none of its own.
func (proc Process) IsZero() bool { return proc.Workflows == nil }

// Find is proc's workflow named name, and whether proc has it.
func (proc Process) Find(name string) (Workflow, bool) {
	i := slices.IndexFunc(proc.Workflows, func(w Workflow) bool { return w.Name == name })
	if i < 0 {
		return Workflow{}, false
	}
	return proc.Workflows[i], true
}

// Names are proc's workflows' names, in its file's order.
func (proc Process) Names() []string {
	names := make([]string, len(proc.Workflows))
	for i, w := range proc.Workflows {
		names[i] = w.Name
	}
	return names
}

// Holding is proc's first workflow holding b, and whether one does.
func (proc Process) Holding(b config.Block) (Workflow, bool) {
	i := slices.IndexFunc(proc.Workflows, func(w Workflow) bool { return slices.Contains(w.Blocks, b) })
	if i < 0 {
		return Workflow{}, false
	}
	return proc.Workflows[i], true
}

// Blocks are the blocks proc's workflows hold, each once, in the order of
// route's chain.
func (proc Process) Blocks(route config.Route) []config.Block {
	return slices.DeleteFunc(Chain(route), func(b config.Block) bool {
		return !slices.ContainsFunc(proc.Workflows, func(w Workflow) bool { return slices.Contains(w.Blocks, b) })
	})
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

// checker checks proc by the order rules for the project p, which takes it.
type checker struct {
	proc Process
	p    config.Project
	// others are the processes processes.toml has but proc, which p could
	// name in its place.
	others []string
}

// check refuses c's process where it breaks an order rule: each workflow's
// blocks of the project's route, once each, in their chain's order, and
// holding what each needs where it builds; then one workflow that builds
// and keeps where the process publishes; then a tap where the project ships
// a formula or cask, and only there.
func (c checker) check() error {
	for _, w := range c.proc.Workflows {
		if err := c.checkWorkflow(w); err != nil {
			return err
		}
	}
	if err := c.checkPublishing(); err != nil {
		return err
	}
	return c.checkTap()
}

// checkWorkflow refuses w where a block isn't of the project's route, is
// there twice, runs out of its chain's order, or, where w builds, lacks a
// block it needs.
func (c checker) checkWorkflow(w Workflow) error {
	route := c.p.Route()
	order := Chain(route)
	key := c.proc.key(w)
	for i, b := range w.Blocks {
		switch {
		case !OnRoute(b, route):
			return refuse(
				fmt.Sprintf("%s: %s holds %s, %s block, and %s is %s project, whose blocks are %s",
					c.proc.Source, key, b, routed(other(route)), c.p.Name, routed(route), config.JoinBlocks(order)),
				c.fix(fmt.Sprintf("take %s out of %s", b, key)),
			)
		case slices.Contains(w.Blocks[:i], b):
			return refuse(fmt.Sprintf("%s: %s holds %s twice", c.proc.Source, key, b), fmt.Sprintf("take one %s out of %s: each block runs once in a workflow", b, key))
		case i > 0 && slices.Index(order, b) < slices.Index(order, w.Blocks[i-1]):
			return refuse(
				fmt.Sprintf("%s: %s runs %s before %s", c.proc.Source, key, w.Blocks[i-1], b),
				fmt.Sprintf("run %s project's blocks in their order, any left out: %s", routed(route), config.JoinBlocks(order)),
			)
		}
	}
	if !w.Builds() {
		return nil
	}
	// The blocks are in their chain's order by now, and each need comes
	// before its block in the chain, so a need held is a need held before.
	for _, b := range w.Blocks {
		for _, n := range needs(b) {
			if n.when.holds(c.p) && !slices.Contains(w.Blocks, n.block) {
				return c.lacks(w, b, n)
			}
		}
	}
	return nil
}

// lacks refuses w, which builds, for holding b without n before it. A need
// only some projects have is the project's to put right as well as the
// process's.
func (c checker) lacks(w Workflow, b config.Block, n need) error {
	key := c.proc.key(w)
	why := n.when.because(c.p)
	fix := fmt.Sprintf("add %s to %s, before %s", n.block, key, b)
	if why != "" {
		fix = c.fix(fix)
	}
	return refuse(fmt.Sprintf("%s: %s builds, so %s needs %s before it%s", c.proc.Source, key, b, n.block, why), fix)
}

// checkPublishing refuses a process that publishes without exactly one
// workflow that builds and keeps, which press runs again to build a tag.
func (c checker) checkPublishing() error {
	if !slices.ContainsFunc(c.proc.Workflows, Workflow.Publishes) {
		return nil
	}
	found := c.proc.buildingAndKeeping()
	if len(found) == 1 {
		return nil
	}
	why := "no workflow builds and keeps"
	if len(found) > 1 {
		keys := make([]string, len(found))
		for i, w := range found {
			keys[i] = c.proc.key(w)
		}
		why = strings.Join(keys, ", ") + " each build and keep"
	}
	label := c.proc.Name
	if label == "" {
		label = "[workflows]"
	}
	return refuse(
		fmt.Sprintf("%s: %s publishes, and %s", c.proc.Source, label, why),
		"build and keep in exactly one workflow: press runs it again to build a tag its kept build doesn't fit",
	)
}

// checkTap refuses a tap with no formula or cask to push, and a formula or
// cask no workflow taps.
func (c checker) checkTap() error {
	i := slices.IndexFunc(c.proc.Workflows, func(w Workflow) bool { return slices.Contains(w.Blocks, config.BlockTap) })
	out := c.p.Outputs.Tap()
	switch {
	case i >= 0 && out == nil:
		key := c.proc.key(c.proc.Workflows[i])
		give := "give " + c.p.Name + " an [output.formula] or [output.cask]"
		fix := give + ", or take tap out of " + key
		if c.proc.Name != "" {
			fix = c.fix("take tap out of "+key) + "; or " + give
		}
		return refuse(fmt.Sprintf("%s: %s holds tap, and %s has no formula or cask for it to push", c.proc.Source, key, c.p.Name), fix)
	case i < 0 && out != nil:
		where := "its own [workflows]"
		if c.proc.Name != "" {
			where = "process " + c.proc.Name + " in " + c.proc.Source
		}
		add := "add tap to the workflow that publishes, after github-release"
		drop := fmt.Sprintf("take [output.%s] out", out.Kind)
		fix := add + ", or " + drop
		if c.proc.Name != "" {
			fix = c.fix(add) + "; or " + drop
		}
		return refuse(fmt.Sprintf("%s ships a %s, and no workflow of %s holds tap to push it", c.p.Source, out.Kind, where), fix)
	}
	return nil
}

// fix is edit, a change to the process, as a fix: the project's own lists
// are its alone to change, but other projects may take a named process
// too, so naming another comes first.
func (c checker) fix(edit string) string {
	if c.proc.Name == "" {
		return edit
	}
	another := "add a process for " + c.p.Name + " to processes.toml, and name it in " + c.p.Source
	if len(c.others) > 0 {
		another = "name another process in " + c.p.Source + ", as " + orList(c.others)
	}
	return another + "; or " + edit + ", though other projects may take " + c.proc.Name + " too"
}

// buildingAndKeeping are proc's workflows that build and keep.
func (proc Process) buildingAndKeeping() []Workflow {
	var found []Workflow
	for _, w := range proc.Workflows {
		if w.Builds() && slices.Contains(w.Blocks, config.BlockKeep) {
			found = append(found, w)
		}
	}
	return found
}

// key is w as its file names it: go-tool.prepare, or workflows.prepare.
func (proc Process) key(w Workflow) string {
	if proc.Name == "" {
		return "workflows." + w.Name
	}
	return proc.Name + "." + w.Name
}

// Builds reports whether w holds a block that builds.
func (w Workflow) Builds() bool { return slices.ContainsFunc(w.Blocks, Builds) }

// Publishes reports whether w holds a block that publishes.
func (w Workflow) Publishes() bool { return slices.ContainsFunc(w.Blocks, Publishes) }

// PublishesAlone reports whether every block of w publishes.
func (w Workflow) PublishesAlone() bool {
	return !slices.ContainsFunc(w.Blocks, func(b config.Block) bool { return !Publishes(b) })
}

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

// orList lists names as choices: "mac-app", "mac-app or ios-app", "a, b or
// c".
func orList(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// refuse is a config error saying what, with fix.
func refuse(what, fix string) error {
	return &failure.Error{Kind: failure.KindConfig, What: what, Fix: fix}
}
