// Design: docs/architecture/plugin/rib-storage-design.md -- FlowSpec authorization across the process boundary
// Related: rib_eligibility.go -- the validation gate this store announces
// Related: rib_replay_path.go -- the FlowSpec replay that reads the RIB's lookup

package adj_rib_in

import (
	"context"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// gateEventTimeout bounds the gate-query this store emits at start.
const gateEventTimeout = 5 * time.Second

// handleGateEvent applies a delivered gate event and reports whether text was
// one. flowspec-gate tells this store which command answers the selecting
// RIB's FlowSpec lookup (peer-up replay reads it, rib_replay_path.go), so a
// forked store, or a store beside a forked RIB, replays FlowSpec rules rather
// than none. gate-query asks this store to announce its validation gate again,
// for a reader whose subscription went live after bgp-rpki enabled it.
func (r *AdjRIBInManager) handleGateEvent(text string) bool {
	matched, err := ribevents.ApplyFlowSpecGate(text)
	if err != nil {
		r.recordGateFailure(gateFailureFlowSpecApply, gateNameFlowSpec, gateReaderSelf, err)
		logger().Warn("bgp-adj-rib-in: flowspec-gate refused",
			"code", codeDoctorBGPRIBGateUnannounced, "fix", fixShowDoctor, "error", err)
		return true
	}
	if matched {
		r.clearGateFailure(gateFailureFlowSpecApply)
		r.clearGateFailure(gateFailureFlowSpecQuery)
		return true
	}
	if !ribevents.IsGateQuery(text) {
		return false
	}
	if err := r.admitMutation(false); err != nil {
		return true
	}
	defer r.mutationMu.Unlock()
	// refuse-by-default: guards emitValidationGateEvent -- a nil announcer is a test manager with no engine, and no other process exists to tell
	if r.announceGate == nil {
		return true
	}
	r.mu.RLock()
	current := ribevents.ValidationGateState{Enabled: r.validationEnabled, Command: eligibilityCommand}
	r.mu.RUnlock()
	if err := r.announceGate(current); err != nil {
		r.recordGateFailure(gateFailureValidationAnnounce, gateNameValidation, "late-subscribing BGP readers", err)
		logger().Error("bgp-adj-rib-in: validation-gate not announced again: a reader that subscribed late may select unvalidated routes",
			"code", codeDoctorBGPRIBGateUnannounced, "fix", fixShowDoctor, "error", err)
		return true
	}
	r.clearGateFailure(gateFailureValidationAnnounce)
	return true
}

// askGateOwners emits a gate-query once this store's subscriptions are live,
// so the selecting RIB announces its flowspec-gate again in case it did so
// before this store subscribed.
func (r *AdjRIBInManager) askGateOwners(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, gateEventTimeout)
	defer cancel()
	_, err := r.plugin.EmitEventInInstance(ctx, r.networkInstance, ribevents.Namespace, ribevents.EventGateQuery, "", "", "{}")
	if err != nil {
		r.recordGateFailure(gateFailureFlowSpecQuery, gateNameFlowSpec, gateReaderSelf, err)
		logger().Warn("bgp-adj-rib-in: gate-query not sent: this store may lack the FlowSpec gate from bgp-rib",
			"code", codeDoctorBGPRIBGateUnannounced, "fix", fixShowDoctor, "error", err)
		return err
	}
	r.clearGateFailure(gateFailureFlowSpecQuery)
	return nil
}
