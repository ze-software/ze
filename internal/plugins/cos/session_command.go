// Design: docs/architecture/api/commands.md -- request class-of-service session proxy handler
// Related: session_transaction.go -- the transaction the plugin runs (ze_l2tp builds)
// Related: register.go -- registers this proxy beside the cleanup proxy
//
// Owned by the class-of-service plugin, so removing it removes the request
// class-of-service session command node (yang/ze-cos-cmd.yang), this proxy and
// the handler together (ai/rules/plugins.md). It is built without ze_l2tp too,
// so the node keeps its handler in every build; without ze_l2tp the plugin
// serves no such command and the forward is refused as an unknown command.

package cos

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	sessionCommand     = "request class-of-service session"
	wireSessionCommand = "ze-cos:session"
	leafTransaction    = "transaction"
)

// sessionCommandRPC is the builtin that serves the request class-of-service
// session node by forwarding to the class-of-service process.
func sessionCommandRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireSessionCommand,
		Handler:       forwardSessionCommand,
		PluginCommand: sessionCommand,
	}
}

// forwardSessionCommand forwards request class-of-service session with the
// transaction the dispatcher bound to its keyword-only leaf, in the order the
// handler reads it (executeSessionTransaction): the keyword, then the JSON
// word.
func forwardSessionCommand(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			sessionCommand+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running class-of-service plugin.",
			"ze "+sessionCommand+" transaction <json>")), nil
	}
	transaction, found := validated.Keyed(leafTransaction)
	if !found {
		fault := opererr.New(
			sessionCommand+" was given no transaction",
			"The command runs one JSON class-of-service transaction, typed after the keyword transaction.",
			sessionCommand+" transaction <json>",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	return d.ForwardToPlugin(ctx, sessionCommand, []string{leafTransaction, transaction}, ctx.PeerSelector())
}
