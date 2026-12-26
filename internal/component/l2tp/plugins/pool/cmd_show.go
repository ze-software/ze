// Design: docs/architecture/api/commands.md -- show l2tp pool proxy handler
// Related: register.go -- registers this proxy beside the plugin's command declaration
//
// Owned by the l2tp-pool plugin, so removing it removes the `show l2tp pool`
// command node (yang/ze-l2tp-pool-cmd.yang), this proxy and the handler
// together (ai/rules/plugins.md).

package l2tppool

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// cmdShowPool is the command l2tp-pool serves, the path of its node.
	cmdShowPool = "show l2tp pool"
	// wireShowPool is the wire method of the `show l2tp pool` YANG node.
	wireShowPool = "ze-l2tp:pool-show"
)

// showPoolRPC is the builtin that serves the `show l2tp pool` YANG node by
// forwarding to the l2tp-pool process.
func showPoolRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowPool,
		Handler:       forwardShowPool,
		PluginCommand: cmdShowPool,
	}
}

// forwardShowPool forwards `show l2tp pool` to the l2tp-pool process. It
// reads no word typed after the command: the YANG node declares no leaf, so
// the dispatcher refuses every such word before this runs.
func forwardShowPool(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdShowPool+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running "+Name+" plugin.",
			"ze "+cmdShowPool,
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowPool, nil, ctx.PeerSelector())
}
