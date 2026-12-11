// Design: docs/architecture/traffic/traffic-analysis-layers.md -- show traffic feature CLI handler
//
// The show traffic feature view is trafficfeature's Spec-1 consumer: it surfaces
// the neutral per-source feature signals for operators, and satisfies wiring
// completeness before the anomaly detector (Spec 2) becomes a second consumer.

package cmd

import (
	"math"
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/trafficfeature"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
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
		KeyKinds:    map[string]string{limitKeyName: command.ValueKindName},
	})
	// One word after the command is the source address (`show traffic feature
	// 203.0.113.1` runs as `| limit name 203.0.113.1`). The `name <address>`
	// spelling the handler once answered stays a declared retired spelling, so
	// `name` is never taken as an address.
	command.RegisterDefaultSelector([]string{cmdShowTrafficFeature}, command.SelectByKey(limitKeyName))
	retiredWhy := cmdShowTrafficFeature + " narrows traffic feature signals by source address through the limit pipe operation"
	command.RegisterRetiredSpellings([]string{cmdShowTrafficFeature},
		command.RetiredSpelling{Pattern: limitKeyName, Why: retiredWhy, Replacement: fixShowTrafficFeatureLimit},
		command.RetiredSpelling{Pattern: limitKeyName + " <address>", Why: retiredWhy, Replacement: fixShowTrafficFeatureLimit},
	)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-trafficfeature:show-traffic-feature",
			Handler:    handleShowTrafficFeature,
		},
	)
}

// handleShowTrafficFeature answers every source's feature signals, or the one
// source `| limit name <address>` names. A word typed after the command
// reaches it already rewritten into that pipe by the dispatcher, which judged
// the value by the name kind.
func handleShowTrafficFeature(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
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
	if refusal := unknownSourceRefusal(snap, filter); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   snapshotToMap(snap, filter),
	}, nil
}

// heldSourcesListed bounds the source addresses a refusal lists: the snapshot
// can hold thousands, and the operator needs a sample, not the table.
const heldSourcesListed = 16

// unknownSourceRefusal refuses `| limit name <address>` for a source the
// snapshot does not hold, listing up to heldSourcesListed of the sources it
// holds, so a mistyped address is never answered with no rows. A degraded
// snapshot (no sample taken yet) holds no source and judges nothing: its
// answer says degraded, so its empty list is not read as absence.
func unknownSourceRefusal(snap *trafficfeature.Snapshot, address string) *opererr.Error {
	// refuse-by-default: guards handleShowTrafficFeature -- no address asked, nothing to judge.
	if address == "" {
		return nil
	}
	// refuse-by-default: guards handleShowTrafficFeature -- a degraded snapshot holds no sample to judge against.
	if snap.Degraded {
		return nil
	}
	held := make([]string, 0, len(snap.Sources))
	for _, fe := range snap.Sources {
		source := fe.Addr.String()
		if source == address {
			return nil
		}
		held = append(held, source)
	}
	slices.Sort(held)
	var problem, why textbuf.Buffer
	problem.Str(cmdShowTrafficFeature).Str(": no source ").Quoted(address).Str(" in the traffic feature signals")
	switch {
	case len(held) == 0:
		why.Str("the traffic feature signals hold no source")
	case len(held) > heldSourcesListed:
		why.Str("the traffic feature signals hold ").Int(int64(len(held))).Str(" sources, among them ").
			Str(textbuf.Join(held[:heldSourcesListed], ", "))
	default:
		why.Str("the traffic feature signals hold the sources ").Str(textbuf.Join(held, ", "))
	}
	return opererr.New(problem.String(), why.String(), cmdShowTrafficFeature)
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
