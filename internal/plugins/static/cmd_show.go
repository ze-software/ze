// Design: docs/architecture/static-routes.md -- static answers show rib static as a protocol provider
// Related: show_rib_provider.go -- the provider, its hidden command and the rows it answers
// Related: register.go -- commandDecls declares the hidden command; init registers the provider
//
// Owned by the static plugin so that removing it removes the hidden command,
// its schema and this handler together. See ai/rules/plugins.md.

package static

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

func init() {
	plugindispatch.RegisterRPCs(
		// The hidden command `show rib static` is forwarded to (show_rib_provider.go).
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-static:show-rib",
			Handler:       forwardShowRIBProvider,
			PluginCommand: cmdShowRIBProvider,
		},
	)
}

// forwardShowRIBProvider is reached only by the dispatcher's provider
// forwarding of a `show rib` line that selects static, which hands it the
// line's operations; typed directly, the dispatcher refuses it first.
func forwardShowRIBProvider(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"static command dispatcher unavailable",
			"the daemon command dispatcher is not wired in this context",
			"ze show status",
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowRIBProvider, nil, ctx.PeerSelector())
}
