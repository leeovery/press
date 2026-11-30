package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/leeovery/press/internal/buildinfo"
	"github.com/leeovery/press/internal/failure"
)

// NewRootCommand builds press's command tree, each verb calling verbs, and
// version printing to out.
func NewRootCommand(verbs Verbs, out io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:     "press",
		Long:    rootHelp,
		Version: buildinfo.Version,
		// Execute's one renderer shows every error, so cobra shows none, and
		// no usage, which would bury the error under it.
		SilenceErrors:     true,
		SilenceUsage:      true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		// Runnable, so cobra checks its arguments as a verb's: a word that
		// names no verb is a usage error, where an unrunnable root would show
		// its help and exit 0.
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return noVerb(args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	// A flag cobra can't read is a usage error, on every command: they all
	// ask the root for this.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return failure.Usagef("%w", err)
	})
	// Declared here, cobra's own --version gives no -v.
	root.Flags().Bool("version", false, "print press's version")
	root.SetVersionTemplate("press version {{.Version}}\n")
	root.SetHelpFunc(func(c *cobra.Command, _ []string) {
		// A failed write of help asked for has nowhere left to go.
		_, _ = io.WriteString(c.OutOrStdout(), c.Long)
	})
	root.SetHelpCommand(newHelpCommand())
	root.AddCommand(
		newVersionArgCommand("check", checkHelp, verbs.Check),
		newRunCommand(verbs.Run),
		newVersionRefCommand("build <version> [<ref>]", buildHelp, verbs.Build),
		newFolderCommand("sign", signHelp, verbs.Sign),
		newStepCommand("notarise", notariseHelp, verbs.Notarise),
		newStepCommand("staple", stapleHelp, verbs.Staple),
		newFolderCommand("verify", verifyHelp, verbs.Verify),
		newStepCommand("package", packageHelp, verbs.Package),
		newStepCommand("sum", sumHelp, verbs.Sum),
		newStepCommand("keep", keepHelp, verbs.Keep),
		newVersionRefCommand("archive [<version> [<ref>]]", archiveHelp, verbs.Archive),
		newPublishCommand("github-release", githubReleaseHelp, verbs.GitHubRelease),
		newPublishCommand("tap", tapHelp, verbs.Tap),
		newPublishCommand("testflight", testflightHelp, verbs.TestFlight),
		newAgentCommand(verbs.Agent, out),
		newVersionCommand(out),
	)
	return root
}

// verbFunc is the Verbs method a command calls.
type verbFunc func(ctx context.Context, call Call) error

// newVersionArgCommand is a verb taking an optional version.
func newVersionArgCommand(name, help string, do verbFunc) *cobra.Command {
	return &cobra.Command{
		Use:  name + " [<version>]",
		Long: help,
		Args: atMost(1, "press "+name+" takes a version at most"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return do(cmd.Context(), Call{Version: optional(args, 0)})
		},
	}
}

// newVersionRefCommand is a verb taking a version, then an optional ref, as
// use, its usage, says: the version is the verb's to require, so its
// refusal names the verb.
func newVersionRefCommand(use, help string, do verbFunc) *cobra.Command {
	name, _, _ := strings.Cut(use, " ")
	return &cobra.Command{
		Use:  use,
		Long: help,
		Args: atMost(2, "press "+name+" takes a version and a ref at most"),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := Call{Version: optional(args, 0), Ref: optional(args, 1)}
			if call.Ref != "" && call.Version == "" {
				return failure.Usagef("a ref comes after a version")
			}
			return do(cmd.Context(), call)
		},
	}
}

// newFolderCommand is a verb taking --dev and an optional folder.
func newFolderCommand(name, help string, do verbFunc) *cobra.Command {
	var dev bool
	cmd := &cobra.Command{
		Use:  name + " [--dev] [<folder>]",
		Long: help,
		Args: atMost(1, "press "+name+" takes a folder at most"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return do(cmd.Context(), Call{Folder: optional(args, 0), Dev: dev})
		},
	}
	cmd.Flags().BoolVar(&dev, "dev", false, "no secure timestamp, ticket or Gatekeeper")
	return cmd
}

// newStepCommand is a verb taking nothing.
func newStepCommand(name, help string, do verbFunc) *cobra.Command {
	return &cobra.Command{
		Use:  name,
		Long: help,
		Args: atMost(0, "press "+name+" takes no arguments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return do(cmd.Context(), Call{})
		},
	}
}

// newRunCommand is press run: a workflow, then its version and a ref, and
// --dry-run. The version is the verb's to require, so its refusal names
// the workflow.
func newRunCommand(do verbFunc) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:  "run <workflow> <version> [<ref>] [--dry-run]",
		Long: runHelp,
		Args: func(_ *cobra.Command, args []string) error {
			switch {
			case len(args) == 0:
				return failure.Usagef("press run takes a workflow to run, as press run prepare 1.2.3")
			case len(args) > 3:
				return failure.Usagef("press run takes a workflow, a version and a ref at most")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			call := Call{Workflow: args[0], Version: optional(args, 1), Ref: optional(args, 2), DryRun: dryRun}
			if call.Ref != "" && call.Version == "" {
				return failure.Usagef("a ref comes after a version")
			}
			return do(cmd.Context(), call)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "say what each publishing block would do, and send nothing")
	return cmd
}

// newPublishCommand is a publishing block alone: a version, which the verb
// requires, and --dry-run.
func newPublishCommand(name, help string, do verbFunc) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:  name + " <version> [--dry-run]",
		Long: help,
		Args: atMost(1, "press "+name+" takes a version at most"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return do(cmd.Context(), Call{Version: optional(args, 0), DryRun: dryRun})
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "say what would be sent, and send nothing")
	return cmd
}

func newVersionCommand(out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:  "version",
		Long: versionHelp,
		Args: atMost(0, "press version takes no arguments"),
		RunE: func(*cobra.Command, []string) error {
			_, err := fmt.Fprintf(out, "press version %s\n", buildinfo.Version)
			return err
		},
	}
}

// newHelpCommand is press help [<verb>]: the help of press, or of a verb.
// cobra's own shows press's help, exit 0, for a verb press hasn't.
func newHelpCommand() *cobra.Command {
	return &cobra.Command{
		Use:  "help [<verb>]",
		Long: rootHelp,
		Args: atMost(1, "press help takes a verb at most"),
		RunE: func(cmd *cobra.Command, args []string) error {
			shown := cmd.Root()
			if len(args) == 1 {
				verb, rest, err := shown.Find(args)
				if err != nil || verb == shown || len(rest) > 0 {
					return noVerb(args[0])
				}
				shown = verb
			}
			return shown.Help()
		},
	}
}

// atMost is a check that a command was given n arguments at most, failing as
// a usage error that says so.
func atMost(n int, says string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) > n {
			return failure.Usagef("%s", says)
		}
		return nil
	}
}

// noVerb is the usage error of a word that names no verb of press's.
func noVerb(word string) error {
	return failure.Usagef("press has no verb %q", word)
}

// optional is the argument at i, "" where it wasn't given.
func optional(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}
