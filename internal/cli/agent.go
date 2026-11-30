package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/guide"
	"github.com/leeovery/press/internal/pipeline"
	"github.com/leeovery/press/internal/process"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/version"
)

// newAgentCommand is press agent [<topic>]: the guide, this Mac's facts and
// the project's first, through do; or a topic alone, found by the start of
// its name, printed to out.
func newAgentCommand(do verbFunc, out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:  "agent [<topic>]",
		Long: agentHelp,
		Args: atMost(1, "press agent takes a topic at most"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return do(cmd.Context(), Call{})
			}
			t, err := guide.Find(args[0])
			if err != nil {
				return err
			}
			_, err = io.WriteString(out, t.Text())
			return err
		},
	}
}

func (v verbs) Agent(ctx context.Context, _ Call) error {
	_, err := io.WriteString(v.p.Stdout, guide.Header(v.agentFacts(ctx)...)+guide.Guide())
	return err
}

// mac is what press agent read of this Mac's config: each file, or the
// refusal press gives it.
type mac struct {
	dir                                  string
	account                              config.Account
	machine                              config.Machine
	processes                            config.Processes
	accountErr, machineErr, processesErr error
}

// agentFacts are this Mac's facts, then the project's where press runs in
// one: read, never written, and never failing as a whole. A part press
// can't read says so in press's words, and the rest is said all the same.
func (v verbs) agentFacts(ctx context.Context) []guide.Section {
	p := v.p
	m := mac{dir: config.Dir(p.Getenv, p.Home)}
	m.account, m.accountErr = config.LoadAccount(m.dir, p.Home)
	m.machine, m.machineErr = config.LoadMachine(m.dir, p.Home)
	m.processes, m.processesErr = config.LoadProcesses(m.dir)
	return []guide.Section{
		{Heading: "This Mac", Facts: v.macFacts(m)},
		{Heading: "This project", Facts: v.projectFacts(ctx, m)},
	}
}

// macFacts are press's version, the config folder, and what each of its
// files says.
func (v verbs) macFacts(m mac) []guide.Fact {
	facts := []guide.Fact{{Label: "press", Text: buildinfo.Version}, {Label: "config folder", Text: v.configFolder(m.dir)}}
	facts = append(facts, v.accountFacts(m)...)
	facts = append(facts, v.machineFacts(m)...)
	return append(facts, v.processesFacts(m)...)
}

// configFolder says dir, the config folder, and where it came from.
func (v verbs) configFolder(dir string) string {
	said := v.shown(dir)
	if v.p.Getenv("PRESS_CONFIG_DIR") != "" {
		said += ", from PRESS_CONFIG_DIR"
	} else {
		said += ", the default"
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		said += ", not there yet"
	}
	return said
}

// accountFacts say account.toml: its team, key and tap, and whether the
// key's file is there, never reading it; or press's refusal of it.
func (v verbs) accountFacts(m mac) []guide.Fact {
	const label = "account.toml"
	if m.accountErr != nil {
		return refused(label, filepath.Join(m.dir, label), m.accountErr)
	}
	a := m.account
	text := "schema 2: team " + a.Team + ", App Store Connect key " + a.ASC.KeyID
	if a.Tap != nil {
		text += ", tap " + a.Tap.Shown()
	} else {
		text += ", no tap"
	}
	return []guide.Fact{{Label: label, Text: text}, {Label: "key file", Text: v.there(a.ASC.Path)}}
}

// machineFacts say machine.toml: the signing keychain and whether its file
// is there, the password's variable by name alone, its file, and the logs
// folder; or press's refusal of it.
func (v verbs) machineFacts(m mac) []guide.Fact {
	const label = "machine.toml"
	path := filepath.Join(m.dir, label)
	if m.machineErr != nil {
		return refused(label, path, m.machineErr)
	}
	said := "schema 2"
	if !isThere(path) {
		said = "missing: every key takes its default"
	}
	mc := m.machine
	password := "the variable " + mc.PasswordVariable
	if mc.PasswordFile != "" {
		password += ", else the file " + v.there(mc.PasswordFile)
	} else {
		password += ", and no password file"
	}
	return []guide.Fact{
		{Label: label, Text: said},
		{Label: "keychain", Text: v.there(mc.Keychain)},
		{Label: "password", Text: password},
		{Label: "logs", Text: v.shown(mc.Logs)},
	}
}

// processesFacts say processes.toml: each process, its workflows and their
// blocks; or press's refusal of it.
func (v verbs) processesFacts(m mac) []guide.Fact {
	const label = "processes.toml"
	ps := m.processes
	switch {
	case m.processesErr != nil:
		return refused(label, filepath.Join(m.dir, label), m.processesErr)
	case !ps.Found:
		return []guide.Fact{{Label: label, Text: "missing: only a project that names a process needs it"}}
	case len(ps.Named) == 0:
		return []guide.Fact{{Label: label, Text: "schema 2, and no process"}}
	}
	facts := []guide.Fact{{Label: label, Text: "schema 2"}}
	for _, proc := range ps.Named {
		facts = append(facts, guide.Fact{Label: "  " + proc.Name})
		facts = append(facts, workflowFacts("    ", proc.Workflows)...)
	}
	return facts
}

