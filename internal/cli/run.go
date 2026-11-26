package cli

import (
	"context"

	"github.com/leeovery/press/internal/logs"
)

// Run runs press on p's arguments and returns the code it exits with.
func Run(ctx context.Context, p Process) int {
	log := logs.New(p.Stderr, p.Zone)
	// The log's last line is written before it closes, so a failed close
	// loses nothing.
	defer func() { _ = log.Close() }()
	root := NewRootCommand(verbs{p: p, log: log}, p.Stdout) //nolint:contextcheck // NewRootCommand takes no context; the command gets ctx from ExecuteContextC
	root.SetOut(p.Stdout)
	root.SetErr(p.Stderr)
	return Execute(ctx, root, p.Args, Show(log, p.Stderr))
}
