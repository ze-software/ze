// Design: docs/architecture/traffic/traffic-usage.md -- show traffic-usage command handler.
// Owned by the traffic-usage plugin so removing it removes the command, its
// schema (yang/ze-traffic-usage-cmd.yang), and this handler together. See
// ai/rules/plugins.md.

package trafficusage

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
	cmdShowTrafficUsage      = "show traffic usage"
	pipeOpLimit              = "limit"
	limitKeyName             = "name"
	fieldInterfaces          = "interfaces"
	fixShowTrafficUsageLimit = "show traffic usage | limit name <interface>"
)

func init() {
	command.RegisterShape([]string{cmdShowTrafficUsage}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowTrafficUsage},
		command.ColumnOrder{
			keyInterface, "ingress-ports", "egress-ports", "ingress-ips", "egress-ips", "map-entries",
		},
	)
	command.RegisterAddressFields([]string{cmdShowTrafficUsage})
	command.RegisterPipeFilters([]string{cmdShowTrafficUsage}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow traffic usage to one monitored interface",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
		KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
	})
	// One word after the command is the interface (`show traffic usage eth0`
	// runs as `| limit name eth0`). The `name <interface>` spelling the handler
	// once answered stays a declared retired spelling, so `name` is never taken
	// as an interface name.
	command.RegisterDefaultSelector([]string{cmdShowTrafficUsage}, command.SelectByKey(limitKeyName))
	retiredWhy := cmdShowTrafficUsage + " narrows traffic usage by interface through the limit pipe operation"
	command.RegisterRetiredSpellings([]string{cmdShowTrafficUsage},
		command.RetiredSpelling{Pattern: limitKeyName, Why: retiredWhy, Replacement: fixShowTrafficUsageLimit},
		command.RetiredSpelling{Pattern: limitKeyName + " <interface>", Why: retiredWhy, Replacement: fixShowTrafficUsageLimit},
	)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-trafficusage:show-traffic-usage",
			Handler:    handleShowTrafficUsage,
		},
	)
}

// handleShowTrafficUsage renders the current per-interface byte counters.
// Without a pipe it lists every monitored interface wrapped in a named
// `{"interfaces": [...]}` envelope; `| limit name <interface>` filters to one,
// and a word typed after the command reaches it already rewritten into that
// pipe by the dispatcher, which judged the value by the name kind. Reports
// not-configured when the plugin is idle.
func handleShowTrafficUsage(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show traffic usage: multiple limit name filters are not supported",
			"specify one interface name with | limit name <interface>",
			fixShowTrafficUsageLimit,
		)), nil
	}

	mon := getMonitor()
	if mon == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{"status": "not-configured"},
		}, nil
	}

	snapshot := mon.Snapshot()
	if len(names) == 1 {
		name := names[0]
		monitored := make([]string, 0, len(snapshot))
		for i := range snapshot {
			if snapshot[i].ifname == name {
				return &plugin.Response{Status: plugin.StatusDone, Data: renderInterface(snapshot[i])}, nil
			}
			monitored = append(monitored, snapshot[i].ifname)
		}
		slices.Sort(monitored)
		var why textbuf.Buffer
		if len(monitored) == 0 {
			why.Str("traffic usage monitors no interface")
		} else {
			why.Str("traffic usage monitors the interfaces ").Str(textbuf.Join(monitored, ", "))
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"interface not monitored: "+name,
			why.String(),
			cmdShowTrafficUsage,
		)), nil
	}

	result := make([]plugin.Map, 0, len(snapshot))
	for i := range snapshot {
		result = append(result, renderInterface(snapshot[i]))
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldInterfaces: result},
	}, nil
}

// renderInterface converts one interface's counters into a structured map.
// Per-IP sections are present only when track-ip populated them.
func renderInterface(c counts) plugin.Map {
	m := plugin.Map{
		keyInterface:    c.ifname,
		"ingress-ports": renderPorts(c.ingressPort),
		"egress-ports":  renderPorts(c.egressPort),
	}
	if len(c.ingressIP) > 0 {
		m["ingress-ips"] = renderIPs(c.ingressIP)
	}
	if len(c.egressIP) > 0 {
		m["egress-ips"] = renderIPs(c.egressIP)
	}
	if len(c.mapEntries) > 0 {
		entries := make(plugin.Map, len(c.mapEntries))
		for name, n := range c.mapEntries {
			entries[name] = n
		}
		m["map-entries"] = entries
	}
	return m
}

func renderPorts(byKey map[portProto]uint64) plugin.Slice[plugin.Map] {
	out := make(plugin.Slice[plugin.Map], 0, len(byKey))
	for k, v := range byKey {
		out = append(out, plugin.Map{
			"port":      int(k.port),
			keyProtocol: protoName(k.proto),
			"bytes":     v,
		})
	}
	return out
}

func renderIPs(byKey map[netip.Addr]uint64) plugin.Slice[plugin.Map] {
	out := make(plugin.Slice[plugin.Map], 0, len(byKey))
	for k, v := range byKey {
		out = append(out, plugin.Map{
			"ip":    k.String(),
			"bytes": v,
		})
	}
	return out
}
