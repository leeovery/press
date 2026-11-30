package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
	"github.com/leeovery/press/internal/files"
	"github.com/leeovery/press/internal/gitrepo"
	"github.com/leeovery/press/internal/guide"
	"github.com/leeovery/press/internal/job"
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
	_, err := io.WriteString(v.p.Stdout, header(v.agentFacts(ctx))+guide.Guide())
	return err
}

// agentTitle is the first line press agent prints.
const agentTitle = "press agent: how an agent sets up and changes a release through press"

// section is a heading of press agent's facts, and the facts under it.
type section struct {
	heading string
	facts   []job.Finding
}

// header is the facts as press agent opens with them: its title, then each
// section's heading and facts, laid out as press check lays out what it
// found, wrapped within the guide's width, and a blank line after each.
func header(sections []section) string {
	lines := []string{agentTitle, ""}
	for _, s := range sections {
		lines = append(lines, s.heading)
		for _, f := range s.facts {
			lines = append(lines, f.Lines(guide.Width)...)
		}
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n") + "\n"
}

// mac is what press agent read of this Mac's config: the folder, whether
// PRESS_CONFIG_DIR named it, and each file, or the refusal press gives it.
type mac struct {
	dir                                  string
	named                                bool
	account                              config.Account
	machine                              config.Machine
	processes                            config.Processes
	accountErr, machineErr, processesErr error
}

// agentFacts are this Mac's facts, then the project's where press runs in
// one: read, never written, and never failing as a whole. A part press
// can't read says so in press's words, and the rest is said all the same.
func (v verbs) agentFacts(ctx context.Context) []section {
	p := v.p
	var m mac
	m.dir, m.named = config.Folder(p.Getenv, p.Home)
	m.account, m.accountErr = config.LoadAccount(m.dir, p.Home)
	m.machine, m.machineErr = config.LoadMachine(m.dir, p.Home)
	m.processes, m.processesErr = config.LoadProcesses(m.dir)
	return []section{
		{heading: "This Mac", facts: v.macFacts(m)},
		{heading: "This project", facts: v.projectFacts(ctx, m)},
	}
}

// macFacts are press's version, the config folder, and what each of its
// files says.
func (v verbs) macFacts(m mac) []job.Finding {
	facts := []job.Finding{{Label: "press", Text: buildinfo.Version}, {Label: "config folder", Text: v.configFolder(m)}}
	facts = append(facts, v.accountFacts(m)...)
	facts = append(facts, v.machineFacts(m)...)
	return append(facts, processesFacts(m)...)
}

// configFolder says m's config folder, and where it came from.
func (v verbs) configFolder(m mac) string {
	said := v.shown(m.dir) + ", the default"
	if m.named {
		said = v.shown(m.dir) + ", from PRESS_CONFIG_DIR"
	}
	switch {
	case files.IsFolder(m.dir):
	case files.Exists(m.dir):
		said += ", which isn't a folder"
	default:
		said += ", not there yet"
	}
	return said
}

// accountFacts say account.toml: its team, key and tap, and whether the
// key's file is there, never reading it; or press's refusal of it.
func (v verbs) accountFacts(m mac) []job.Finding {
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
	return []job.Finding{{Label: label, Text: text}, {Label: "key file", Text: v.there(a.ASC.Path)}}
}

// machineFacts say machine.toml: the signing keychain and whether its file
// is there, the password's variable by name alone, its file, and the logs
// folder; or press's refusal of it.
func (v verbs) machineFacts(m mac) []job.Finding {
	const label = "machine.toml"
	path := filepath.Join(m.dir, label)
	if m.machineErr != nil {
		return refused(label, path, m.machineErr)
	}
	said := "schema 2"
	if !files.Exists(path) {
		said = "missing: every key takes its default"
	}
	mc := m.machine
	password := "the variable " + mc.PasswordVariable
	if mc.PasswordFile != "" {
		password += ", else the file " + v.there(mc.PasswordFile)
	} else {
		password += ", and no password file"
	}
	return []job.Finding{
		{Label: label, Text: said},
		{Label: "keychain", Text: v.there(mc.Keychain)},
		{Label: "password", Text: password},
		{Label: "logs", Text: v.shown(mc.Logs)},
	}
}

// processesFacts say processes.toml: each process, its workflows and their
// blocks; or press's refusal of it.
func processesFacts(m mac) []job.Finding {
	const label = "processes.toml"
	ps := m.processes
	switch {
	case m.processesErr != nil:
		return refused(label, filepath.Join(m.dir, label), m.processesErr)
	case !ps.Found:
		return []job.Finding{{Label: label, Text: "missing: only a project that names a process needs it"}}
	case len(ps.Named) == 0:
		return []job.Finding{{Label: label, Text: "schema 2, and no process"}}
	}
	facts := []job.Finding{{Label: label, Text: "schema 2"}}
	for _, proc := range ps.Named {
		facts = append(facts, job.Finding{Label: "  " + proc.Name})
		for _, w := range proc.Workflows {
			facts = append(facts, pipeline.WorkflowFinding("    ", w.Name, w.Blocks))
		}
	}
	return facts
}

// projectFacts say the project press runs in, read and worded as press
// check reads and words it, and whether its process keeps the order rules;
// or why there's none.
func (v verbs) projectFacts(ctx context.Context, m mac) []job.Finding {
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
		return []job.Finding{{Label: label, Text: "none: " + v.shown(v.p.Dir) + " is in no git checkout"}}
	}
	p, commit, err := pipeline.HeadProject(ctx, repo)
	switch {
	case err != nil:
		return refused(label, "", err)
	case p.IsZero():
		return []job.Finding{{Label: label, Text: "none: " + v.shown(repo.Root) + " has no .press.toml"}}
	}
	facts := []job.Finding{{Label: "name", Text: p.Name}}
	facts = append(facts, pipeline.ConfigFindings(p, "HEAD", commit)...)
	facts = append(facts, job.Finding{Label: "route", Text: p.Route().String()})
	if p.Schema == 2 {
		facts = append(facts, v.processFacts(p, m)...)
	}
	facts = append(facts, pipeline.TagFindings(p, version.TagPattern(p.Tag))...)
	return append(facts, outputFacts(p)...)
}

