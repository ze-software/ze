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

const (
	flagNoAIName = "--no-ai"

	flagCDesc          = "Execute single command and exit"
	flagUserDesc       = "SSH login username (overrides zefs super-admin)"
	flagUserShortDesc  = "Short alias for --user"
	flagRemoteDesc     = "Connect to remote daemon (host[:port])"
	flagHostDesc       = "Alias for --remote (host[:port])"
	flagAIProfileDesc  = "Select a named AI profile from ai.conf for this session"
	flagNoAIDesc       = "Disable AI forwarding for this session"
	flagAIEndpointDesc = "Override the active AI profile's base-url for this session"
	flagAIModelDesc    = "Override the active AI profile's model for this session"
)

// sharedSSHAIFlags defines the connection and AI forwarding flags shared by
// `ze cli` and `ze ssh`. Keep in sync with runSSH and runBGP in main.go; the
// CLI grammar gate enforces parity.
var sharedSSHAIFlags = []registry.FlagSpec{
	{Name: "--user", Description: flagUserDesc, ValueHint: registry.FlagValueText},
	{Name: "-u", Description: flagUserShortDesc, ValueHint: registry.FlagValueText},
	{Name: "--remote", Description: flagRemoteDesc, ValueHint: registry.FlagValueText},
	{Name: "--host", Description: flagHostDesc, ValueHint: registry.FlagValueText},
	{Name: aiFlagProfile, Description: flagAIProfileDesc, ValueHint: registry.FlagValueText},
	{Name: flagNoAIName, Description: flagNoAIDesc, ValueHint: registry.FlagValueNone},
	{Name: aiFlagEndpoint, Description: flagAIEndpointDesc, ValueHint: registry.FlagValueText},
	{Name: aiFlagModel, Description: flagAIModelDesc, ValueHint: registry.FlagValueText},
}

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
		{Name: "-c", Description: flagCDesc, ValueHint: registry.FlagValueText},
		{Name: "--format", Description: formatHelpDescription("the daemon's configured format"), ValueHint: registry.FlagValueText},
		{Name: "--user", Description: flagUserDesc, ValueHint: registry.FlagValueText},
		{Name: "-u", Description: flagUserShortDesc, ValueHint: registry.FlagValueText},
		{Name: "--remote", Description: flagRemoteDesc, ValueHint: registry.FlagValueText},
		{Name: "--host", Description: flagHostDesc, ValueHint: registry.FlagValueText},
		{Name: aiFlagProfile, Description: flagAIProfileDesc, ValueHint: registry.FlagValueText},
		{Name: flagNoAIName, Description: flagNoAIDesc, ValueHint: registry.FlagValueNone},
		{Name: aiFlagEndpoint, Description: flagAIEndpointDesc, ValueHint: registry.FlagValueText},
		{Name: aiFlagModel, Description: flagAIModelDesc, ValueHint: registry.FlagValueText},
	})
	registry.MustRegisterRootHandler("ssh", func(_ *registry.RuntimeContext, args []string) int {
		return runSSH(args)
	}, registry.Meta{
		ShortHelp: "Server-hosted interactive SSH terminal for the running daemon",
		Mode:      "daemon",
		Section:   registry.SectionOperations,
		Subs:      "--remote <host>, --user <name>",
	})
	// Keep in sync with runSSH in main.go; the CLI grammar gate enforces parity.
	registry.RegisterCommandFlags("ssh", sharedSSHAIFlags)
}
