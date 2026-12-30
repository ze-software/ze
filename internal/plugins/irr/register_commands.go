// Design: docs/architecture/irr-owner.md -- the daemon forwarders of the irr commands
// Owned by the irr plugin, so removing the plugin removes these command nodes,
// their handlers and the config schema together (ai/rules/plugins.md).

package irr

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// The YANG leaves of the commands that take a value (ze-irr-cmd.yang). Each is
// spelled like the command's last keyword, so the dispatcher binds the value as
// a typed selector and hands the forwarder empty args; ArgsOrSelector reads it
// back (internal/component/plugin/server/command.go).
const (
	leafASN     = "asn"
	leafASSet   = "as-set"
	fieldServer = "server"
)

func init() {
	registerIRRShapes()

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-irr:show-irr", Handler: forwardShowIRR, PluginCommand: cmdShowIRR},
		plugindispatch.RPCRegistration{WireMethod: "ze-irr:update-irr-all", Handler: forwardUpdateIRRAll, PluginCommand: cmdUpdateIRRAll},
		plugindispatch.RPCRegistration{WireMethod: "ze-irr:update-irr-asn", Handler: forwardUpdateIRRAsn, PluginCommand: cmdUpdateIRRAsn},
		plugindispatch.RPCRegistration{WireMethod: "ze-irr:update-irr-as-set", Handler: forwardUpdateIRRAsSet, PluginCommand: cmdUpdateIRRAsSet, Complete: completeASSetArgument},
		plugindispatch.RPCRegistration{WireMethod: "ze-irr:clear-irr-asn", Handler: forwardClearIRRAsn, PluginCommand: cmdClearIRRAsn},
		plugindispatch.RPCRegistration{WireMethod: "ze-irr:clear-irr-as-set", Handler: forwardClearIRRAsSet, PluginCommand: cmdClearIRRAsSet, Complete: completeASSetArgument},
	)
}

// completeASSetArgument offers, after `update irr as-set` and `clear irr
// as-set`, every AS-SET name the store holds (completion.go). It runs in the
// daemon beside the forwarders and reads the daemon's store, never the
// owner's process, so it answers while the owner runs forked or is stopped.
// The dispatcher matches the typed prefix (builtinArgCompletions), and the
// SSH tree hangs it on the command's node (WireArgCompletion). Safe for
// concurrent use.
func completeASSetArgument(_ plugindispatch.Runtime, completed []string) []plugindispatch.Completion {
	// Both commands take one AS-SET name, so no value follows a completed
	// name. The daemon store remains the source of first-position values.
	if len(completed) > 0 {
		if len(completed) != 1 {
			return nil
		}
		if completed[0] != leafASSet {
			return nil
		}
	}
	known := daemonKnownASSets()
	candidates := make([]plugindispatch.Completion, 0, len(known))
	for _, set := range known {
		candidates = append(candidates, plugindispatch.Completion{Value: set.name, ShortHelp: set.help()})
	}
	return candidates
}

// registerIRRShapes declares what `show irr` answers: one row per stored
// AS-SET, so the row operators apply. No field is an address (server is a
// host name or host:port), so none is declared and `| resolve` and `| origin`
// are not published for it.
func registerIRRShapes() {
	command.RegisterShape([]string{cmdShowIRR}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowIRR},
		command.ColumnOrder{
			"as-set", fieldServer, "status", "ipv4-count", "ipv6-count",
			"refreshed-at", "checked-at", "stale-since", "next-refresh", "generation", "consumers",
		},
	)
	command.RegisterAddressFields([]string{cmdShowIRR})
}

func forwardShowIRR(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowIRR, validated.Tokens(), ctx.PeerSelector())
}

func forwardUpdateIRRAll(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdUpdateIRRAll, validated.Tokens(), ctx.PeerSelector())
}

func forwardUpdateIRRAsn(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdUpdateIRRAsn, ctx.ArgsOrSelector(validated.Tokens(), leafASN), ctx.PeerSelector())
}

func forwardUpdateIRRAsSet(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdUpdateIRRAsSet, ctx.ArgsOrSelector(validated.Tokens(), leafASSet), ctx.PeerSelector())
}

func forwardClearIRRAsn(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdClearIRRAsn, ctx.ArgsOrSelector(validated.Tokens(), leafASN), ctx.PeerSelector())
}

func forwardClearIRRAsSet(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdClearIRRAsSet, ctx.ArgsOrSelector(validated.Tokens(), leafASSet), ctx.PeerSelector())
}
