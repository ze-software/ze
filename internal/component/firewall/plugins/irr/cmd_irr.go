// Design: docs/architecture/firewall/firewall-irr.md -- server-side YANG command forwarding for the
// firewall IRR plugin. The ze:command nodes in yang/ze-firewall-irr-cmd.yang need a
// registered RPC handler each; these forwarders hop the command straight to the
// plugin process via ForwardToPlugin, where command.go's handleCommand serves it.
// Owned by firewall-irr so removing the plugin removes the command nodes, these
// handlers, and the config schema together. See ai/rules/plugins.md.
//
// Fetching and removing a stored list are the irr plugin's `update irr` and
// `clear irr` (internal/plugins/irr/register_commands.go); this plugin answers
// only what it enforces.

package irr

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// Plugin command names -- shared with the plugin-side CommandDecl/handleCommand
// (irr.go, command.go) so the server forwarders and plugin handlers cannot diverge.
const (
	cmdShowIRR       = "show firewall irr"
	cmdShowIRRPrefix = "show firewall irr prefix"

	pipeOpLimit  = "limit"
	limitKeyName = "name"
)

func init() {
	command.RegisterPipeFilters([]string{cmdShowIRRPrefix}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow enforced prefixes by ASN or AS-SET name",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
		KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
	})
	// One word after the command is the reference (`show firewall irr prefix
	// AS-TEST` runs as `| limit name AS-TEST`). Declared here beside the pipe
	// filter, not in the plugin's Stage 1 command entry, because the keyed
	// `limit` operation is this compiled-in registration's, not a `pipes[]`
	// entry of the plugin's.
	command.RegisterDefaultSelector([]string{cmdShowIRRPrefix}, command.SelectByKey(limitKeyName))

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-firewall:show-irr-status",
			Handler:       forwardShowIRR,
			PluginCommand: cmdShowIRR,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-firewall:show-irr-prefix",
			Handler:       forwardShowIRRPrefix,
			PluginCommand: cmdShowIRRPrefix,
		},
	)
}

func forwardShowIRR(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowIRR, args, ctx.PeerSelector())
}

// forwardShowIRRPrefix forwards `show firewall irr prefix` and any declared
// `| limit name <name>` pipe operation (carried automatically by
// ForwardToPlugin from ctx.PipeOperations()). A word typed after the command
// reaches it already rewritten into that pipe by the dispatcher (the default
// selector), so no positional word is forwarded.
func forwardShowIRRPrefix(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowIRRPrefix, nil, ctx.PeerSelector())
}
