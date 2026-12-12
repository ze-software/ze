// Design: docs/architecture/api/commands.md -- request bgp rpki validate dispatched through its YANG tree
// Related: yang/ze-rpki-cmd.yang -- the command node this handler serves
// Related: rpki.go -- commandDecls still names the command, so the engine knows which process answers it
//
// The YANG node states the grammar of `request bgp rpki validate <prefix>
// <origin-asn>`, so the dispatcher judges both words and refuses a word typed
// after them, the catalog, help and completion derive the arguments from it,
// and the handler below hands the plugin's process the two values the
// dispatcher bound.

package rpki

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The command, the wire method its YANG node binds, and its two leaves
// (yang/ze-rpki-cmd.yang). The strings are the contract between the schema,
// the proxy registration and the plugin's command handler
// (handleCommandWithPipes).
const (
	cmdRequestRPKIValidate  = "request bgp rpki validate"
	wireRequestRPKIValidate = "ze-bgp:rpki-validate"
	leafValidatePrefix      = "prefix"
	leafValidateOriginASN   = "origin-asn"
	fixRequestRPKIValidate  = "request bgp rpki validate <prefix> <origin-asn>"
	whyValidateUnbound      = "the dispatcher binds the prefix and the origin AS before this handler runs, so a line that reaches it without both is a Ze defect"
	whyValidateNoForwarder  = "the command is answered by the bgp-rpki plugin's process, and nothing can forward it there while the daemon starts or stops"
)

func init() {
	pluginserver.RegisterRPCs(pluginserver.RPCRegistration{
		WireMethod:    wireRequestRPKIValidate,
		Handler:       forwardRequestRPKIValidate,
		PluginCommand: cmdRequestRPKIValidate,
	})
}

// forwardRequestRPKIValidate forwards `request bgp rpki validate <prefix>
// <origin-asn>` to the bgp-rpki plugin's process, internal or forked. It hands
// over the values the dispatcher bound to the prefix and origin-asn leaves, in
// the order validateCommand reads them, never the words as typed. It MUST
// forward, never dispatch: dispatching the same command string would route it
// straight back here.
func forwardRequestRPKIValidate(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	prefix, found := validated.Value(leafValidatePrefix)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdRequestRPKIValidate+" was not run: no prefix was bound", whyValidateUnbound, fixRequestRPKIValidate)), nil
	}
	originASN, found := validated.Value(leafValidateOriginASN)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdRequestRPKIValidate+" was not run: no origin AS was bound", whyValidateUnbound, fixRequestRPKIValidate)), nil
	}
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdRequestRPKIValidate+" was not run: the daemon's command dispatcher is not available",
			whyValidateNoForwarder, "ze show doctor")), nil
	}
	return dispatcher.ForwardToPlugin(ctx, cmdRequestRPKIValidate, []string{prefix, originASN}, ctx.PeerSelector())
}
