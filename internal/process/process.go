// Package process is a project's process: the workflows press run runs, each
// an ordered list of blocks, taken from the user's processes.toml or written
// in the project's .press.toml, and checked by the order rules
// (docs/design/phase-2-plan.md §9.3). Press holds no process of its own: what this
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
	// Schema is the schema of the project's .press.toml: schema 1's has no
	// process.
	Schema int
}

// Workflow is a named, ordered list of blocks, as press run <workflow> runs
// it.
type Workflow struct {
	Name   string
	Blocks []config.Block
}

// Resolve is p's process: the one ps names p picks, or p's own workflows,
// checked by every order rule for what p builds and ships, each block once
// in a workflow among them. A project with neither has no process, one with
// no workflows, and no error: each block runs alone on it.
func Resolve(p config.Project, ps config.Processes) (Process, error) {
	if p.Process == "" && p.Workflows == nil {
		return Process{Schema: p.Schema}, nil
	}
	proc, err := pick(p, ps)
	if err != nil {
		return Process{}, err
	}
	c := checker{proc: proc, p: p, others: slices.DeleteFunc(ps.Names(), func(n string) bool { return n == proc.Name })}
	if err := c.check(); err != nil {
		return Process{}, err
	}
	proc.Schema = p.Schema
	return proc, nil
}

// BuildWorkflow is the one workflow that builds and keeps: in a process
// that publishes, the blocks press runs again to build a tag whose kept
// build doesn't fit it. It's false where no workflow, or more than one,
// builds and keeps, as only a process that doesn't publish may have.
func (proc Process) BuildWorkflow() (Workflow, bool) {
	found := proc.buildingAndKeeping()
	if len(found) != 1 {
		return Workflow{}, false
	}
	return Workflow{Name: found[0].Name, Blocks: slices.Clone(found[0].Blocks)}, true
}

// Building are proc's workflows that build and keep the release between
// them, to be run in turn: the one that builds and keeps; else the first
// run, from a workflow that builds, of those after it in proc's order that
// each take up where the last left off in route's chain, to one that
// keeps. It's none where no such run is there.
func (proc Process) Building(route config.Route) []Workflow {
	if w, ok := proc.BuildWorkflow(); ok {
		return []Workflow{w}
	}
	for i, w := range proc.Workflows {
		if !w.Builds() {
			continue
		}
		if run := proc.runFrom(Chain(route), i); run != nil {
			return run
		}
	}
	return nil
}

// runFrom is the run of proc's workflows from its i'th, which builds, then
// each after it that doesn't, starting past where the last ended in chain,
// to one that keeps; none where none keeps.
func (proc Process) runFrom(chain []config.Block, i int) []Workflow {
	run := []Workflow{proc.Workflows[i]}
	keeps := func() bool { return slices.Contains(run[len(run)-1].Blocks, config.BlockKeep) }
	for _, w := range proc.Workflows[i+1:] {
		if keeps() {
			break
		}
		last := run[len(run)-1].Blocks
		if !w.Builds() && slices.Index(chain, w.Blocks[0]) > slices.Index(chain, last[len(last)-1]) {
			run = append(run, w)
		}
	}
	if !keeps() {
		return nil
	}
	return run
}

// Check refuses w, a workflow of proc, where it breaks an order rule for
// the project p: as HEAD's build workflow may, for a tag's config that asks
// more of it than HEAD's, or HEAD's publishing workflow, holding tap, for a
// tag's config that ships no formula or cask.
func (proc Process) Check(w Workflow, p config.Project) error {
	c := checker{proc: proc, p: p}
	if err := c.checkWorkflow(w); err != nil {
		return err
	}
	if slices.Contains(w.Blocks, config.BlockTap) && p.Outputs.Tap() == nil {
		return c.tapWithoutOutput(w)
	}
	return nil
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
			fmt.Sprintf("write %s, with [%s] and its workflows (%s)", ps.Path, p.Process, failure.Doc("reference/processes-toml.md")),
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
// blocks of the project's route, once each, in their chain's order, and,
// where it builds, publishing nothing and holding what each needs; then one
// workflow that builds and keeps where the process publishes; then a tap
// where the project ships a formula or cask, and only there.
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
// there twice, runs out of its chain's order, or, where w builds, publishes
// or lacks a block it needs.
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
	if w.Publishes() {
		return c.buildsAndPublishes(w)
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

// buildsAndPublishes refuses w for building and publishing: a workflow that
// builds runs before the tag, and one that publishes after it, as the
// release tool tags between them.
func (c checker) buildsAndPublishes(w Workflow) error {
	key := c.proc.key(w)
	publishing := slices.DeleteFunc(slices.Clone(w.Blocks), func(b config.Block) bool { return !Publishes(b) })
	return refuse(
		fmt.Sprintf("%s: %s builds and publishes, but a workflow that builds runs before the tag, and publishing after it", c.proc.Source, key),
		c.fix(fmt.Sprintf("move %s out of %s, into a workflow of their own, run after the tag", config.JoinBlocks(publishing), key)),
	)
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
		"build and keep in exactly one workflow: press runs it again to build a tag its kept release doesn't fit",
	)
}

// checkTap refuses a tap with no formula or cask to push, and a formula or
// cask no workflow taps.
func (c checker) checkTap() error {
	i := slices.IndexFunc(c.proc.Workflows, func(w Workflow) bool { return slices.Contains(w.Blocks, config.BlockTap) })
	out := c.p.Outputs.Tap()
	switch {
	case i >= 0 && out == nil:
		return c.tapWithoutOutput(c.proc.Workflows[i])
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

// tapWithoutOutput refuses w for holding tap where the project ships no
// formula or cask for it to push.
func (c checker) tapWithoutOutput(w Workflow) error {
	key := c.proc.key(w)
	give := "give " + c.p.Name + " an [output.formula] or [output.cask]"
	fix := give + ", or take tap out of " + key
	if c.proc.Name != "" {
		fix = c.fix("take tap out of "+key) + "; or " + give
	}
	return refuse(fmt.Sprintf("%s: %s holds tap, and %s has no formula or cask for it to push", c.proc.Source, key, c.p.Name), fix)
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
