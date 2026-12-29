// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib purge-retained, and which purge ends a restart cycle
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the long-lived period of one family
// Related: rib.go -- commandDecls declaring ribevents.PurgeRetainedCommand, and peerGRState
// Related: rib_commands.go -- purgeStaleRoutes, the deletion both purges run
// Related: rib_query_retained.go -- queryRetainedCommand, the engine's question before such a purge
package rib

import (
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
)

// purgeRetainedCommand handles the hidden internal command
// "request bgp rib purge-retained <peer> [family [level]]". The engine sends it for
// a retention it ended, once bgp-gr dropped its own part of that retention.
func (r *RIBManager) purgeRetainedCommand(_ string, args []string) (string, any, error) {
	return r.purgeStaleRoutes(args, r.endRetainedCycleLocked)
}

// endOperatorCycleLocked ends the restart cycle of owner after an operator's purge,
// when an operator's mark-stale opened it and no stale route is left. bgp-gr ends
// the cycle it opened itself, at End-of-RIB or at its timer, and the RIB refuses the
// commands bgp-gr sends for a cycle that is gone. Caller MUST hold peerMu.
func (r *RIBManager) endOperatorCycleLocked(owner uint64, _ *family.Family) {
	state := r.grState[owner]
	if state != nil && state.source != nil {
		return
	}
	if r.holdsStaleLocked(owner) {
		return
	}
	r.dropCycleLocked(owner)
}

// endRetainedCycleLocked ends the restart cycle of owner after the engine's purge.
// bgp-gr was told first and releases nothing of this retention afterwards.
//
// With no family the whole retention is over, and so is the cycle. With one, the
// long-lived period of that family alone is over. bgp-gr then still owns a cycle in
// its Restart Time, or one with the deadline of another family. RFC 9494
// Section 4.2 gives each family its own Long-Lived Stale Time. The deadline of the
// family is dropped here, so the purge of the last family finds none and ends the
// cycle. Caller MUST hold peerMu.
func (r *RIBManager) endRetainedCycleLocked(owner uint64, selected *family.Family) {
	if selected == nil {
		r.dropCycleLocked(owner)
		return
	}
	state := r.grState[owner]
	if state != nil && state.source != nil {
		if state.RestartTime > 0 {
			return
		}
		// The last mark sets RestartTime for the whole cycle, and one family can
		// enter its long-lived period before another. A route the purge left is
		// below the level, so its family still runs its Restart Time.
		if r.holdsFamilyStaleLocked(owner, *selected) {
			return
		}
		r.pruneFamilyExpiryLocked(state, *selected)
		if len(state.familyExpiry) > 0 {
			return
		}
	}
	if r.holdsStaleLocked(owner) {
		return
	}
	r.dropCycleLocked(owner)
}

// holdsStaleLocked reports whether owner holds a stale received route. Caller MUST
// hold peerMu.
func (r *RIBManager) holdsStaleLocked(owner uint64) bool {
	routes := r.bgpPeers[owner]
	return routes != nil && routes.StaleCount() > 0
}

// holdsFamilyStaleLocked reports whether owner holds a stale received route of fam.
// Caller MUST hold peerMu.
func (r *RIBManager) holdsFamilyStaleLocked(owner uint64, fam family.Family) bool {
	routes := r.bgpPeers[owner]
	if routes == nil {
		return false
	}
	held := false
	routes.IterateFamily(fam, func(_ []byte, entry storage.RouteEntry) bool {
		held = entry.StaleLevel > storage.StaleLevelFresh
		return !held
	})
	return held
}

// dropCycleLocked removes the restart cycle of owner and stops its timer. Caller
// MUST hold peerMu.
func (r *RIBManager) dropCycleLocked(owner uint64) {
	r.stopGRExpiryLocked(r.grState[owner])
	delete(r.grState, owner)
}
