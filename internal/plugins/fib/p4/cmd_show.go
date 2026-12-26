// Design: docs/architecture/api/commands.md -- show fib p4 proxy handler
// Related: register.go -- registers this proxy beside the plugin's command declaration
//
// Owned by the fib-p4 plugin, so removing it removes the `show fib p4` command
// node (yang/ze-fib-p4-cmd.yang), this proxy and the handler together
// (ai/rules/plugins.md).

package fibp4

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// cmdShowP4 is the command fib-p4 serves, the path of its node.
	cmdShowP4 = "show fib p4"
	// wireShowP4 is the wire method of the `show fib p4` YANG node.
	wireShowP4 = "ze-fib:show-fib-p4"
)

// showP4RPC is the builtin that serves the `show fib p4` YANG node by
// forwarding to the fib-p4 process.
func showP4RPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowP4,
		Handler:       forwardShowP4,
		PluginCommand: cmdShowP4,
	}
}

// forwardShowP4 forwards `show fib p4` to the fib-p4 process. It reads no
// word typed after the command: the YANG node declares no leaf, so the
// dispatcher refuses every such word before this runs.
func forwardShowP4(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdShowP4+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running fib-p4 plugin.",
			"ze "+cmdShowP4,
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowP4, nil, ctx.PeerSelector())
}
