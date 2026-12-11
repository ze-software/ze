// Design: docs/architecture/firewall/firewall-domain-group.md -- server-side YANG command forwarding for
// the firewall domain-group plugin. The ze:command nodes in
// yang/ze-firewall-domain-group-cmd.yang need a registered RPC handler each; these
// forwarders hop the command straight to the plugin process via ForwardToPlugin,
// where command.go's handleCommand serves it. Owned by firewall-domain so removing
// the plugin removes the command nodes, these handlers, and the config schema
// together. See ai/rules/plugins.md.

package domain

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// Plugin command names -- shared with the plugin-side CommandDecl and
// handleCommand (domain.go, command.go) so the server forwarders and the plugin
// handlers cannot diverge.
const (
	cmdShowDomainGroup   = "show firewall domain-group"
	cmdUpdateDomainGroup = "update firewall domain-group"
	cmdClearDomainGroup  = "clear firewall domain-group"

	pipeOpLimit = "limit"
	pipeArgText = "text"

	// valueKindName types the `| limit name` key: the dispatcher judges the
	// value as one word, and showDomainGroup refuses a group it does not hold.
	valueKindName = command.ValueKindName
)

// leafName is the YANG leaf carrying the group name on update and clear, and
// the `| limit name` key (and default selector) of show. On update and clear,
// matchCommandTokens treats a key token that names an ArgDef as a typed
// selector keyword, so it binds the value into ctx.Selectors and leaves args
// empty (internal/component/plugin/server/command.go). The leaf here is `name`,
// which the command path does not spell, so the value stays in args; the
// selector is read anyway, because a dispatcher that started binding it would
// otherwise leave every invocation answering with its usage line, which is what
// it did to `update firewall irr asn` until CommandContext.ArgsOrSelector recovered it.
const leafName = "name"

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod:    "ze-firewall:show-domain-group-status",
			Handler:       forwardShowDomainGroup,
			PluginCommand: cmdShowDomainGroup,
		},
		pluginserver.RPCRegistration{
			WireMethod:    "ze-firewall:update-domain-group",
			Handler:       forwardUpdateDomainGroup,
			PluginCommand: cmdUpdateDomainGroup,
		},
		pluginserver.RPCRegistration{
			WireMethod:    "ze-firewall:clear-domain-group",
			Handler:       forwardClearDomainGroup,
			PluginCommand: cmdClearDomainGroup,
		},
	)
}

// forwardShowDomainGroup forwards `show firewall domain-group` and its
// `| limit name <group>` pipe operation (carried by ForwardToPlugin from
// ctx.PipeOperations()). A word typed after the command reaches it already
// rewritten into that pipe by the dispatcher (the command's default
// selector), so no positional word is forwarded.
func forwardShowDomainGroup(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowDomainGroup, nil, ctx.PeerSelector())
}

func forwardUpdateDomainGroup(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdUpdateDomainGroup, ctx.ArgsOrSelector(args, leafName), ctx.PeerSelector())
}

func forwardClearDomainGroup(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdClearDomainGroup, ctx.ArgsOrSelector(args, leafName), ctx.PeerSelector())
}
