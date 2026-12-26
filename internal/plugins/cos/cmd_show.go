// Design: docs/architecture/api/commands.md -- show class-of-service proxy handler
// Related: register.go -- registers this proxy beside the cleanup and session proxies
//
// Owned by the class-of-service plugin, so removing it removes the `show
// class-of-service` command node (yang/ze-cos-cmd.yang), this proxy and the
// handler together (ai/rules/plugins.md).

package cos

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// showCommand is the command the plugin serves, the path of its node.
	showCommand = "show class-of-service"
	// wireShowCommand is the wire method of the `show class-of-service` YANG
	// node.
	wireShowCommand = "ze-cos:show-class-of-service"
)

// showCommandRPC is the builtin that serves the `show class-of-service` YANG
// node by forwarding to the class-of-service process.
func showCommandRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowCommand,
		Handler:       forwardShowCommand,
		PluginCommand: showCommand,
	}
}

// forwardShowCommand forwards `show class-of-service` to the class-of-service
// process. It reads no word typed after the command: the YANG node declares no
// leaf, so the dispatcher refuses every such word before this runs.
func forwardShowCommand(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			showCommand+" cannot run without an active command dispatcher",
			"The request carries no connection to the ze daemon, so it cannot be forwarded to the running "+Name+" plugin.",
			"ze "+showCommand,
		)), nil
	}
	return d.ForwardToPlugin(ctx, showCommand, nil, ctx.PeerSelector())
}
