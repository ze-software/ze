// Design: docs/architecture/api/commands.md -- request mrt dump-rib proxy handler
// Related: register.go -- registers this proxy beside the plugin's command declaration
//
// Owned by the mrt plugin, so removing it removes the `request mrt dump-rib`
// command node (yang/ze-mrt-cmd.yang), this proxy and the handler together
// (ai/rules/plugins.md).

package mrt

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// cmdDumpRIB is the command the mrt plugin serves, the path of its node.
	cmdDumpRIB = "request mrt dump-rib"
	// wireDumpRIB is the wire method of the `request mrt dump-rib` YANG node.
	wireDumpRIB = "ze-mrt:dump-rib"
)

// dumpRIBRPC is the builtin that serves the `request mrt dump-rib` YANG node
// by forwarding to the mrt process.
func dumpRIBRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireDumpRIB,
		Handler:       forwardDumpRIB,
		PluginCommand: cmdDumpRIB,
	}
}

// forwardDumpRIB forwards `request mrt dump-rib` to the mrt process. It reads
// no word typed after the command: the YANG node declares no leaf, so the
// dispatcher refuses every such word before this runs.
func forwardDumpRIB(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdDumpRIB+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running mrt plugin.",
			"ze "+cmdDumpRIB,
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdDumpRIB, nil, ctx.PeerSelector())
}
