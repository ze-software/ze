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
	"github.com/ze-software/ze/internal/core/opererr"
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
)

// leafName is the YANG leaf carrying the group name on all three commands.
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

func forwardShowDomainGroup(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show firewall domain-group: unexpected positional argument",
			"narrow domain groups through the limit pipe operation",
			fixShowDomainGroupPipe,
		)), nil
	}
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
