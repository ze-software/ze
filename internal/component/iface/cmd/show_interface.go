// Design: docs/features/interfaces.md -- `show interface` family handlers
// Related: show_neighbor.go -- sibling iface-owned show command
//
// Owned by the iface component: every handler here reads interface state
// through the iface backend (iface.ListInterfaces / GetInterface /
// DiscoverInterfaces). Relocated from the central cmd/show package so that
// removing iface removes the whole `show interface` surface. See
// ai/rules/plugins.md.

package cmd

import (
	"errors"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowInterface                = iface.ShowInterfaceCommand
	cmdShowInterfaceRate            = "show interface rate"
	cmdShowInterfaceScan            = "show interface scan"
	cmdShowInterfacePPPoEClient     = "show interface pppoe-client"
	cmdShowInterfaceDelegatedPrefix = "show interface delegated-prefix"

	// The `show interface` pipe operations and `| limit` keys are declared in
	// package iface, whose ShowInterfaceQuery applies them on both routes.
	pipeOpLimit     = iface.ShowInterfaceOpLimit
	pipeOpStatus    = iface.ShowInterfaceOpStatus
	pipeOpSummary   = iface.ShowInterfaceOpSummary
	pipeOpErrors    = iface.ShowInterfaceOpErrors
	pipeOpCounters  = iface.ShowInterfaceOpCounters
	pipeOpExtensive = iface.ShowInterfaceOpExtensive
	pipeOpRecursive = iface.ShowInterfaceOpRecursive
	limitKeyType    = iface.ShowInterfaceKeyType

	fieldState      = "state"
	fieldType       = "type"
	fieldMTU        = "mtu"
	fieldMACAddress = "mac-address"
	fieldAddresses  = "addresses"
	fieldAlias      = "alias"
	fieldIndex      = "index"
	fieldAddress    = "address"
	fieldCount      = "count"
	fieldRates      = "rates"
	fieldSessions   = "sessions"
	fieldPrefixes   = "prefixes"

	// Row and event keys shared by the route, neighbor, delegated-prefix
	// and netlink monitor column registrations.
	fieldInterface      = "interface"
	fieldInterfaceIndex = "interface-index"
	fieldDevice         = "device"
	fieldProtocol       = "protocol"

	fixShowInterfaceRate = "show interface rate | limit name <name>"
	fixShowDoctor        = "ze show doctor"
	whyIfaceBackendErr   = "the interface backend returned an error"
	whyNoShowBackend     = "ze reads the host's interfaces through a backend, and none is loaded"
)

func init() {
	// Confine `show interface` pipes, shape, columns, and address-fields so
	// sibling subcommands (`scan`, `rate`, `pppoe-client`, `delegated-prefix`)
	// never inherit parent declarations via longest-prefix lookup.
	command.RegisterChildBoundary(cmdShowInterface)

	command.RegisterShape([]string{cmdShowInterface}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowInterface},
		command.ColumnOrder{
			fieldName, fieldState, fieldType, fieldMTU,
			fieldMACAddress, fieldAddresses, fieldAlias, fieldIndex,
		},
	)
	command.RegisterAddressFields([]string{cmdShowInterface}, fieldAddress)
	command.RegisterPipeFilters([]string{cmdShowInterface},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow interfaces by name or type",
			Argument:    command.ArgText,
			Keys:        []string{fieldName, limitKeyType},
			KeyKinds: map[string]string{
				fieldName:    command.ValueKindName,
				limitKeyType: valueKindInterfaceType,
			},
		},
		command.PipeFilter{
			Name:        pipeOpSummary,
			Description: "Show compact one-line summary per interface",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpStatus,
			Description: "Show interface operational status summary",
			Argument:    command.ArgNone,
		},
		// `| errors` and `| counters` are views: each replaces the interface
		// rows with counter rows, so the dispatcher hands the command nothing
		// typed after either, and the query one view per line.
		command.PipeFilter{
			Name:           pipeOpErrors,
			Description:    "Show interfaces with non-zero error or drop counters",
			Argument:       command.ArgNone,
			ReplacesAnswer: true,
		},
		command.PipeFilter{
			Name:           pipeOpCounters,
			Description:    "Show interface Rx and Tx counters",
			Argument:       command.ArgNone,
			ReplacesAnswer: true,
		},
		command.PipeFilter{
			Name:        pipeOpExtensive,
			Description: "Show full detail including stats and QoS maps",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpRecursive,
			Description: "Expand all nested interface fields without depth limit",
			Argument:    command.ArgNone,
		},
	)

	command.RegisterShape([]string{cmdShowInterfaceScan}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowInterfaceScan},
		command.ColumnOrder{fieldName, fieldType, fieldMACAddress},
	)
	command.RegisterAddressFields([]string{cmdShowInterfaceScan})

	command.RegisterShape([]string{cmdShowInterfaceRate}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowInterfaceRate},
		command.ColumnOrder{fieldName, "rx-bps", "tx-bps", "rx-pps", "tx-pps"},
	)
	command.RegisterAddressFields([]string{cmdShowInterfaceRate})
	command.RegisterPipeFilters([]string{cmdShowInterfaceRate},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow interface rates by interface name",
			Argument:    command.ArgText,
			Keys:        []string{fieldName},
			KeyKinds:    map[string]string{fieldName: command.ValueKindName},
		},
	)
	// One word after either command is the interface it narrows to
	// (`show interface eth0` runs as `show interface | limit name eth0`); the
	// dispatcher rewrites it, so no handler here reads a positional word.
	// `errors` and `counters` are views and run as `| errors` and `| counters`.
	command.RegisterDefaultSelector([]string{cmdShowInterface, cmdShowInterfaceRate}, command.SelectByKey(fieldName))

	command.RegisterShape([]string{cmdShowInterfacePPPoEClient}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowInterfacePPPoEClient},
		command.ColumnOrder{
			fieldName, fieldState, "source-interface", "ppp-interface",
			"session-id", "local-ip", "peer-ip", "uptime", "dns-servers", "delegated-prefixes",
		},
	)
	command.RegisterAddressFields([]string{cmdShowInterfacePPPoEClient}, "local-ip", "peer-ip")

	command.RegisterShape([]string{cmdShowInterfaceDelegatedPrefix}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowInterfaceDelegatedPrefix},
		command.ColumnOrder{
			fieldInterface, "unit", "source", "subnet-id",
			fieldState, fieldDevice, fieldAddress, limitKeyPrefix, "delegated",
		},
	)
	command.RegisterAddressFields([]string{cmdShowInterfaceDelegatedPrefix}, fieldAddress, limitKeyPrefix, "delegated")

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-interface", Handler: handleShowInterface},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-interface-rate", Handler: handleShowInterfaceRateCmd, PluginCommand: iface.RateCommand},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-interface-scan", Handler: handleShowInterfaceScan},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-interface-pppoe-client", Handler: handleShowInterfacePPPoEClient, PluginCommand: iface.PPPoEClientCommand},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-interface-delegated-prefix", Handler: handleShowInterfaceDelegatedPrefix, PluginCommand: iface.DelegatedPrefixCommand},
	)
}

