// Design: docs/architecture/plugin/rib-storage-design.md -- explicit address-selected validation.
// Related: rib_commands.go -- existing accept-routes and reject-routes commands.
package adj_rib_in

import (
	"net/netip"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// applyOperatorDecisionLocked preserves the explicit operator address aggregate
// for unversioned commands without source provenance. Every matching current
// owner is selected deliberately, then receives its own captured physical
// facts. When no route is stored for address, an unversioned decision is
// dropped without buffering and never grants authority for an owner whose route
// has not arrived.
// Caller MUST hold mu and finish with unlockValidationCommand.
func (r *AdjRIBInManager) applyOperatorDecisionLocked(address netip.Addr, native compactRouteKey, decision *rpc.ValidationDecision) decisionOutcome {
	sources := make(map[receivedPeer]struct{})
	for source, table := range r.store.tables {
		if source.address != address {
			continue
		}
		if _, present := table.lookup(native); present {
			sources[source] = struct{}{}
		}
	}
	for key := range r.pending {
		if key.Peer.address != address {
			continue
		}
		if key.Route == native {
			sources[key.Peer] = struct{}{}
		}
	}
	if len(sources) == 0 {
		return r.applyDecision(receivedPeer{address: address}, native, decision)
	}
	outcome := decisionApplied
	for source := range sources {
		route, held := r.heldRouteLocked(source, native)
		if !held {
			continue
		}
		exact := *decision
		exact.PeerOwner = source.owner
		exact.ConnectionID = route.connectionID
		if r.applyDecision(source, native, &exact) == decisionEarly {
			outcome = decisionEarly
		}
	}
	return outcome
}
