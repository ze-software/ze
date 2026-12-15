// Design: docs/architecture/address-group-owner.md -- daemon-side command forwarders, completion, and pipe value kind
// Related: register.go -- plugin registration and command/pipe declarations
// Related: command.go -- plugin-side command handlers
// Related: completion.go -- daemon-side sourced group name enumeration

package addressgroup

import (
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/policygroup"
)

const (
	cmdShowAddressGroup   = "show policy address-group"
	cmdUpdateAddressGroup = "update policy address-group"
	cmdClearAddressGroup  = "clear policy address-group"

	leafName = "name"

	pipeOpLimit = "limit"
	pipeArgText = "text"

	valueKindAddressGroup = "address-group-name"
)

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name:      valueKindAddressGroup,
		Check:     checkAddressGroupName,
		Noun:      "sourced policy address-group name",
		Plural:    "sourced policy address groups",
		Example:   "blocklist",
		Form:      "An address-group name is 1..64 ASCII letters, digits, hyphens, or underscores.",
		Enumerate: enumerateSourcedGroups,
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod:    "ze-address-group:show",
			Handler:       forwardShowAddressGroup,
			PluginCommand: cmdShowAddressGroup,
		},
		pluginserver.RPCRegistration{
			WireMethod:    "ze-address-group:update",
			Handler:       forwardUpdateAddressGroup,
			PluginCommand: cmdUpdateAddressGroup,
			Complete:      completeGroupName,
		},
		pluginserver.RPCRegistration{
			WireMethod:    "ze-address-group:clear",
			Handler:       forwardClearAddressGroup,
			PluginCommand: cmdClearAddressGroup,
			Complete:      completeGroupName,
		},
	)
}

func checkAddressGroupName(value string) (string, command.ValueVerdict, string) {
	if !policygroup.ValidName(value) {
		return "", command.ValueMalformed, ""
	}
	known := enumerateSourcedGroups()
	if len(known) > 0 {
		if !slices.Contains(known, value) {
			return "", command.ValueUnknown, ""
		}
	}
	return value, command.ValueAccepted, ""
}

func forwardShowAddressGroup(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowAddressGroup, nil, ctx.PeerSelector())
}

func forwardUpdateAddressGroup(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdUpdateAddressGroup, ctx.ArgsOrSelector(validated.Tokens(), leafName), ctx.PeerSelector())
}

func forwardClearAddressGroup(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdClearAddressGroup, ctx.ArgsOrSelector(validated.Tokens(), leafName), ctx.PeerSelector())
}
