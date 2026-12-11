// Design: docs/architecture/api/commands.md — interface command ownership
//
// Register the `interface` root command and the `show interface` local route
// (show_interface_local.go, which answers from the producer the daemon's
// `show interface` answers from) with the importable command registry. This is the owner package:
// the interface command lives with internal/component/iface, not under cmd/ze.
// cmd/ze/main.go dispatches `ze interface ...` through the registry handler
// registered here, so no central static switch case is needed.
package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// modeOffline is the help tag for a command that answers with no running
// daemon. Every `ze interface` subcommand reads or writes the kernel from this
// process, so the root is one.
const modeOffline = "offline"

// subcommands returns the sorted, comma-separated list of user-facing
// subcommands, derived from ifaceCommands (the single source of truth shared
// with the known-subcommand gate in Run).
func subcommands() string {
	sorted := make([]string, len(ifaceCommands))
	copy(sorted, ifaceCommands)
	slices.Sort(sorted)
	return textbuf.Join(sorted, ", ")
}

func init() {
	registry.MustRegisterRootHandler("interface", func(_ *registry.RuntimeContext, args []string) int {
		return Run(args)
	}, registry.Meta{
		ShortHelp: "Manage OS network interfaces",
		Mode:      modeOffline,
		Section:   registry.SectionConfiguration,
		Subs:      subcommands(),
	})
	command.MustRegisterLocalAnswer(ifacepkg.ShowInterfaceCommand, showInterfaceLocal, command.RenderLocalAnswer)
}
