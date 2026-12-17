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
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

func init() {
	pluginserver.RegisterRPCs(
		// The hidden command `show rib connected` is forwarded to (show_rib_provider.go).
		pluginserver.RPCRegistration{
			WireMethod:    "ze-connected:show-rib",
			Handler:       forwardShowRIBProvider,
			PluginCommand: cmdShowRIBProvider,
		},
	)
}

// forwardShowRIBProvider is reached only by the dispatcher's provider
// forwarding of a `show rib` line that selects connected, which hands it the
// line's operations; typed directly, the dispatcher refuses it first.
func forwardShowRIBProvider(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"connected command dispatcher unavailable",
			"the daemon command dispatcher is not wired in this context",
			"ze show status",
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowRIBProvider, nil, ctx.PeerSelector())
}
