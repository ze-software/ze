// Design: docs/architecture/plugin/rib-storage-design.md -- FlowSpec authorization across the process boundary
// Related: rib_flowspec_validation.go -- the FlowSpec lookup this command serves
// Related: rib.go -- runRIBPlugin registers the lookup, subscribes gate-query and announces

package rib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// flowSpecGateCommand is the command a process that does not hold this RIB's
// FlowSpec lookup in memory asks (ribevents.FlowSpecRequest in,
// ribevents.FlowSpecAnswer out): the daemon's forward path and policy reload,
// and bgp-rr, bgp-rs and bgp-adj-rib-in, when either side runs forked. The
// flowspec-gate announcement names it, so no reader names this plugin.
const flowSpecGateCommand = "request bgp rib flowspec-gate"

// gateEmitTimeout bounds one announcement or query emitted to the engine.
const gateEmitTimeout = 5 * time.Second

// flowSpecGateAnswerCommand answers flowSpecGateCommand from the lookup
// runRIBPlugin registered in this process. Its one argument is the compact
// JSON request, bounded by ribevents.EligibilityBatchMax queries.
func (r *RIBManager) flowSpecGateAnswerCommand(_ string, args []string) (string, any, error) {
	if len(args) != 1 {
		return statusError, nil, errors.New(flowSpecGateCommand + " requires one argument: the JSON FlowSpec request")
	}
	if err := r.refuseFlowSpecInstance(args[0]); err != nil {
		return statusError, nil, fmt.Errorf("%s: %w", flowSpecGateCommand, err)
	}
	answer, err := ribevents.AnswerFlowSpecFor(args[0], r.flowSpecEligible, r.flowSpecPresent, r.flowSpecPath, r.flowSpecRoutes, r.flowSpecRedirectRefusedFor, r.sourceProgress)
	if err != nil {
		return statusError, nil, fmt.Errorf("%s: %w", flowSpecGateCommand, err)
	}
	return statusDone, answer, nil
}

// refuseFlowSpecInstance refuses a request that runs in a named network
// instance, and one with a query that names one. Ze runs FlowSpec in the default
// instance alone, so neither has a verdict, and flowSpecPath reads no instance:
// it would answer such a query from the default instance. One such query refuses
// the whole request, with one text whether or not that instance exists.
func (r *RIBManager) refuseFlowSpecInstance(request string) error {
	const why = "Ze runs FlowSpec only in the default network instance, so no other instance has a FlowSpec verdict"
	if r.networkInstance != "" {
		var problem textbuf.Buffer
		problem.Str("the FlowSpec request runs in network instance ").Quoted(r.networkInstance)
		return opererr.New(problem.String(), why,
			"send the request from an endpoint of the default instance: `bus endpoint <name> network-instance default`")
	}
	// A string and not a pointer: a null then keeps the name before it, as it
	// does in the decoder of ribevents.ValidationRoute.
	var input struct {
		Queries []struct {
			Route struct {
				NetworkInstance string `json:"network-instance"`
			} `json:"route"`
		} `json:"queries"`
	}
	if err := json.Unmarshal([]byte(request), &input); err != nil {
		return err
	}
	for i := range input.Queries {
		if normalizeInstanceName(input.Queries[i].Route.NetworkInstance) == "" {
			continue
		}
		var problem textbuf.Buffer
		problem.Str("FlowSpec query ").Int(int64(i)).Str(" names a network instance other than default")
		return opererr.New(problem.String(), why, "remove network-instance from the route of the query")
	}
	return nil
}

// announceFlowSpecGate tells every process that reads the FlowSpec lookup
// which command answers it, through the SDK so it reaches the daemon and every
// forked subscriber alike. It runs once this RIB's subscriptions are live
// (OnStarted) and again on every gate-query.
func (r *RIBManager) announceFlowSpecGate() error {
	payload, err := json.Marshal(ribevents.FlowSpecGateState{Command: flowSpecGateCommand})
	if err != nil {
		wrapped := fmt.Errorf("encode flowspec-gate: %w", err)
		r.gateState.setFlowSpecGateErr(wrapped.Error())
		return wrapped
	}
	if err := r.emitGateEvent(ribevents.EventFlowSpecGate, string(payload)); err != nil {
		r.gateState.setFlowSpecGateErr(err.Error())
		return err
	}
	r.gateState.setFlowSpecGateErr("")
	return nil
}

// askGateOwners emits a gate-query, so the receive store announces its
// validation gate again: this RIB's subscription may have gone live after
// bgp-rpki enabled validation, and a forked RIB that missed it would select
// every path.
func (r *RIBManager) askGateOwners() error {
	if err := r.emitGateEvent(ribevents.EventGateQuery, "{}"); err != nil {
		r.gateState.setGateQueryErr(err.Error())
		return err
	}
	r.gateState.setGateQueryErr("")
	return nil
}

func (r *RIBManager) emitGateEvent(event, payload string) error {
	// refuse-by-default: guards announceFlowSpecGate -- a nil plugin is a test manager with no engine, and no other process exists to tell
	if r.plugin == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), gateEmitTimeout)
	defer cancel()
	if _, err := r.plugin.EmitEventInInstance(ctx, r.networkInstance, ribevents.Namespace, event, "", "", payload); err != nil {
		return fmt.Errorf("emit %s: %w", event, err)
	}
	return nil
}
