// Design: docs/architecture/api/commands.md — show rr proxy handlers.
// Owned by the bgp-rr plugin so that removing the route-reflector surface
// removes the `show rr ...` command, its schema, and these handlers together.
// See ai/rules/plugins.md.

package rr

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowRR      = "show rr"
	cmdShowRRPeers = "show rr peers"
)

func init() {
	// Keep `show rr` pipes (`| status`, `| summary`) and shape isolated from
	// `show rr peers` so child commands keep their own declared surface.
	command.RegisterChildBoundary(cmdShowRR)
	command.RegisterInstanceCommand(cmdShowRR, cmdShowRRPeers)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-bgp:show-rr",
			Handler:       forwardShowRR,
			PluginCommand: cmdShowRR,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-bgp:show-rr-peers",
			Handler:       forwardShowRRPeers,
			PluginCommand: cmdShowRRPeers,
		},
	)
}

// refuseShowRRArgs refuses a word left after `show rr`. A word naming one of
// its views (`status`, `summary`) never arrives here: the dispatcher rewrites
// `show rr status` into `show rr | status` first (command.CanonicalLine).
func refuseShowRRArgs(args []string) *opererr.Error {
	if len(args) == 0 {
		return nil
	}
	return opererr.New(
		"show rr does not take positional arguments",
		"Use | status or | summary on show rr, or run show rr peers.",
		"ze show rr | status",
	)
}

func forwardShowRR(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if err := refuseShowRRArgs(args); err != nil {
		return plugin.OperatorErrorResponse(err), nil
	}
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowRR, args, ctx.PeerSelector())
}

func forwardShowRRPeers(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowRRPeers, args, ctx.PeerSelector())
}
