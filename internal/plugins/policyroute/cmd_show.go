// Design: docs/architecture/api/commands.md — show policy routes proxy handler.
// Owned by the policyroute plugin so that removing it removes the
// `show policy routes` command, its schema, and this handler together. See
// ai/rules/plugins.md.

package policyroute

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowPolicyRoutes = "show policy routes"

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-policyroute:show-policy-routes",
			Handler:       forwardShowPolicyRoutes,
			PluginCommand: cmdShowPolicyRoutes,
		},
	)
}

func forwardShowPolicyRoutes(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowPolicyRoutes, args, ctx.PeerSelector())
}
