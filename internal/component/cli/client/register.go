// Design: docs/architecture/api/commands.md — cli command ownership
//
// Register the `cli` root command with the importable command registry. This is
// the owner package: the interactive CLI client (and the command-tree builders
// it exposes for cmd/ze) lives alongside the CLI implementation under
// internal/component/cli, not under cmd/ze. cmd/ze/main.go dispatches `ze cli`
// through the registry handler registered here.
package client

import (
	cmd "github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
)

func init() {
	cmd.RegisterStdoutWidthFunc(stdoutTerminalWidth)
	registry.MustRegisterRootHandler("cli", func(_ *registry.RuntimeContext, args []string) int {
		return Run(args)
	}, registry.Meta{
		ShortHelp: "Interactive CLI for the running daemon",
		Mode:      "daemon",
		Section:   registry.SectionOperations,
		Subs:      "-c <cmd> for single command",
	})
	// The flags runBGP parses (main.go). Shell completion and the dispatcher's
	// line judgment read this declaration, so a flag added there is added here;
	// the CLI grammar gate refuses one that is not.
	registry.RegisterCommandFlags("cli", []registry.FlagSpec{
		{Name: "-c", Description: "Execute single command and exit", ValueHint: registry.FlagValueText},
		{Name: "--format", Description: formatHelpDescription("the daemon's configured format"), ValueHint: registry.FlagValueText},
		{Name: "--user", Description: "SSH login username (overrides zefs super-admin)", ValueHint: registry.FlagValueText},
		{Name: "-u", Description: "Short alias for --user", ValueHint: registry.FlagValueText},
		{Name: "--remote", Description: "Connect to remote daemon (host[:port])", ValueHint: registry.FlagValueText},
		{Name: "--host", Description: "Alias for --remote (host[:port])", ValueHint: registry.FlagValueText},
		{Name: "--ai-profile", Description: "Select a named AI profile from ai.conf for this session", ValueHint: registry.FlagValueText},
		{Name: "--no-ai", Description: "Disable AI forwarding for this session", ValueHint: registry.FlagValueNone},
		{Name: "--ai-endpoint", Description: "Override the active AI profile's base-url for this session", ValueHint: registry.FlagValueText},
		{Name: "--ai-model", Description: "Override the active AI profile's model for this session", ValueHint: registry.FlagValueText},
	})
}
