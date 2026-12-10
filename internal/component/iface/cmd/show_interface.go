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
	cmdShowInterfaceRate            = "show interface rate"
	cmdShowInterfaceScan            = "show interface scan"
	cmdShowInterfacePPPoEClient     = "show interface pppoe-client"
	cmdShowInterfaceDelegatedPrefix = "show interface delegated-prefix"

	pipeOpLimit     = "limit"
	pipeOpStatus    = "status"
	pipeOpSummary   = "summary"
	pipeOpErrors    = "errors"
	pipeOpCounters  = "counters"
	pipeOpExtensive = "extensive"
	pipeOpRecursive = "recursive"
	limitKeyType    = "type"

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

	fixShowInterface     = "show interface | limit name <name>"
	fixShowInterfaceRate = "show interface rate | limit name <name>"
	fixShowDoctor        = "ze show doctor"
	whyIfaceBackendErr   = "the interface backend returned an error"
)

func init() {
	// Confine `show interface` pipes, shape, columns, and address-fields so
	// sibling subcommands (`scan`, `rate`, `pppoe-client`, `delegated-prefix`)
	// never inherit parent declarations via longest-prefix lookup.
	command.RegisterChildBoundary(cmdShowInterface, nil)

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
		command.PipeFilter{
			Name:        pipeOpErrors,
			Description: "Show interfaces with non-zero error or drop counters",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpCounters,
			Description: "Show interface Rx and Tx counters",
			Argument:    command.ArgNone,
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
		},
	)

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

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface", Handler: handleShowInterface},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-rate", Handler: handleShowInterfaceRateCmd, PluginCommand: iface.RateCommand},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-scan", Handler: handleShowInterfaceScan},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-pppoe-client", Handler: handleShowInterfacePPPoEClient, PluginCommand: iface.PPPoEClientCommand},
		pluginserver.RPCRegistration{WireMethod: "ze-iface:show-interface-delegated-prefix", Handler: handleShowInterfaceDelegatedPrefix, PluginCommand: iface.DelegatedPrefixCommand},
	)
}

// handleShowInterface serves `show interface`, narrowing server-side when
// `| limit name <name>` or `| limit type <type>` is present, projecting views
// for `| summary`, `| status`, `| errors`, and `| counters`, and expanding
// full detail including stats on `| extensive` or `| recursive`. Stray
// positional tokens are refused with pipe guidance.
func handleShowInterface(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	tokens := validated.Tokens()
	if len(tokens) > 0 {
		return refuseShowInterfacePositional(tokens[0]), nil
	}
	ops := validated.PipeOperations()
	names := command.PipeKeyValues(ops, pipeOpLimit, fieldName)
	types := command.PipeKeyValues(ops, pipeOpLimit, limitKeyType)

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

	view, viewErr := selectShowInterfaceView(ops)
	if viewErr != nil {
		return plugin.OperatorErrorResponse(viewErr), nil //nolint:nilerr // operational error in Response
	}

	matched, errResp := loadMatchedInterfaces(names, types)
	if errResp != nil {
		return errResp, nil
	}

	switch view {
	case showIfaceViewSummary:
		return formatShowInterfaceSummary(matched), nil
	case showIfaceViewStatus:
		return formatShowInterfaceStatus(matched), nil
	case showIfaceViewErrors:
		return formatShowInterfaceErrors(matched), nil
	case showIfaceViewCounters:
		return formatShowInterfaceCounters(matched), nil
	case showIfaceViewDefault:
		expanded := command.HasPipeOperation(ops, pipeOpExtensive) || command.HasPipeOperation(ops, pipeOpRecursive)
		return formatShowInterfaceEnvelope(matched, expanded), nil
	default:
		panic("BUG: iface/cmd: unknown show interface view")
	}
}

type showInterfaceView uint8

const (
	showIfaceViewDefault showInterfaceView = iota
	showIfaceViewSummary
	showIfaceViewStatus
	showIfaceViewErrors
	showIfaceViewCounters
)

func selectShowInterfaceView(ops []command.PipeOperation) (showInterfaceView, *opererr.Error) {
	view := showIfaceViewDefault
	count := 0
	if command.HasPipeOperation(ops, pipeOpSummary) {
		view = showIfaceViewSummary
		count++
	}
	if command.HasPipeOperation(ops, pipeOpStatus) {
		view = showIfaceViewStatus
		count++
	}
	if command.HasPipeOperation(ops, pipeOpErrors) {
		view = showIfaceViewErrors
		count++
	}
	if command.HasPipeOperation(ops, pipeOpCounters) {
		view = showIfaceViewCounters
		count++
	}
	if count > 1 {
		return showIfaceViewDefault, opererr.New(
			"show interface: combine at most one view pipe",
			"only one of | summary, | status, | errors, or | counters can shape the answer at a time",
			"show interface | summary",
		)
	}
	return view, nil
}