// processFacts say p's process, as press check says it, and that it keeps
// the order rules for p; or the refusal press check would give it.
func (v verbs) processFacts(p config.Project, m mac) []job.Finding {
	const label = "process"
	if m.processesErr != nil {
		return refused(label, "", m.processesErr)
	}
	proc, err := process.Resolve(p, m.processes)
	if err != nil {
		return refused(label, "", err)
	}
	facts := pipeline.ProcessFindings(proc, v.p.Home)
	if proc.IsZero() {
		return facts
	}
	return append(facts, job.Finding{Label: "order rules", Text: "kept"})
}

// outputFacts say where p ships: its formula or cask, from its template,
// and TestFlight.
func outputFacts(p config.Project) []job.Finding {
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
	facts := make([]job.Finding, len(outputs))
	for i, o := range outputs {
		facts[i] = job.Finding{Text: o}
	}
	facts[0].Label = "outputs"
	return facts
}

// refused is the fact label says where press refuses what it is, path,
// with the refusal's fix under it: "missing", where path isn't there, and
// without the path where the refusal starts with it, as label names it.
func refused(label, path string, err error) []job.Finding {
	said := err.Error()
	switch {
	case path == "":
	case !files.Exists(path):
		said = "missing"
	default:
		said = strings.TrimPrefix(said, path+": ")
	}
	facts := []job.Finding{{Label: label, Text: said}}
	if e, ok := errors.AsType[*failure.Error](err); ok && e.Fix != "" {
		facts = append(facts, job.Finding{Text: "fix: " + e.Fix})
	}
	return facts
}

// there says path, and whether a file is there, never reading it.
func (v verbs) there(path string) string {
	switch {
	case files.IsRegular(path):
		return v.shown(path) + ", there"
	case files.Exists(path):
		return v.shown(path) + ", which isn't a file"
	}
	return v.shown(path) + ", not there"
}

// shown is path as press says it, from ~/ where it's in the home folder.
func (v verbs) shown(path string) string { return config.ShownPath(path, v.p.Home) }
