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
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowInterface                = "show interface"
	cmdShowInterfaceBrief           = "show interface brief"
	cmdShowInterfaceCounters        = "show interface counters"
	cmdShowInterfaceErrors          = "show interface errors"
	cmdShowInterfaceRate            = "show interface rate"
	cmdShowInterfaceScan            = "show interface scan"
	cmdShowInterfacePPPoEClient     = "show interface pppoe-client"
	cmdShowInterfaceDelegatedPrefix = "show interface delegated-prefix"

	pipeOpLimit     = "limit"
	pipeOpExtensive = "extensive"
	limitKeyType    = "type"

	fixShowInterface         = "show interface | limit name <name> | extensive"
	fixShowInterfaceCounters = "show interface counters | limit name <name>"
	fixShowDoctor            = "ze show doctor"
	whyIfaceBackendErr       = "the interface backend returned an error"
)

func init() {
	command.RegisterPipeFilters([]string{cmdShowInterface},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow interfaces by name or type",
			Argument:    command.ArgText,
			Keys:        []string{fieldName, limitKeyType},
		},
		command.PipeFilter{
			Name:        pipeOpExtensive,
			Description: "Show full detail for matched interfaces",
			Argument:    command.ArgNone,
		},
	)
	// Explicit per-command declaration on `show interface counters` blocks
	// longest-prefix inheritance of `extensive` and `type` from `show interface`.
	command.RegisterPipeFilters([]string{cmdShowInterfaceCounters},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow interface counters by interface name",
			Argument:    command.ArgText,
			Keys:        []string{fieldName},
		},
	)
	// Empty filter floors prevent `limit` and `extensive` on `show interface`
	// from leaking onto sibling subcommands via longest-prefix lookup.
	command.RegisterPipeFilters([]string{
		cmdShowInterfaceBrief,
		cmdShowInterfaceErrors,
		cmdShowInterfaceRate,
		cmdShowInterfaceScan,
		cmdShowInterfacePPPoEClient,
		cmdShowInterfaceDelegatedPrefix,
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface", Handler: handleShowInterface},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-brief", Handler: handleShowInterfaceBrief},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-errors", Handler: handleShowInterfaceErrors},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-rate", Handler: handleShowInterfaceRateCmd, PluginCommand: iface.RateCommand},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-counters", Handler: handleShowInterfaceCounters},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-scan", Handler: handleShowInterfaceScan},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-pppoe-client", Handler: handleShowInterfacePPPoEClient, PluginCommand: iface.PPPoEClientCommand},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-delegated-prefix", Handler: handleShowInterfaceDelegatedPrefix, PluginCommand: iface.DelegatedPrefixCommand},
	)
}

// handleShowInterface serves `show interface`, narrowing server-side when
// `| limit name <name>` or `| limit type <type>` is present and accepting
// `| extensive` for full detail. Stray positional tokens are refused with the
// pipe form as the fix.
func handleShowInterface(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface: unexpected positional argument",
			"narrow interfaces through | limit name <name> or | limit type <type>",
			fixShowInterface,
		)), nil
	}
	ops := validated.PipeOperations()
	names := command.PipeKeyValues(ops, pipeOpLimit, fieldName)
	types := command.PipeKeyValues(ops, pipeOpLimit, limitKeyType)
	_ = command.HasPipeOperation(ops, pipeOpExtensive)

	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface: multiple limit name filters are not supported",
			"show interface narrows to one interface name at a time",
			fixShowInterface,
		)), nil
	}
	if len(types) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface: multiple limit type filters are not supported",
			"show interface narrows to one interface type at a time",
			"show interface | limit type <type>",
		)), nil
	}
	if len(names) == 1 {
		if len(types) == 1 {
			return showInterfaceByNameAndType(names[0], types[0])
		}
		return showInterfaceDetail(names[0])
	}
	if len(types) == 1 {
		return showInterfaceByType(types[0])
	}
	return showInterfaceAll()
}

// handleShowInterfaceBrief serves `show interface brief`.
func handleShowInterfaceBrief(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return showInterfaceBrief()
}

// handleShowInterfaceErrors serves `show interface errors`.
func handleShowInterfaceErrors(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return showInterfaceErrors()
}

// handleShowInterfaceRateCmd serves `show interface rate [<name>]`. The optional
// name is the one remaining token, and the rates come from the iface plugin
// (interface_rate.go, rateResponse).
func handleShowInterfaceRateCmd(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return rateResponse(ctx, validated.Tokens())
}

// handleShowInterfaceCounters serves `show interface counters` (all interfaces
// bare, or one interface via `| limit name <name>`).
func handleShowInterfaceCounters(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface counters: unexpected positional argument",
			"narrow interface counters through the limit pipe operation",
			fixShowInterfaceCounters,
		)), nil
	}
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, fieldName)
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface counters: multiple limit name filters are not supported",
			"show interface counters narrows to one interface name at a time",
			fixShowInterfaceCounters,
		)), nil
	}
	if len(names) == 1 {
		return showInterfaceCounters(names[0])
	}
	return showInterfaceCountersAll()
}

func showInterfaceDetail(name string) (*plugin.Response, error) {
	info, err := iface.GetInterface(name)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface: could not read interface "+name,
			whyIfaceBackendErr,
			cmdShowInterface,
		)), nil //nolint:nilerr // operational error in Response
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: info}, nil
}

