// Design: docs/architecture/testing/runner-architecture.md -- a plugin that says which process answered
// Related: ../../program.go -- the declaration this program sends
//
// Command ze-fakecopy is the fakecopy test plugin built as a program of its
// own, the way a third party builds a Go plugin: it links pkg/plugin/sdk and
// the SDK-only fakecopy package, and nothing that registers with ze. Ze forks
// it from `bus { endpoint <name> { external { run "ze-fakecopy"; } } }`, and it
// connects back. Asked for its declaration, it prints its Stage 1 line and
// exits.
package main

import (
	"log/slog"
	"os"

	"github.com/ze-software/ze/internal/test/plugins/fakecopy"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// unnamed is the name in the declaration of a run that ze gave no name.
const unnamed = "guard"

func main() {
	os.Exit(run())
}

// run serves the endpoint that ze names in ZE_PLUGIN_NAME, or prints the
// declaration under a query. It returns the exit code.
func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})).
		With("subsystem", "ze-fakecopy")
	name := os.Getenv("ZE_PLUGIN_NAME")
	declared := name
	if declared == "" {
		declared = unnamed
	}
	declaration := fakecopy.ProgramDeclaration(declared)
	return sdk.RunOrDeclare(declaration, func() int {
		if name == "" {
			log.Error("ze-fakecopy: ZE_PLUGIN_NAME is not set, so the program does not know its endpoint; run it from a ze `bus { endpoint <name> { external { run ... } } }` entry")
			return 1
		}
		p, err := sdk.NewFromTLSEnv(name)
		if err != nil {
			log.Error("ze-fakecopy: connect to ze", "error", err)
			return 1
		}
		defer func() { _ = p.Close() }() // Teardown: the result of Run is what the program reports.

		ctx, cancel := sdk.SignalContext()
		defer cancel()
		if err := fakecopy.Run(ctx, p, name, declaration); err != nil {
			log.Error("ze-fakecopy: stopped on an error", "error", err)
			return 1
		}
		return 0
	})
}
