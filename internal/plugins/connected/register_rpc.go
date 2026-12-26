// Design: docs/architecture/rib/unified-locrib.md -- connected answers show rib connected as a protocol provider
// Related: show_rib_provider.go -- the provider, its hidden command and the rows it answers
// Related: register.go -- commandDecls declares the hidden command; init registers the provider
//
// Owned by the connected plugin so that removing it removes the hidden
// command, its schema and this handler together. See ai/rules/plugins.md.

package connected

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

func init() {
	plugindispatch.RegisterRPCs(
		// The hidden command `show rib connected` is forwarded to (show_rib_provider.go).
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-connected:show-rib",
			Handler:       forwardShowRIBProvider,
			PluginCommand: cmdShowRIBProvider,
		},
	)
}

// forwardShowRIBProvider is reached only by the dispatcher's provider
// forwarding of a `show rib` line that selects connected, which hands it the
// line's operations; typed directly, the dispatcher refuses it first. It names
// the table of `| limit table` by its number (ribrows.NumberedTable), because a
// forked connected holds no names and writes no table on the rows of an instance.
func forwardShowRIBProvider(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"connected command dispatcher unavailable",
			"the daemon command dispatcher is not wired in this context",
			"ze show status",
		)), nil
	}
	operations := ctx.PipeOperations()
	for i := range operations {
		args, err := ribrows.NumberedTable(operations[i].Name, operations[i].Args)
		if err != nil {
			return nil, err
		}
		operations[i].Args = args
	}
	return d.ForwardToPluginWithPipe(ctx, cmdShowRIBProvider, nil, operations, ctx.PeerSelector())
}