func refuseShowInterfacePositional(tok string) *plugin.Response {
	switch strings.ToLower(tok) {
	case "brief":
		return plugin.OperatorErrorResponse(opererr.New(
			`show interface: unexpected positional argument "brief"`,
			"brief was retired; use | summary (or | errors, | counters, | limit name <name>, | limit type <type>)",
			"show interface | summary",
		))
	case pipeOpErrors:
		return plugin.OperatorErrorResponse(opererr.New(
			`show interface: unexpected positional argument "errors"`,
			"errors was retired as a subcommand; use | errors (or | summary, | counters, | limit name <name>, | limit type <type>)",
			"show interface | errors",
		))
	case pipeOpCounters:
		return plugin.OperatorErrorResponse(opererr.New(
			`show interface: unexpected positional argument "counters"`,
			"counters was retired as a subcommand; use | counters (or | summary, | errors, | limit name <name>, | limit type <type>)",
			"show interface | counters",
		))
	default:
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface: unexpected positional argument",
			"narrow interfaces with | limit name <name> or | limit type <type>, or select a view with | summary, | errors, or | counters",
			fixShowInterface,
		))
	}
}

func loadMatchedInterfaces(names, types []string) ([]iface.InterfaceInfo, *plugin.Response) {
	if len(names) == 1 {
		info, err := iface.GetInterface(names[0])
		if err != nil {
			return nil, plugin.OperatorErrorResponse(opererr.Wrap(
				err,
				"show interface: could not read interface "+names[0],
				whyIfaceBackendErr,
				cmdShowInterface,
			))
		}
		if len(types) == 1 && !strings.EqualFold(info.Type, types[0]) {
			var tb textbuf.Buffer
			tb.Str("interface ").Quoted(names[0]).Str(" has type ").Quoted(info.Type).Str(", not ").Quoted(types[0])
			return nil, plugin.OperatorErrorResponse(opererr.New(
				tb.String(),
				"the requested name and type limits do not match the same interface",
				"show interface | limit name "+names[0],
			))
		}
		return []iface.InterfaceInfo{*info}, nil
	}

	ifaces, err := iface.ListInterfaces()
	if err != nil {
		return nil, plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"show interface: could not list interfaces",
			whyIfaceBackendErr,
			fixShowDoctor,
		))
	}
	if len(types) == 0 {
		if ifaces == nil {
			return []iface.InterfaceInfo{}, nil
		}
		return ifaces, nil
	}
	return filterInterfacesByType(ifaces, types[0])
}

func filterInterfacesByType(ifaces []iface.InterfaceInfo, wanted string) ([]iface.InterfaceInfo, *plugin.Response) {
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
	if len(filtered) > 0 {
		return filtered, nil
	}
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
	return nil, plugin.OperatorErrorResponse(opererr.New(msg, why, cmdShowInterface))
}

func formatShowInterfaceEnvelope(ifaces []iface.InterfaceInfo, expanded bool) *plugin.Response {
	out := make([]iface.InterfaceInfo, len(ifaces))
	copy(out, ifaces)
	if !expanded {
		for i := range out {
			out[i].Stats = nil
			out[i].CounterGeneration = 0
			out[i].IngressQoSMap = nil
			out[i].EgressQoSMap = nil
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: out,
		},
	}
}

func formatShowInterfaceSummary(ifaces []iface.InterfaceInfo) *plugin.Response {
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		row := map[string]any{
			fieldName:  ifaces[i].Name,
			fieldState: ifaces[i].State,
			fieldMTU:   ifaces[i].MTU,
		}
		if len(ifaces[i].Addresses) > 0 {
			row[fieldAddress] = ifaces[i].Addresses[0].Address + textbuf.StrInt("/", int64(ifaces[i].Addresses[0].PrefixLength))
		}
		rows = append(rows, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: rows,
			fieldCount:      len(rows),
		},
	}
}

func formatShowInterfaceStatus(ifaces []iface.InterfaceInfo) *plugin.Response {
	rows := make([]map[string]any, 0, len(ifaces))
	up := 0
	down := 0
	for i := range ifaces {
		if strings.EqualFold(ifaces[i].State, iface.LinkStateUp) {
			up++
		} else {
			down++
		}
		row := map[string]any{
			fieldName:  ifaces[i].Name,
			fieldState: ifaces[i].State,
			fieldType:  ifaces[i].Type,
			fieldMTU:   ifaces[i].MTU,
		}
		if ifaces[i].Alias != "" {
			row[fieldAlias] = ifaces[i].Alias
		}
		rows = append(rows, row)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: rows,
			"total":         len(rows),
			"up":            up,
			"down":          down,
		},
	}
}

func formatShowInterfaceErrors(ifaces []iface.InterfaceInfo) *plugin.Response {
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
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: rows,
		},
	}
}

func formatShowInterfaceCounters(ifaces []iface.InterfaceInfo) *plugin.Response {
	rows := make([]map[string]any, 0, len(ifaces))
	for i := range ifaces {
		rows = append(rows, interfaceCountersRow(&ifaces[i]))
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldInterfaces: rows,
		},
	}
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

// handleShowInterfaceRateCmd serves `show interface rate`, narrowed through
// `| limit name <name>`. Stray positional tokens are refused with the pipe
// form as the fix.
func handleShowInterfaceRateCmd(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface rate: unexpected positional argument",
			"narrow interface rates through | limit name <name>",
			fixShowInterfaceRate,
		)), nil
	}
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
// and returns a named JSON object envelope (`{"interfaces": [...]}`).
func handleShowInterfaceScan(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show interface scan: unexpected positional argument",
			"show interface scan takes no arguments; narrow output with | where or | match",
			cmdShowInterfaceScan,
		)), nil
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
