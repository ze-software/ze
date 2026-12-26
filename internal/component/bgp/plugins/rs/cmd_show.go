// Design: docs/architecture/api/commands.md -- show bgp rs proxy handler
// Related: register.go -- registers this proxy, and declares in-core the answer shape commandDecls names for it
// Related: server.go -- commandDecls and pipeDecls, the Stage 1 declaration of the command this proxy forwards
//
// Owned by the bgp-rs plugin, so removing it removes the `show bgp rs`
// command node (yang/ze-rs-cmd.yang), this proxy and the handler together
// (ai/rules/plugins.md).

package rs

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// wireShowBGPRS is the wire method of the `show bgp rs` YANG node.
const wireShowBGPRS = "ze-bgp:show-rs"

// showBGPRSRPC is the builtin that serves the `show bgp rs` YANG node by
// forwarding to the bgp-rs process.
func showBGPRSRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowBGPRS,
		Handler:       forwardShowBGPRS,
		PluginCommand: cmdShowBGPRS,
	}
}

// forwardShowBGPRS forwards `show bgp rs` to the bgp-rs process. It reads no
// word typed after the command: the YANG node declares no leaf, so the
// dispatcher rewrites a lone peer into `| limit peer <peer>` and a lone view
// word into its pipe, and refuses every other word before this runs. The
// declared operations travel with the context (CommandContext.PipeOperations).
func forwardShowBGPRS(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdShowBGPRS+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running "+rsPluginName+" plugin.",
			"ze "+cmdShowBGPRS,
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowBGPRS, nil, ctx.PeerSelector())
}
