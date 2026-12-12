// Design: docs/architecture/api/commands.md -- l2tp-shaper command proxy handlers
// Related: register.go -- registers these proxies beside the plugin's command declarations
// Related: rate_transaction.go -- the rate transaction the request command runs
//
// Owned by the l2tp-shaper plugin, so removing it removes the show l2tp shaper
// and request l2tp shaper rate command nodes (yang/ze-l2tp-shaper-cmd.yang),
// these proxies and the handlers together (ai/rules/plugins.md).

package l2tpshaper

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The commands the plugin serves, beside rateCommand, and the wire methods of
// the command nodes that declare them.
const (
	cmdShowShaper   = "show l2tp shaper"
	wireShowShaper  = "ze-l2tp:shaper-show"
	wireRateCommand = "ze-l2tp:shaper-rate"
	leafTransaction = "transaction"
)

// commandRPCs answers the builtins that serve the l2tp-shaper command nodes by
// forwarding to the plugin process.
func commandRPCs() []pluginserver.RPCRegistration {
	return []pluginserver.RPCRegistration{
		{WireMethod: wireShowShaper, Handler: forwardShowShaper, PluginCommand: cmdShowShaper},
		{WireMethod: wireRateCommand, Handler: forwardRateCommand, PluginCommand: rateCommand},
	}
}

// forwardShowShaper forwards show l2tp shaper. It reads no word typed after
// the command: its YANG node declares no leaf, so the dispatcher refuses
// every such word before this runs.
func forwardShowShaper(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return noDispatcherResponse(cmdShowShaper), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowShaper, nil, ctx.PeerSelector())
}

// forwardRateCommand forwards request l2tp shaper rate with the transaction
// the dispatcher bound to its keyword-only leaf, in the order the handler
// reads it (rateOperation): the keyword, then the JSON word.
func forwardRateCommand(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return noDispatcherResponse(rateCommand), nil
	}
	transaction, found := validated.Keyed(leafTransaction)
	if !found {
		fault := opererr.New(
			rateCommand+" was given no transaction",
			"The command runs one JSON rate transaction, typed after the keyword transaction.",
			rateCommand+" transaction <json>",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	return d.ForwardToPlugin(ctx, rateCommand, []string{leafTransaction, transaction}, ctx.PeerSelector())
}

// noDispatcherResponse answers a proxy that has no dispatcher to forward
// through, so the command reaches no plugin.
func noDispatcherResponse(name string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		name+" cannot run without an active command dispatcher",
		"The request cannot be forwarded to the running "+Name+" plugin.",
		"ze show plugin list",
	))
}
