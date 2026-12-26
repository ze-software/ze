// Design: docs/architecture/api/commands.md -- show fib kernel proxy handler
// Related: register.go -- registers this proxy beside the plugin's command declaration
//
// Owned by the fib-kernel plugin, so removing it removes the `show fib kernel`
// command node (yang/ze-fib-kernel-cmd.yang), this proxy and the handler
// together (ai/rules/plugins.md).

package fibkernel

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// cmdShowKernel is the command fib-kernel serves, the path of its node.
	cmdShowKernel = "show fib kernel"
	// wireShowKernel is the wire method of the `show fib kernel` YANG node.
	wireShowKernel = "ze-fib:show-fib-kernel"
)

// showKernelRPC is the builtin that serves the `show fib kernel` YANG node by
// forwarding to the fib-kernel process.
func showKernelRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowKernel,
		Handler:       forwardShowKernel,
		PluginCommand: cmdShowKernel,
	}
}

// forwardShowKernel forwards `show fib kernel` to the fib-kernel process. It
// reads no word typed after the command: the YANG node declares no leaf, so
// the dispatcher refuses every such word before this runs.
func forwardShowKernel(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdShowKernel+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running fib-kernel plugin.",
			"ze "+cmdShowKernel,
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowKernel, nil, ctx.PeerSelector())
}
