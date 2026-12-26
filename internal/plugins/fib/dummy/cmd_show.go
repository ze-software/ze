// Design: docs/architecture/api/commands.md -- show fib dummy proxy handler
// Related: register.go -- registers this proxy beside the plugin's command declaration
//
// Owned by the fib-dummy plugin, so removing it removes the `show fib dummy`
// command node (yang/ze-fib-dummy-cmd.yang), this proxy and the handler
// together (ai/rules/plugins.md).

package fibdummy

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// wireShowRoutes is the wire method of the `show fib dummy` YANG node.
const wireShowRoutes = "ze-fib:show-fib-dummy"

// showRoutesRPC is the builtin that serves the `show fib dummy` YANG node by
// forwarding to the fib-dummy process.
func showRoutesRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowRoutes,
		Handler:       forwardShowFIBDummy,
		PluginCommand: cmdShowRoutes,
	}
}

// forwardShowFIBDummy forwards `show fib dummy` to the fib-dummy process. It
// reads no word typed after the command: the YANG node declares no leaf, so
// the dispatcher rewrites a lone `counters` into `| counters` and refuses
// every other word before this runs. The declared `| counters` operation
// travels with the context (CommandContext.PipeOperations).
func forwardShowFIBDummy(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdShowRoutes+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running fib-dummy plugin.",
			"ze "+cmdShowRoutes,
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowRoutes, nil, ctx.PeerSelector())
}
