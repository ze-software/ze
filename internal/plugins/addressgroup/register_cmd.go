// Design: docs/architecture/address-group-owner.md -- daemon-side command forwarders, completion, and pipe value kind
// Related: register.go -- plugin registration and command/pipe declarations
// Related: command.go -- plugin-side command handlers
// Related: completion.go -- daemon-side sourced group name enumeration

package addressgroup

import (
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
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

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-addressgroup:show",
			Handler:       forwardShowAddressGroup,
			PluginCommand: cmdShowAddressGroup,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-addressgroup:update",
			Handler:       forwardUpdateAddressGroup,
			PluginCommand: cmdUpdateAddressGroup,
			Complete:      completeGroupName,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-addressgroup:clear",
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

func forwardShowAddressGroup(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdShowAddressGroup, nil, ctx.PeerSelector())
}

func forwardUpdateAddressGroup(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdUpdateAddressGroup, ctx.ArgsOrSelector(validated.Tokens(), leafName), ctx.PeerSelector())
}

func forwardClearAddressGroup(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdClearAddressGroup, ctx.ArgsOrSelector(validated.Tokens(), leafName), ctx.PeerSelector())
}
