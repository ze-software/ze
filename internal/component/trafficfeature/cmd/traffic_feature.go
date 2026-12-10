// Design: docs/architecture/traffic/traffic-analysis-layers.md -- show traffic feature CLI handler
//
// The show traffic feature view is trafficfeature's Spec-1 consumer: it surfaces
// the neutral per-source feature signals for operators, and satisfies wiring
// completeness before the anomaly detector (Spec 2) becomes a second consumer.

package cmd

import (
	"math"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/trafficfeature"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	cmdShowTrafficFeature      = "show traffic feature"
	pipeOpLimit                = "limit"
	limitKeyName               = "name"
	fieldAddress               = "address"
	fixShowTrafficFeatureLimit = "show traffic feature | limit name <address>"
)

func init() {
	command.RegisterShape([]string{cmdShowTrafficFeature}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowTrafficFeature},
		command.ColumnOrder{
			fieldAddress, "fan-out", "out-in-ratio", "port-entropy",
			"new-peer", "rare-port", "beaconing",
		},
	)
	command.RegisterAddressFields([]string{cmdShowTrafficFeature}, fieldAddress)
	command.RegisterPipeFilters([]string{cmdShowTrafficFeature}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow traffic feature signals to one source address",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyName},
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-trafficfeature:show-traffic-feature",
			Handler:    handleShowTrafficFeature,
		},
	)
}

func handleShowTrafficFeature(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if args := validated.Tokens(); len(args) > 0 {
		if strings.EqualFold(args[0], limitKeyName) {
			return plugin.OperatorErrorResponse(opererr.New(
				"show traffic feature name <address> is retired",
				"narrow traffic feature signals through the limit pipe operation",
				fixShowTrafficFeatureLimit,
			)), nil
		}
		return plugin.OperatorErrorResponse(opererr.New(
			"show traffic feature: unexpected positional argument",
			"show traffic feature takes no positional arguments; narrow by source address with | limit name <address>",
			fixShowTrafficFeatureLimit,
		)), nil
	}

	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyName)
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show traffic feature: multiple limit name filters are not supported",
			"specify one source address with | limit name <address>",
			fixShowTrafficFeatureLimit,
		)), nil
	}
	var filter string
	if len(names) == 1 {
		filter = names[0]
	}

	svc := trafficfeature.EnsureGlobal()
	if svc == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "trafficfeature service not available"}, nil
	}

	id := svc.Attach()
	defer svc.Detach(id)

	snap := svc.Snapshot()

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   snapshotToMap(snap, filter),
	}, nil
}

func snapshotToMap(snap *trafficfeature.Snapshot, filter string) plugin.Map {
	sources := make([]plugin.Map, 0, len(snap.Sources))
	for _, fe := range snap.Sources {
		if filter != "" && fe.Addr.String() != filter {
			continue
		}
		entry := plugin.Map{
			fieldAddress:   fe.Addr.String(),
			"fan-out":      fe.FanOut,
			"port-entropy": fe.PortEntropy,
			"new-peer":     fe.NewPeer,
			"rare-port":    fe.RarePort,
			"beaconing":    fe.Beaconing,
		}
		// A ratio of +Inf (no inbound bytes) is not valid JSON; surface it as a
		// string sentinel so the exfil signal is still visible.
		if math.IsInf(fe.OutInRatio, 1) {
			entry["out-in-ratio"] = "inf"
		} else {
			entry["out-in-ratio"] = fe.OutInRatio
		}
		sources = append(sources, entry)
	}
	return plugin.Map{
		"degraded":       snap.Degraded,
		"top-source-ips": sources,
	}
}
