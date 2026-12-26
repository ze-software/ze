// Design: docs/architecture/bgp/healthcheck-plugin.md -- healthcheck plugin design
// Related: healthcheck.go -- commandDecls and pipeDecls, the Stage 1 declaration of the command this proxy forwards
// Related: yang/ze-healthcheck-cmd.yang -- the show bgp healthcheck node

package healthcheck

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// wireShowHealthcheck is the ze:command of show bgp healthcheck in
// ze-healthcheck-cmd.yang.
const wireShowHealthcheck = "ze-bgp:show-healthcheck"

// showCommandRPC is the proxy the show bgp healthcheck node binds.
func showCommandRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowHealthcheck,
		Handler:       forwardShowHealthcheck,
		PluginCommand: cmdShowHealthcheck,
	}
}

// forwardShowHealthcheck forwards show bgp healthcheck to the bgp-healthcheck
// process. It reads no word typed after the command: the YANG node declares no
// leaf, so the dispatcher rewrites a lone probe name into `| limit name <name>`
// and a lone view word into its pipe, and refuses every other word before this
// runs. The declared operations travel with the context
// (CommandContext.PipeOperations).
//
// It MUST forward, never dispatch: dispatching the same command string would
// route it straight back to this handler and recurse.
func forwardShowHealthcheck(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdShowHealthcheck+" was not run: the daemon's command dispatcher is not available",
			"the command is answered by the bgp-healthcheck plugin's process, and nothing can forward it there while the daemon starts or stops",
			"ze show doctor",
		)), nil
	}
	return dispatcher.ForwardToPlugin(ctx, cmdShowHealthcheck, nil, ctx.PeerSelector())
}
