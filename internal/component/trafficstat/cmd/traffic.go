// Design: docs/architecture/traffic/traffic-usage-monitor.md -- show/monitor traffic CLI handlers

package cmd

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/trafficstat"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/portname"
	"github.com/ze-software/ze/internal/core/stats"
	"github.com/ze-software/ze/internal/core/textbuf"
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
		KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
	})
	// One word after either command is the interface (`show traffic stat eth0`
	// runs as `show traffic stat | limit name eth0`). The `name <interface>`
	// spelling the handlers once answered stays a declared retired spelling, so
	// `name` is never taken as an interface name.
	command.RegisterDefaultSelector(trafficStatCommands, command.SelectByKey(limitKeyName))
	command.RegisterRetiredSpellings([]string{cmdShowTrafficStat}, retiredNameSpellings(cmdShowTrafficStat, fixShowTrafficStatLimit)...)
	command.RegisterRetiredSpellings([]string{cmdMonitorTrafficStat}, retiredNameSpellings(cmdMonitorTrafficStat, fixMonitorTrafficStatLimit)...)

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

// retiredNameSpellings is the `name <interface>` spelling cmdPath answered
// before `| limit name`, declared for the dispatcher: `name` alone gets the
// pipe form as usage text, and `name <interface>` gets it filled with the
// interface the name kind accepted.
func retiredNameSpellings(cmdPath, fix string) []command.RetiredSpelling {
	why := cmdPath + " narrows traffic statistics by interface through the limit pipe operation"
	return []command.RetiredSpelling{
		{Pattern: limitKeyName, Why: why, Replacement: fix},
		{Pattern: limitKeyName + " <interface>", Why: why, Replacement: fix},
	}
}

// parseTrafficStatFilter answers the interface `| limit name` names, or "".
// A word typed after the command reaches it already rewritten into that pipe
// by the dispatcher, which judged the value by the name kind.
func parseTrafficStatFilter(cmdPath, fix string, ops []command.PipeOperation) (string, *opererr.Error) {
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
	filterName, opErr := parseTrafficStatFilter(cmdPath, fix, validated.PipeOperations())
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
	if refusal := unknownInterfaceRefusal(cmdPath, snap, filterName); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   snapshotToMap(snap, filterName),
	}, nil
}

func streamTraffic(ctx context.Context, _ *pluginserver.Server, w io.Writer, _ string, args command.ValidatedArgs) error {
	filterName, opErr := parseTrafficStatFilter(cmdMonitorTrafficStat, fixMonitorTrafficStatLimit, args.PipeOperations())
	if opErr != nil {
		return opErr
	}
	// The name is judged against the first sampled snapshot: before it, the
	// service holds no interface and cannot tell a mistyped name from one
	// not sampled yet.
	judged := filterName == ""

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
			if !judged {
				if refusal := unknownInterfaceRefusal(cmdMonitorTrafficStat, snap, filterName); refusal != nil {
					return refusal
				}
				judged = snapshotHoldsInterfaces(snap)
			}
			if err := enc.Encode(snapshotToMap(snap, filterName)); err != nil {
				return err
			}
		}
	}
}

// snapshotHoldsInterfaces reports whether snap carries an interface list a
// name can be judged against. A snapshot that holds collector data
// (non-degraded) does, even an empty one. A degraded snapshot does only when
// the rate sampler filled its interface rates: before the first tick, or with
// no rate source, it holds none, and its answer says degraded, so the empty
// list it carries is never read as absence.
func snapshotHoldsInterfaces(snap *trafficstat.Snapshot) bool {
	if snap.Degraded {
		return len(snap.Interfaces) > 0
	}
	return true
}

// unknownInterfaceRefusal refuses `| limit name <name>` for an interface the
// sampled snapshot does not hold, listing the interfaces it holds, so a
// mistyped name is never answered with an empty interface list. A degraded
// snapshot that carries interface rates (no traffic collector configured) is
// judged too: its interface list is the rate sampler's, not the collector's.
func unknownInterfaceRefusal(cmdPath string, snap *trafficstat.Snapshot, name string) *opererr.Error {
	// refuse-by-default: guards serveTrafficStat -- no name asked, nothing to judge.
	if name == "" {
		return nil
	}
	// refuse-by-default: guards serveTrafficStat -- a snapshot with no interface list cannot tell a mistyped name from one not sampled yet.
	if !snapshotHoldsInterfaces(snap) {
		return nil
	}
	held := make([]string, 0, len(snap.Interfaces))
	for _, ie := range snap.Interfaces {
		if ie.Name == name {
			return nil
		}
		held = append(held, ie.Name)
	}
	slices.Sort(held)
	var problem, why textbuf.Buffer
	problem.Str(cmdPath).Str(": no interface ").Quoted(name).Str(" in the traffic statistics")
	if len(held) == 0 {
		why.Str("the traffic statistics hold no interface")
	} else {
		why.Str("the traffic statistics hold the interfaces ").Str(textbuf.Join(held, ", "))
	}
	return opererr.New(problem.String(), why.String(), cmdPath)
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
