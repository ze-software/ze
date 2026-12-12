// Design: docs/architecture/api/commands.md — per-command failure declarations
// Related: register_command_failures_declared.go — the name test/plugin/command-failure-declarations.ci forks

package fixture

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Commands declared by the command-failure fixture plugin at Stage 1:
//   - cmdShowFixtureFailureDeclared: visible command with two failure modes (one with Why, one without).
//   - cmdShowFixtureFailureHidden: hidden command with one failure mode (with Why).
//   - cmdShowFixtureFailureChild: visible child of cmdShowFixtureFailureDeclared with no declared failures,
//     proving both optional omission and exact-path non-inheritance.
const (
	cmdShowFixtureFailureDeclared = "show fixture failure declared"
	cmdShowFixtureFailureHidden   = "show fixture failure hidden"
	cmdShowFixtureFailureChild    = "show fixture failure declared status"
)

// commandFailuresProvider is a third-party plugin, run forked, that declares
// three commands at Stage 1 to verify failure declarations across the external
// JSON-RPC process boundary.
func commandFailuresProvider(ctx context.Context, _ []string) error {

	registration := sdk.Registration{
		Commands: []sdk.CommandDecl{
			{
				Name: cmdShowFixtureFailureDeclared,
				Failures: []sdk.CommandFailureDecl{
					{
						Message: "selected output dispatcher failed fatally",
						Why:     "The dispatcher stopped deciding output for every destination.",
						Fix:     "ze request plugin restart bgp-rib",
					},
					{
						Message: "an ordinary destination has no deciding refresh worker",
						Fix:     "ze show bgp rib | status",
					},
				},
			},
			{
				Name: cmdShowFixtureFailureHidden,
				Failures: []sdk.CommandFailureDecl{
					{
						Message: "replay target session is not active",
						Why:     "No live BGP session matches the requested destination.",
						Fix:     "ze show bgp | peers",
					},
				},
			},
			{
				Name:     cmdShowFixtureFailureChild,
				Failures: nil,
			},
		},
	}
	registration.Schemas = fixtureCommandSchemasWithNodes("command-failures-declared", registration.Commands, map[string]externalyang.FixtureNode{
		cmdShowFixtureFailureDeclared: {Summary: "Visible command with declared failures."},
		cmdShowFixtureFailureHidden:   {Summary: "Hidden command with declared failures.", Hidden: true},
		cmdShowFixtureFailureChild:    {Summary: "Visible child command without declared failures."},
	})

	if declared, err := answerQuery(&registration); declared {
		return err
	}
	plugin, err := newObserver("command-failures-declared")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // fixture teardown, so a close failure changes no assertion
	plugin.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdShowFixtureFailureDeclared, cmdShowFixtureFailureHidden, cmdShowFixtureFailureChild:
			return statusDone, map[string]any{fieldCommand: command}, nil
		default:
			return statusError, nil, fmt.Errorf("unknown command: %s", command)
		}
	})
	return plugin.Run(ctx, &registration)
}
