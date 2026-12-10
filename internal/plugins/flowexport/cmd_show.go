// Design: docs/architecture/api/commands.md — show flow export handler.
// Owned by the flow-export component so that removing it removes the
// `show flow export` command, its schema, and this handler together. See
// ai/rules/plugins.md.

package flowexport

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	protocolKey            = "protocol"
	cmdShowFlowExport      = "show flow export"
	cmdShowFlowRecent      = "show flow recent"
	pipeOpLimit            = "limit"
	limitKeyName           = "name"
	limitKeyDst            = "dst"
	fieldCollectors        = "collectors"
	fieldFlows             = "flows"
	fieldAddress           = "address"
	fieldSrcAddr           = "src-addr"
	fieldDstAddr           = "dst-addr"
	fixShowFlowExportLimit = "show flow export | limit name <name>"
	fixShowFlowRecentLimit = "show flow recent | limit dst <cidr>"
)

func init() {
	command.RegisterShape([]string{cmdShowFlowExport}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowFlowExport},
		command.ColumnOrder{
			limitKeyName, protocolKey, fieldAddress, "port",
			"datagrams-sent", "bytes-sent", "errors", "sequence", "last-export-time",
		},
	)
	command.RegisterAddressFields([]string{cmdShowFlowExport}, fieldAddress)
	command.RegisterPipeFilters([]string{cmdShowFlowExport}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow flow-export collectors by collector name",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
	})

	command.RegisterShape([]string{cmdShowFlowRecent}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowFlowRecent},
		command.ColumnOrder{
			fieldSrcAddr, fieldDstAddr, protocolKey, "src-port", "dst-port",
			"packets", "bytes", "tcp-state", "src-as", "dst-as", "first-ms", "last-ms",
		},
	)
	command.RegisterAddressFields([]string{cmdShowFlowRecent}, fieldSrcAddr, fieldDstAddr)
	command.RegisterPipeFilters([]string{cmdShowFlowRecent}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow recent flows by destination prefix or address",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyDst},
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-flowexport:show-flow-export",
			Handler:    handleShowFlowExport,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-flowexport:show-flow-recent",
			Handler:    handleShowFlowRecent,
		},
	)
}

func handleShowFlowExport(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if args := validated.Tokens(); len(args) > 0 {
		if strings.EqualFold(args[0], limitKeyName) {
			return plugin.OperatorErrorResponse(opererr.New(
				"show flow export name <name> is retired",
				"narrow flow-export collectors through the limit pipe operation",
				fixShowFlowExportLimit,
			)), nil
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"show flow export: unexpected positional argument",
			"show flow export takes no positional arguments; narrow by collector name with | limit name <name>",
			fixShowFlowExportLimit,
		)), nil
	}

	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show flow export: multiple limit name filters are not supported",
			"specify one collector name with | limit name <name>",
			fixShowFlowExportLimit,
		)), nil
	}

	exp := getExporter()
	if exp == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{"status": "not-configured"},
		}, nil
	}

	collectors := exp.status()
	if len(names) == 1 {
		name := names[0]
		for _, c := range collectors {
			if n, ok := c[limitKeyName].(string); ok && n == name {
				return &plugin.Response{
					Status: plugin.StatusDone,
					Data:   plugin.Map{fieldCollectors: []plugin.Map{plugin.Map(c)}},
				}, nil
			}
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"collector not found: "+name,
			"no configured flow-export collector matches that name",
			cmdShowFlowExport,
		)), nil
	}

	result := make([]plugin.Map, 0, len(collectors))
	for _, c := range collectors {
		result = append(result, plugin.Map(c))
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldCollectors: result},
	}, nil
}

// handleShowFlowRecent returns recent conntrack flow records from the bounded
// recent-flow ring wrapped in a named `{"flows": [...]}` envelope. Without a
// pipe it returns every ring record (oldest to newest, up to the configured
// ring capacity); `| limit dst <prefix>` filters to flows whose destination is
// inside that prefix -- the shape the DDoS characterizer uses to inspect flows
// to a victim. Reports not-configured when no exporter is active. The ring is
// fed only while conntrack export is enabled.
//
// The filter is by destination prefix, not interface: conntrack is host-global
// and carries no ingress interface, so a `name <iface>` filter is not derivable
// from the data (see spec Deviations).
func handleShowFlowRecent(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if args := validated.Tokens(); len(args) > 0 {
		if strings.EqualFold(args[0], limitKeyDst) {
			return plugin.OperatorErrorResponse(opererr.New(
				"show flow recent dst <prefix> is retired",
				"narrow recent flows by destination prefix through the limit pipe operation",
				fixShowFlowRecentLimit,
			)), nil
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"show flow recent: unexpected positional argument",
			"show flow recent takes no positional arguments; narrow by destination prefix with | limit dst <cidr>",
			fixShowFlowRecentLimit,
		)), nil
	}

	dsts := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyDst)
	if len(dsts) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show flow recent: multiple limit dst filters are not supported",
			"specify one destination prefix or address with | limit dst <cidr>",
			fixShowFlowRecentLimit,
		)), nil
	}

	var dst netip.Prefix
	if len(dsts) == 1 {
		p, ok := parseDstPrefix(dsts[0])
		if !ok {
			return plugin.OperatorErrorResponse(opererr.New(
				"invalid dst prefix: "+dsts[0],
				"provide an IPv4 or IPv6 CIDR prefix or bare IP address",
				fixShowFlowRecentLimit,
			)), nil
		}
		dst = p
	}

	exp := getExporter()
	if exp == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{"status": "not-configured"},
		}, nil
	}

	flows := exp.recentFlows(dst)
	result := make([]plugin.Map, 0, len(flows))
	for i := range flows {
		result = append(result, renderFlow(flows[i]))
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldFlows: result},
	}, nil
}

// parseDstPrefix accepts either a CIDR ("203.0.113.0/24") or a bare address
// ("203.0.113.42", treated as a host /32 or /128).
func parseDstPrefix(s string) (netip.Prefix, bool) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	return netip.Prefix{}, false
}

// renderFlow converts one ConntrackFlow into a structured map. Field names are
// the parse contract consumed by the DDoS characterizer (detect/characterize.go).
func renderFlow(f ConntrackFlow) plugin.Map {
	m := plugin.Map{
		fieldSrcAddr: f.SrcAddr.String(),
		fieldDstAddr: f.DstAddr.String(),
		"src-port":   int(f.SrcPort),
		"dst-port":   int(f.DstPort),
		protocolKey:  int(f.Protocol),
		"bytes":      f.Bytes,
		"packets":    f.Packets,
		"tcp-state":  int(f.TCPState),
		"first-ms":   f.FirstMs,
		"last-ms":    f.LastMs,
	}
	if f.SrcAS != 0 {
		m["src-as"] = f.SrcAS
	}
	if f.DstAS != 0 {
		m["dst-as"] = f.DstAS
	}
	return m
}