// handleShowInterface serves `show interface` from the producer the local
// route `ze show interface` answers from too (iface.ShowInterfaceQuery):
// narrowed by `| limit name <name>` or `| limit type <type>`, projected by
// `| summary`, `| status`, `| errors` or `| counters`, and expanded with stats
// on `| extensive` or `| recursive`. It reads pipes only: the dispatcher
// rewrites a word typed after the command into its view or its `| limit name`,
// refuses any other, and judges each `| limit` value by its key's kind before
// this runs.
//
// It loads the default interface backend when none is loaded, whatever the
// config says (ensureShowBackend), as the local route loads one of its own.
func handleShowInterface(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	query, refusal := iface.NewShowInterfaceQuery(validated.PipeOperations())
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	if unloaded := ensureShowBackend(cmdShowInterface); unloaded != nil {
		return plugin.OperatorErrorResponse(unloaded), nil
	}
	answer, refusal := query.Answer()
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: answer}, nil
}

// ensureShowBackend gives commandPath, a command that lists the host's
// interfaces, the backend it reads: it loads the default one when none is
// loaded, whatever the config says. `ze show interface` needs no config, so
// without this the same line typed in `ze cli` is refused on a daemon that has
// none loaded. A backend already loaded is kept, and one loaded here stays
// loaded for every later reader in the daemon.
//
// It answers the refusal of a default backend that does not load. A build with
// no default backend answers nil, and the read that follows refuses with
// iface.ErrNoBackendLoaded, so the operator is never given an empty list.
func ensureShowBackend(commandPath string) *opererr.Error {
	err := iface.EnsureBackend()
	if err == nil {
		return nil
	}
	if errors.Is(err, iface.ErrNoBackendLoaded) {
		return nil
	}
	return opererr.Wrap(err,
		commandPath+": could not load the default interface backend",
		whyNoShowBackend,
		fixShowDoctor)
}

// handleShowInterfaceRateCmd serves `show interface rate`, narrowed through
// `| limit name <name>`, which the dispatcher writes for a word typed after the
// command too. An unknown name is refused by the iface plugin, which holds the
// rate tracker and lists the interfaces it has a rate for.
func handleShowInterfaceRateCmd(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, fieldName)
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface rate: multiple limit name filters are not supported",
			"show interface rate narrows to one interface name at a time",
			fixShowInterfaceRate,
		)), nil
	}
	return rateResponse(ctx, names)
}

// handleShowInterfaceScan discovers OS interfaces, classifies them by Ze type,
// and returns a named JSON object envelope (`{"interfaces": [...]}`). It reads
// no argument: the model declares no leaf for the command, so the dispatcher
// refuses any word typed after it before this handler runs.
func handleShowInterfaceScan(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	if unloaded := ensureShowBackend(cmdShowInterfaceScan); unloaded != nil {
		return plugin.OperatorErrorResponse(unloaded), nil
	}
	discovered, err := iface.DiscoverInterfaces()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface scan: could not discover interfaces",
			whyIfaceBackendErr,
			fixShowDoctor,
		)), nil //nolint:nilerr // operational error in Response
	}
	if discovered == nil {
		discovered = []iface.DiscoveredInterface{}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: discovered,
		},
	}, nil
}