func showInterfaceByNameAndType(name, wantedType string) (*plugin.Response, error) {
	info, err := iface.GetInterface(name)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface: could not read interface "+name,
			whyIfaceBackendErr,
			cmdShowInterface,
		)), nil //nolint:nilerr // operational error in Response
	}
	if !strings.EqualFold(info.Type, wantedType) {
		var tb textbuf.Buffer
		tb.Str("interface ").Quoted(name).Str(" has type ").Quoted(info.Type).Str(", not ").Quoted(wantedType)
		return plugin.OperatorErrorResponse(opererr.New(
			tb.String(),
			"the requested name and type limits do not match the same interface",
			"show interface | limit name "+name,
		)), nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: info}, nil
}

func showInterfaceCounters(name string) (*plugin.Response, error) {
	info, err := iface.GetInterface(name)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface counters: could not read interface "+name,
			whyIfaceBackendErr,
			cmdShowInterfaceCounters,
		)), nil //nolint:nilerr // operational error in Response
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(interfaceCountersRow(info))}, nil
}

func showInterfaceCountersAll() (*plugin.Response, error) {
	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface counters: could not list interfaces",
			whyIfaceBackendErr,
			cmdShowInterface,
		)), nil //nolint:nilerr // operational error in Response
	}
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		rows = append(rows, interfaceCountersRow(&ifaces[i]))
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: rows,
		},
	}, nil
}

func interfaceCountersRow(info *iface.InterfaceInfo) map[string]any {
	if info.Stats == nil {
		return map[string]any{
			fieldName: info.Name,
			"stats":   "no counters available",
		}
	}
	return map[string]any{
		fieldName: info.Name,
		"stats":   info.Stats,
	}
}

func showInterfaceAll() (*plugin.Response, error) {
	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface: could not list interfaces",
			whyIfaceBackendErr,
			fixShowDoctor,
		)), nil //nolint:nilerr // operational error in Response
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Slice[iface.InterfaceInfo](ifaces)}, nil
}

// handleShowInterfaceScan discovers OS interfaces, classifies them by Ze
// type, and returns a JSON array of DiscoveredInterface. The interactive
// CLI pipe framework handles table/yaml/json rendering on the client side.
func handleShowInterfaceScan(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	discovered, err := iface.DiscoverInterfaces()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface scan: could not discover interfaces",
			whyIfaceBackendErr,
			fixShowDoctor,
		)), nil //nolint:nilerr // operational error in Response
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Slice[iface.DiscoveredInterface](discovered)}, nil
}

// showInterfaceByType filters the interface list to entries whose Type
// field matches (case-insensitive) the caller's argument. Unknown types
// reject with a sorted list of valid types derived from the running set.
func showInterfaceByType(wanted string) (*plugin.Response, error) {
	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface: could not list interfaces",
			whyIfaceBackendErr,
			fixShowDoctor,
		)), nil //nolint:nilerr // operational error in Response
	}
	wantedLower := strings.ToLower(wanted)
	seen := make(map[string]struct{})
	filtered := make([]iface.InterfaceInfo, 0, len(ifaces))
	for i := range ifaces {
		t := strings.ToLower(ifaces[i].Type)
		seen[t] = struct{}{}
		if t == wantedLower {
			filtered = append(filtered, ifaces[i])
		}
	}
	if len(filtered) == 0 {
		valid := make([]string, 0, len(seen))
		for t := range seen {
			if t != "" {
				valid = append(valid, t)
			}
		}
		slices.Sort(valid)
		msg := "unknown interface type " + strconv.Quote(wanted)
		why := "no interfaces have a classified type"
		if len(valid) > 0 {
			why = "valid types: " + textbuf.Join(valid, ", ")
		}
		return plugin.OperatorErrorResponse(opererr.New(msg, why, cmdShowInterface)), nil
	}
	// Single-key wrapper so the `| table` renderer unwraps to the
	// slice and produces a proper columnar table (see
	// internal/component/command/pipe_table.go renderValue). Count is
	// available via `| count`; the requested type is known to the
	// caller from the command line.
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: filtered,
		},
	}, nil
}

// showInterfaceErrors returns the interfaces with any non-zero error or
// drop counter (RxErrors, RxDropped, TxErrors, TxDropped). Interfaces
// without stats are skipped.
func showInterfaceErrors() (*plugin.Response, error) {
	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface errors: could not list interfaces",
			whyIfaceBackendErr,
			fixShowDoctor,
		)), nil //nolint:nilerr // operational error in Response
	}
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		s := ifaces[i].Stats
		if s == nil {
			continue
		}
		if s.RxErrors == 0 && s.RxDropped == 0 && s.TxErrors == 0 && s.TxDropped == 0 {
			continue
		}
		rows = append(rows, map[string]any{
			fieldName:    ifaces[i].Name,
			"rx-errors":  s.RxErrors,
			"rx-dropped": s.RxDropped,
			"tx-errors":  s.TxErrors,
			"tx-dropped": s.TxDropped,
		})
	}
	// Single-key wrapper so `| table` unwraps to the slice and renders
	// columnar output. Count is derivable via `| count`.
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: rows,
		},
	}, nil
}

// showInterfaceBrief returns a compact one-line-per-interface summary.
func showInterfaceBrief() (*plugin.Response, error) {
	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface brief: could not list interfaces",
			whyIfaceBackendErr,
			fixShowDoctor,
		)), nil //nolint:nilerr // operational error in Response
	}
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		row := map[string]any{
			fieldName: ifaces[i].Name,
			"state":   ifaces[i].State,
			"mtu":     ifaces[i].MTU,
		}
		if len(ifaces[i].Addresses) > 0 {
			row["address"] = ifaces[i].Addresses[0].Address + textbuf.StrInt("/", int64(ifaces[i].Addresses[0].PrefixLength))
		}
		rows = append(rows, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: rows,
			"count":         len(rows),
		},
	}, nil
}
