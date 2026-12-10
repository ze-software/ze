// Design: docs/architecture/traffic/traffic-usage.md -- show traffic-usage command handler.
// Owned by the traffic-usage plugin so removing it removes the command, its
// schema (yang/ze-traffic-usage-cmd.yang), and this handler together. See
// ai/rules/plugins.md.

package trafficusage

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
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
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-trafficusage:show-traffic-usage",
			Handler:    handleShowTrafficUsage,
		},
	)
}

// handleShowTrafficUsage renders the current per-interface byte counters.
// Without a pipe it lists every monitored interface wrapped in a named
// `{"interfaces": [...]}` envelope; `| limit name <interface>` filters to one.
// Reports not-configured when the plugin is idle.
func handleShowTrafficUsage(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if args := validated.Tokens(); len(args) > 0 {
		if strings.EqualFold(args[0], limitKeyName) {
			return plugin.OperatorErrorResponse(opererr.New(
				"show traffic usage name <interface> is retired",
				"narrow traffic usage by interface through the limit pipe operation",
				fixShowTrafficUsageLimit,
			)), nil
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"show traffic usage: unexpected positional argument",
			"show traffic usage takes no positional arguments; narrow by interface with | limit name <interface>",
			fixShowTrafficUsageLimit,
		)), nil
	}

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
		for i := range snapshot {
			if snapshot[i].ifname == name {
				return &plugin.Response{Status: plugin.StatusDone, Data: renderInterface(snapshot[i])}, nil
			}
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"interface not monitored: "+name,
			"that interface is not configured under traffic usage",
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