// projectFacts say the project press runs in, read as press check reads
// it, and whether its process keeps the order rules; or why there's none.
func (v verbs) projectFacts(ctx context.Context, m mac) []guide.Fact {
	const label = "project"
	variable := config.DefaultPasswordVariable
	if m.machineErr == nil {
		variable = m.machine.PasswordVariable
	}
	quiet, err := withheld(v.p.Runner, variable)
	if err != nil {
		return refused(label, "", err)
	}
	repo, found, err := gitrepo.Find(ctx, runner.WithLog(quiet, v.log), v.p.Dir)
	switch {
	case err != nil:
		return refused(label, "", err)
	case !found:
		return []guide.Fact{{Label: label, Text: "none: " + v.shown(v.p.Dir) + " is in no git checkout"}}
	}
	p, commit, err := pipeline.HeadProject(ctx, repo)
	switch {
	case err != nil:
		return refused(label, "", err)
	case p.IsZero():
		return []guide.Fact{{Label: label, Text: "none: " + v.shown(repo.Root) + " has no .press.toml"}}
	}
	facts := []guide.Fact{
		{Label: "name", Text: p.Name},
		{Label: "config", Text: fmt.Sprintf("schema %d from HEAD, %s: %s", p.Schema, gitrepo.Short(commit), p.Describe())},
		{Label: "route", Text: p.Route().String()},
	}
	facts = append(facts, v.processFacts(p, m)...)
	return append(facts, outputFacts(p)...)
}

// processFacts say p's process, where it came from and its workflows, and
// whether it keeps the order rules for p, or the refusal it gets.
func (v verbs) processFacts(p config.Project, m mac) []guide.Fact {
	const label = "process"
	switch {
	case p.Schema == 1:
		return []guide.Fact{{Label: label, Text: "none: schema 1 has none, so each block runs alone; press run needs schema 2"}}
	case p.Process == "" && p.Workflows == nil:
		return []guide.Fact{{Label: label, Text: "none: press run has nothing to run"}}
	}
	facts := []guide.Fact{{Label: label, Text: "its own [workflows], from .press.toml"}}
	workflows := p.Workflows
	if p.Process != "" {
		facts = []guide.Fact{{Label: label, Text: p.Process + ", from " + v.shown(m.processes.Path)}}
		named, _ := m.processes.Find(p.Process)
		workflows = named.Workflows
	}
	facts = append(facts, workflowFacts("  ", workflows)...)
	const rules = "order rules"
	if m.processesErr != nil {
		return append(facts, guide.Fact{Label: rules, Text: "not checked, as processes.toml is refused"})
	}
	if _, err := process.Resolve(p, m.processes); err != nil {
		return append(facts, refused(rules, "", err)...)
	}
	return append(facts, guide.Fact{Label: rules, Text: "kept"})
}

// outputFacts say where p ships, its tag pattern, and its bookkeeping.
func outputFacts(p config.Project) []guide.Fact {
	var outputs []string
	if tap := p.Outputs.Tap(); tap != nil {
		from := "the tap's own file, patched, as schema 1 does"
		if tap.Template != "" {
			from = "from " + tap.Template
		}
		outputs = append(outputs, fmt.Sprintf("%s %s, %s", tap.Kind, tap.Token, from))
	}
	if tf := p.Outputs.TestFlight; tf != nil {
		said := "TestFlight"
		if tf.InternalOnly {
			said += ", internal testing only"
		}
		outputs = append(outputs, said)
	}
	if len(outputs) == 0 {
		outputs = []string{"none"}
	}
	facts := make([]guide.Fact, 0, len(outputs)+2)
	for i, o := range outputs {
		label := ""
		if i == 0 {
			label = "outputs"
		}
		facts = append(facts, guide.Fact{Label: label, Text: o})
	}
	tag := p.Tag
	if tag == "" {
		tag = version.DefaultTag
	}
	facts = append(facts, guide.Fact{Label: "tag", Text: tag})
	if len(p.Bookkeeping) > 0 {
		paths := make([]string, len(p.Bookkeeping))
		for i, b := range p.Bookkeeping {
			paths[i] = b.Path
		}
		facts = append(facts, guide.Fact{Label: "bookkeeping", Text: strings.Join(paths, ", ")})
	}
	return facts
}

// workflowFacts say each of workflows and its blocks, indented by indent.
func workflowFacts(indent string, workflows []config.Workflow) []guide.Fact {
	facts := make([]guide.Fact, len(workflows))
	for i, w := range workflows {
		facts[i] = guide.Fact{Label: indent + w.Name, Text: config.JoinBlocks(w.Blocks)}
	}
	return facts
}

// refused is the fact label says where press refuses what it is, path,
// with the refusal's fix under it: "missing", where path isn't there, and
// without the path where the refusal starts with it, as label names it.
func refused(label, path string, err error) []guide.Fact {
	said := err.Error()
	switch {
	case path == "":
	case !isThere(path):
		said = "missing"
	default:
		said = strings.TrimPrefix(said, path+": ")
	}
	facts := []guide.Fact{{Label: label, Text: said}}
	if e, ok := errors.AsType[*failure.Error](err); ok && e.Fix != "" {
		facts = append(facts, guide.Fact{Text: "fix: " + e.Fix})
	}
	return facts
}

// there says path, and whether a file is there, never reading it.
func (v verbs) there(path string) string {
	if files.IsRegular(path) {
		return v.shown(path) + ", there"
	}
	return v.shown(path) + ", not there"
}

// shown is path as press says it, from ~/ where it's in the home folder.
func (v verbs) shown(path string) string { return config.ShownPath(path, v.p.Home) }

// isThere reports whether anything is at path.
func isThere(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
