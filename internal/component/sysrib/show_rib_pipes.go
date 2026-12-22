// Design: docs/architecture/api/commands.md -- per-command declarations: show rib's keys, views, default selector and protocol providers
// Related: register.go -- commandDecls and pipeDecls, the two declarations Stage 1 and init() share, and show rib opened to providers
// Related: register_route_value_kinds.go -- the value kinds the keys below name
// Related: ../../core/rib/ribrows/query.go -- the shared keys and views, named once for show rib and every provider

package sysrib

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// pipeArgumentNone is the Stage 1 spelling of an operation that takes no
// argument (command.ArgNone).
const pipeArgumentNone = "none"

// showRIBSelectorChoices is show rib's default selector: one word after the
// command is the value of the first key, in this order, whose kind accepts it.
// An address is a longest match, a prefix an exact match, the start of a
// prefix as Ze prints it (`10.0.`, `2001:db8:`) the prefix text, and a
// registered protocol name the protocol: `show rib 10.1.1.1` runs as
// `show rib | limit longest-match 10.1.1.1`, `show rib static` as
// `show rib | limit protocol static`. A word no choice accepts (`fe80`, with no
// colon and no registered protocol of that name) is refused. The protocol
// choice is judged by its key's kind, route-protocol, so it accepts exactly
// the names the redistribution registry holds, with no list here.
func showRIBSelectorChoices() []rpc.SelectorChoiceDecl {
	return []rpc.SelectorChoiceDecl{
		{Key: ribrows.KeyLongestMatch},
		{Key: ribrows.KeyExact},
		{Key: ribrows.KeyPrefix, Kind: valueKindIPPrefixFragment},
		{Key: ribrows.KeyProtocol},
	}
}

// showRIBKeyValues declares show rib's shared `| limit` keys, each with the
// value kind that judges its value.
func showRIBKeyValues() []rpc.KeyValueDecl {
	return []rpc.KeyValueDecl{
		{Key: ribrows.KeyProtocol, Kind: valueKindRouteProtocol},
		{Key: ribrows.KeyFamily, Kind: valueKindAddressFamily},
		{Key: ribrows.KeyLongestMatch, Kind: command.ValueKindIPAddressNoZone},
		{Key: ribrows.KeyCovering, Kind: command.ValueKindIPAddressNoZone},
		{Key: ribrows.KeyNextHop, Kind: command.ValueKindIPAddressNoZone},
		{Key: ribrows.KeyExact, Kind: valueKindExactPrefix},
		{Key: ribrows.KeyLonger, Kind: valueKindNetworkPrefix},
		{Key: ribrows.KeyPrefix, Kind: valueKindRoutePrefixText},
		{Key: ribrows.KeyTable, Kind: valueKindRoutingTable},
		{Key: ribrows.KeyTableID, Kind: valueKindRoutingTableID},
	}
}

// showRIBKeyExample answers the value a refusal of the shared show rib query
// fixes a `| limit` line with (ribrows.RegisterKeyExamples): the example of
// the value kind showRIBKeyValues declares for key (command.KindExample), so
// the example has one source, the kind. It answers false for a key show rib
// does not declare and for a kind no package in this build registered.
func showRIBKeyExample(key string) (string, bool) {
	for _, decl := range showRIBKeyValues() {
		if decl.Key != key {
			continue
		}
		kind, registered := command.LookupValueKind(decl.Kind)
		if !registered {
			return "", false
		}
		return command.KindExample(kind), true
	}
	return "", false
}

// showRIBPipeDecls declares show rib's shared `| limit` keys
// (showRIBKeyValues) and its shared views.
func showRIBPipeDecls() []sdk.PipeDecl {
	keys := showRIBKeyValues()
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		names = append(names, key.Key)
	}
	return []sdk.PipeDecl{
		{
			Command:     cmdShowRIB,
			Name:        ribrows.OperationLimit,
			Description: "Narrow the routes by protocol, family, longest match, covering address, next hop, exact prefix, longer prefixes, prefix text, routing table, or routing table number",
			Argument:    "text",
			Keys:        names,
			KeyValues:   keys,
		},
		{Command: cmdShowRIB, Name: ribrows.ViewBest, Argument: pipeArgumentNone,
			Description: "Show the selected rows: the path the RIB selected for each prefix and its equal-cost members"},
		{Command: cmdShowRIB, Name: ribrows.ViewHidden, Argument: pipeArgumentNone,
			Description: "Show the paths an import chain hid, with the chain that hid each"},
		{Command: cmdShowRIB, Name: ribrows.ViewECMP, Argument: pipeArgumentNone,
			Description: "Show the selected rows of the prefixes that forward over equal-cost paths"},
		{Command: cmdShowRIB, Name: ribrows.ViewTotals, Argument: pipeArgumentNone, ReplacesAnswer: true,
			Description: "Count the rows, prefixes and selected rows by protocol and family"},
		{Command: cmdShowRIB, Name: ribrows.ViewHistogram, Argument: pipeArgumentNone, ReplacesAnswer: true,
			Description: "Count the prefixes by prefix length for each family"},
	}
}
