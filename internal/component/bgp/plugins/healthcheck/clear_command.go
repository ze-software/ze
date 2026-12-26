// Design: docs/architecture/bgp/healthcheck-plugin.md -- healthcheck plugin design
// Related: healthcheck.go -- handleReset, which the forwarded command reaches
// Related: yang/ze-healthcheck-cmd.yang -- the clear bgp healthcheck node and its name leaf

package healthcheck

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	// wireClearHealthcheck is the ze:command of clear bgp healthcheck in
	// ze-healthcheck-cmd.yang.
	wireClearHealthcheck = "ze-bgp:clear-healthcheck"
	// leafProbeName is the leaf of that node holding the probe to reset.
	leafProbeName = "name"
)

// clearCommandRPC is the proxy the clear bgp healthcheck node binds. The
// dispatcher judges the line against the node's name leaf, so a word typed
// after the probe name is refused before this runs, and the proxy hands the
// plugin the one word its handler reads (handleReset).
func clearCommandRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireClearHealthcheck,
		Handler:       forwardClearHealthcheck,
		PluginCommand: cmdClearHealthcheck,
	}
}

// forwardClearHealthcheck forwards clear bgp healthcheck with the probe name the
// dispatcher bound to the name leaf.
//
// It MUST forward, never dispatch: dispatching the same command string would
// route it straight back to this handler and recurse.
func forwardClearHealthcheck(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	name, found := validated.Value(leafProbeName)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdClearHealthcheck+" names no probe, so no probe was reset",
			"the command resets one probe, and the name leaf holds none",
			"ze "+cmdClearHealthcheck+" <probe>",
		)), nil
	}
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdClearHealthcheck+" was not run: the daemon's command dispatcher is not available",
			"the command is answered by the bgp-healthcheck plugin's process, and nothing can forward it there while the daemon starts or stops",
			"ze show doctor",
		)), nil
	}
	return dispatcher.ForwardToPlugin(ctx, cmdClearHealthcheck, []string{name}, ctx.PeerSelector())
}
