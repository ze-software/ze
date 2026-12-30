// Design: docs/architecture/static-routes.md -- named-table routes after VPP reconnect or adoption
// Related: inject.go -- routeManager, programRouteLocked and applyRouteLocked
// Related: unanswered.go -- the routes a silent VPP leaves open

package static

import (
	"maps"
)

// reinstallFix is what an operator runs for a route VPP did not take back.
const reinstallFix = "ze request plugin restart static"

// reinstallAfterVPPRestart programs every named-table route again after VPP
// reconnected or was adopted (form 1 recovery on the same VPP process). It
// opens a new channel first, because the one it held belongs to the connection
// that ended, so applying desired routes on the fresh channel settles unknown
// outcomes from while fenced without withdrawing active routes. The routes of a
// Loc-RIB need nothing here: fib-vpp programs them again from the Loc-RIB. A
// manager on the kernel data plane does nothing. A route VPP refuses is logged
// and recorded as skipped, as at a commit, and a route skipped before is tried
// again. When VPP does not answer, it stops asking, as at a commit
// (sendLocked), and each route keeps the state of its next hops
// (reprogramLocked).
func (rm *routeManager) reinstallAfterVPPRestart() {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if rm.dataPlane != dataPlaneVPP {
		return
	}
	rm.beginPassLocked()
	defer rm.endPassLocked()
	if rm.openBackend != nil && rm.backend != nil {
		if err := rm.backend.close(); err != nil {
			logger().Warn("static: close the route channel of the previous VPP connection",
				"code", doctorCodeVPPChannel, "error", err)
		}
		rm.backend = nil
		rm.backendPlane = ""
	}

	// applyRouteLocked changes both maps, so each loop reads a copy. A skipped
	// route static still holds is sent by the first loop alone.
	skipped := maps.Clone(rm.skipped)
	for key := range rm.routes {
		delete(skipped, key)
	}
	for _, rs := range maps.Clone(rm.routes) {
		if rs.route.throughLocRIB() {
			continue
		}
		rs.programmed = nil
		if rm.sendAgainLocked(rs) {
			continue
		}
		// The full apply of this one route records the skip and its reason.
		if err := rm.applyRouteLocked(rs.route); err != nil {
			logger().Warn("static: VPP restarted and did not take this route back",
				"code", doctorCodeRouteSkipped, "prefix", rs.route.Prefix, "table", rs.route.Table,
				"error", err, "fix", reinstallFix)
		}
	}
	for key := range skipped {
		sk := skipped[key]
		if sk.route.throughLocRIB() {
			continue
		}
		if err := rm.applyRouteLocked(sk.route); err != nil {
			logger().Warn("static: this route is still skipped after a VPP reconnect",
				"code", doctorCodeRouteSkipped, "prefix", sk.route.Prefix, "table", sk.route.Table,
				"error", err, "fix", reinstallFix)
		}
	}
	// A reconnect to a VPP that did not restart finds the routes it had.
	rm.withdrawUnansweredLocked()
}
