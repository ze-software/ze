// Design: docs/architecture/api/commands.md -- system RIB show proxy handlers
// Related: register.go -- registers these proxies beside the plugin's command declarations
//
// Owned by the system RIB plugin, so removing it removes the show rib, show
// rib candidates, show nexthop-table and show ecmp-groups command nodes
// (yang/ze-sysrib-cmd.yang), these proxies and the handlers together
// (ai/rules/plugins.md).

package sysrib

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The commands the system RIB serves beside cmdShowRIBCandidates, each the
// path of its node.
const (
	cmdShowRIB          = "show rib"
	cmdShowNexthopTable = "show nexthop-table"
	cmdShowECMPGroups   = "show ecmp-groups"
)

// showCommandRPCs answers the builtins that serve the system RIB's show
// command nodes by forwarding to the plugin process. Each node declares no
// leaf, so the dispatcher refuses every word typed after it, except the one
// word show rib candidates takes, which it rewrites into the command's
// default selector (| limit prefix) and hands on as a pipe operation.
func showCommandRPCs() []pluginserver.RPCRegistration {
	return []pluginserver.RPCRegistration{
		{WireMethod: "ze-sysrib:show-rib", Handler: forwardShow(cmdShowRIB), PluginCommand: cmdShowRIB},
		{WireMethod: "ze-sysrib:show-rib-candidates", Handler: forwardShow(cmdShowRIBCandidates), PluginCommand: cmdShowRIBCandidates},
		{WireMethod: "ze-sysrib:show-nexthop-table", Handler: forwardShow(cmdShowNexthopTable), PluginCommand: cmdShowNexthopTable},
		{WireMethod: "ze-sysrib:show-ecmp-groups", Handler: forwardShow(cmdShowECMPGroups), PluginCommand: cmdShowECMPGroups},
	}
}

// forwardShow answers the proxy handler of one system RIB show command: it
// forwards no word, and the declared operations travel with the context
// (CommandContext.PipeOperations).
func forwardShow(name string) pluginserver.Handler {
	return func(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		d := ctx.Dispatcher()
		if d == nil {
			return plugin.OperatorErrorResponse(opererr.New(
				name+" cannot run without an active command dispatcher",
				"The request cannot be forwarded to the running system RIB plugin.",
				"ze show plugin list",
			)), nil
		}
		return d.ForwardToPlugin(ctx, name, nil, ctx.PeerSelector())
	}
}
