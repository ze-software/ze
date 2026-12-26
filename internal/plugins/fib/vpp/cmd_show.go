// Design: docs/architecture/api/commands.md -- show fib vpp proxy handler
// Related: register.go -- registers this proxy beside the plugin's command declaration
//
// Owned by the fib-vpp plugin, so removing it removes the `show fib vpp`
// command node (yang/ze-fib-vpp-cmd.yang), this proxy and the handler
// together (ai/rules/plugins.md).

package fibvpp

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// cmdShowVPP is the command fib-vpp serves, the path of its node.
	cmdShowVPP = "show fib vpp"
	// wireShowVPP is the wire method of the `show fib vpp` YANG node.
	wireShowVPP = "ze-fib:show-fib-vpp"
)

// showVPPRPC is the builtin that serves the `show fib vpp` YANG node by
// forwarding to the fib-vpp process.
func showVPPRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowVPP,
		Handler:       forwardShowVPP,
		PluginCommand: cmdShowVPP,
	}
}

// forwardShowVPP forwards `show fib vpp` to the fib-vpp process. It reads no
// word typed after the command: the YANG node declares no leaf, so the
// dispatcher refuses every such word before this runs.
func forwardShowVPP(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdShowVPP+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running fib-vpp plugin.",
			"ze "+cmdShowVPP,
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowVPP, nil, ctx.PeerSelector())
}
