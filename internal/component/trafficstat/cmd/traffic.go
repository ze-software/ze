// Design: docs/architecture/traffic/traffic-usage-monitor.md -- show/monitor traffic CLI handlers

package cmd

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/trafficstat"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/portname"
	"github.com/ze-software/ze/internal/core/stats"
)

const (
	cmdShowTrafficStat         = "show traffic stat"
	cmdMonitorTrafficStat      = "monitor traffic stat"
	pipeOpLimit                = "limit"
	limitKeyName               = "name"
	fixShowTrafficStatLimit    = "show traffic stat | limit name <interface>"
	fixMonitorTrafficStatLimit = "monitor traffic stat | limit name <interface>"
)

func init() {
	trafficStatCommands := []string{cmdShowTrafficStat, cmdMonitorTrafficStat}
	command.RegisterShape(trafficStatCommands, command.ShapeDoc)
	command.RegisterAddressFields(trafficStatCommands)
	command.RegisterPipeFilters(trafficStatCommands, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow traffic statistics to one interface",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
	})

	pluginserver.RegisterStreamingHandler(cmdMonitorTrafficStat, pluginserver.OneShotSample, streamTraffic)
	pluginserver.RegisterMonitorProvider(pluginserver.MonitorProvider{
		Prefix:   cmdMonitorTrafficStat,
		CreateFn: createTrafficMonitorSession,
	})
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-trafficstat:show-traffic-stat",
			Handler:    handleShowTraffic,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-trafficstat:monitor-traffic-stat",
			Handler:    handleMonitorTraffic,
		},
	)
}

func parseTrafficStatFilter(cmdPath, fix string, tokens []string, ops []command.PipeOperation) (string, *opererr.Error) {
	if len(tokens) > 0 {
		if strings.EqualFold(tokens[0], limitKeyName) {
			return "", opererr.New(
				cmdPath+" name <interface> is retired",
				"narrow traffic statistics by interface through the limit pipe operation",
				fix,
			)
		}
		return "", opererr.New(
			cmdPath+": unexpected positional argument",
			cmdPath+" takes no positional arguments; narrow by interface with | limit name <interface>",
			fix,
		)
	}
	names := command.PipeKeyValues(ops, pipeOpLimit, limitKeyName)
	if len(names) > 1 {
		return "", opererr.New(
			cmdPath+": multiple limit name filters are not supported",
			"specify one interface name with | limit name <interface>",
			fix,
		)
	}
	if len(names) == 1 {
		return names[0], nil
	}
	return "", nil
}

func handleShowTraffic(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return serveTrafficStat(cmdShowTrafficStat, fixShowTrafficStatLimit, validated)
}

// handleMonitorTraffic is the one-shot answer of the streaming command
// (pluginserver.OneShotSample): one snapshot of the counters the stream
// prints, from the same service, so a one-shot surface gets the traffic
// rather than an echo of the request.
func handleMonitorTraffic(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return serveTrafficStat(cmdMonitorTrafficStat, fixMonitorTrafficStatLimit, validated)
}

func serveTrafficStat(cmdPath, fix string, validated command.ValidatedArgs) (*plugin.Response, error) {
	filterName, opErr := parseTrafficStatFilter(cmdPath, fix, validated.Tokens(), validated.PipeOperations())
	if opErr != nil {
		return plugin.OperatorErrorResponse(opErr), nil
	}

	svc := trafficstat.EnsureGlobal()
	if svc == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "trafficstat service not available"}, nil
	}

	id := svc.Attach()
	defer svc.Detach(id)

	snap := svc.Snapshot()

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   snapshotToMap(snap, filterName),
	}, nil
}

func streamTraffic(ctx context.Context, _ *pluginserver.Server, w io.Writer, _ string, args command.ValidatedArgs) error {
	filterName, opErr := parseTrafficStatFilter(cmdMonitorTrafficStat, fixMonitorTrafficStatLimit, args.Tokens(), args.PipeOperations())
	if opErr != nil {
		return opErr
	}

	svc := trafficstat.EnsureGlobal()
	if svc == nil {
		return nil
	}

	id := svc.Attach()
	defer svc.Detach(id)

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			snap := svc.Snapshot()
			if snap == nil {
				continue
			}
			if err := enc.Encode(snapshotToMap(snap, filterName)); err != nil {
				return err
			}
		}
	}
}

// Keys in the plugin.Map payload snapshotToMap builds. They spell the json
// tags of the view structs in render.go, which render the same snapshot.
const (
	fieldBps  = "bps"
	fieldName = "name"
)

func snapshotToMap(snap *trafficstat.Snapshot, filterName string) plugin.Map {
	m := plugin.Map{
		"at":       snap.At.Format(time.RFC3339),
		"severity": displaySeverity(snap.History),
		"degraded": snap.Degraded,
	}

	ifaces := make([]plugin.Map, 0, len(snap.Interfaces))
	for _, ie := range snap.Interfaces {
		if filterName != "" && ie.Name != filterName {
			continue
		}
		ifaces = append(ifaces, plugin.Map{
			fieldName: ie.Name,
			"rx-bps":  ie.RxBps,
			"tx-bps":  ie.TxBps,
			"rx-pps":  ie.RxPps,
			"tx-pps":  ie.TxPps,
		})
	}
	m["interfaces"] = ifaces

	talkers := make([]plugin.Map, 0, len(snap.TopSourceIPs))
	for _, te := range snap.TopSourceIPs {
		talkers = append(talkers, plugin.Map{
			"address": te.Addr.String(),
			fieldBps:  te.Bps,
		})
	}
	m["top-source-ips"] = talkers

	ports := make([]plugin.Map, 0, len(snap.TopPorts))
	for _, pe := range snap.TopPorts {
		info := portname.Lookup(pe.Port, pe.Proto)
		entry := plugin.Map{
			"port":    pe.Port,
			"service": info.Name,
			"proto":   pe.Proto,
			fieldBps:  pe.Bps,
		}
		if info.Amplification != "" {
			entry["amplification"] = info.Amplification
		}
		ports = append(ports, entry)
	}
	m["top-ports"] = ports

	dests := make([]plugin.Map, 0, len(snap.TopDestIPs))
	for _, te := range snap.TopDestIPs {
		dests = append(dests, plugin.Map{
			"address": te.Addr.String(),
			fieldBps:  te.Bps,
		})
	}
	m["top-dest-ips"] = dests

	protos := make([]plugin.Map, 0, len(snap.Protocols))
	for _, pm := range snap.Protocols {
		protos = append(protos, plugin.Map{
			"proto":   pm.Proto,
			fieldName: pm.Name,
			fieldBps:  pm.Bps,
			"percent": pm.Pct,
		})
	}
	m["protocol-mix"] = protos

	m["history"] = snap.History

	return m
}

// displaySeverity computes a display-only severity from the neutral Snapshot
// History facts. The trafficstat layer holds no verdict (that moved out of the
// aggregator); the monitor view reproduces the historical ">2x recent-average
// caution / >5x danger" thresholds so operators see no change. History's last
// element is the current total rate; its mean is the rolling average.
func displaySeverity(history []float64) string {
	sev := "normal"
	if len(history) < 5 {
		return sev
	}
	avg := stats.Mean(history)
	if avg <= 0 {
		return sev
	}
	switch ratio := history[len(history)-1] / avg; {
	case ratio > 5:
		sev = "danger"
	case ratio > 2:
		sev = "caution"
	}
	return sev
}
