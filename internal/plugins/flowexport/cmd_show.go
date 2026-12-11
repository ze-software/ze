// Design: docs/architecture/api/commands.md — show flow export handler.
// Owned by the flow-export component so that removing it removes the
// `show flow export` command, its schema, and this handler together. See
// ai/rules/plugins.md.

package flowexport

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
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

	whyFlowExportNameRetired = "show flow export name was retired: narrow flow-export collectors through the limit pipe operation"
	whyFlowRecentDstRetired  = "show flow recent dst was retired: narrow recent flows by destination prefix through the limit pipe operation"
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
		KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
	})
	// One word after the command is a collector name, and the retired
	// `name <name>` spelling keeps its hint: the dispatcher judges both
	// (docs/architecture/api/commands.md, "Per-command declarations").
	command.RegisterDefaultSelector([]string{cmdShowFlowExport}, command.SelectByKey(limitKeyName))
	command.RegisterRetiredSpellings([]string{cmdShowFlowExport},
		command.RetiredSpelling{Pattern: limitKeyName, Why: whyFlowExportNameRetired, Replacement: fixShowFlowExportLimit},
		command.RetiredSpelling{Pattern: "name <name>", Why: whyFlowExportNameRetired, Replacement: fixShowFlowExportLimit},
	)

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
		KeyKinds:    map[string]string{limitKeyDst: command.ValueKindPrefixOrAddress},
	})
	command.RegisterDefaultSelector([]string{cmdShowFlowRecent}, command.SelectByKey(limitKeyDst))
	command.RegisterRetiredSpellings([]string{cmdShowFlowRecent},
		command.RetiredSpelling{Pattern: limitKeyDst, Why: whyFlowRecentDstRetired, Replacement: fixShowFlowRecentLimit},
		command.RetiredSpelling{Pattern: "dst <dst>", Why: whyFlowRecentDstRetired, Replacement: "show flow recent | limit dst <dst>"},
		command.RetiredSpelling{Pattern: "dst *", Why: whyFlowRecentDstRetired, Replacement: fixShowFlowRecentLimit},
	)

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

// handleShowFlowExport serves `show flow export`, narrowed to one collector by
// `| limit name <name>`. The dispatcher judges every word typed after the
// command (command.CanonicalLine): one word is the collector name, and the
// retired `name <name>` spelling is refused there, so no positional word
// reaches this handler.
func handleShowFlowExport(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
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
		return plugin.OperatorErrorResponse(unknownCollector(name, collectors)), nil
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
//
// The dispatcher judges the `dst` value by its kind (prefix-or-address) before
// this handler runs, and one word typed after the command is that value, so
// this handler only converts the accepted value into the prefix it filters on.
func handleShowFlowRecent(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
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
		// refuse-by-default: guards recentFlows -- a zero prefix there means no filter, so a value the kind accepted and this conversion cannot read must never fall through as every flow.
		if !ok {
			return plugin.OperatorErrorResponse(dstKindDisagrees(dsts[0])), nil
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

// unknownCollector refuses a collector name no configured collector carries,
// listing the names the collectors do carry, so an unknown name never answers
// as an empty table.
func unknownCollector(name string, collectors []map[string]any) *opererr.Error {
	held := make([]string, 0, len(collectors))
	for _, c := range collectors {
		if n, ok := c[limitKeyName].(string); ok {
			held = append(held, n)
		}
	}
	slices.Sort(held)
	var problem, why textbuf.Buffer
	problem.Str("no flow-export collector is named ").Quoted(name)
	if len(held) == 0 {
		why.Str("no flow-export collector is configured")
	} else {
		why.Str("the configured flow-export collectors are ").Join(held, ", ")
	}
	return opererr.New(problem.String(), why.String(), cmdShowFlowExport)
}

// dstKindDisagrees answers a `| limit dst` value the dispatcher's
// prefix-or-address kind accepted and parseDstPrefix cannot read: the kind
// and this handler disagree, a Ze defect rather than an operator error, so it
// is answered as one and never as every flow.
func dstKindDisagrees(value string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("show flow recent cannot read the accepted | limit dst value ").Quoted(value)
	return opererr.New(problem.String(),
		"The dispatcher accepts this value as a prefix or an address, and this handler reads it as neither, so the command and its declaration disagree.",
		`show command help "show flow recent"`)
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
