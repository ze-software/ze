// Design: docs/guide/graceful-restart.md -- end-of-rib-wait, how long a neighbor that is back keeps its stale routes
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, Procedures for the Receiving Speaker
// Overview: gr.go -- handleStructuredState, which starts the wait when a session returns
// Related: gr_state.go -- grPeerState, which holds the wait, and the End-of-RIB and DOWN that end it
// Related: gr_stale_time_limit.go -- peerRetentionLimits, where the configured length is kept
// Related: gr_capability.go -- refusePeerGRFamilies, which refuses a value out of range

package gr

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// endOfRIBWaitLeaf is the leaf graceful-restart > end-of-rib-wait
	// (ze-graceful-restart.yang).
	endOfRIBWaitLeaf = "end-of-rib-wait"

	// The range of the leaf and its default, in seconds. They match the YANG module.
	endOfRIBWaitMin     = 1
	endOfRIBWaitMax     = 4095
	endOfRIBWaitDefault = 360
)

// endOfRIBWait is the wait of one returned session for the End-of-RIB of each
// family that was in its Restart Time when the session came back.
type endOfRIBWait struct {
	*time.Timer
	length time.Duration
}

// endedWait is what is left to do for a wait that ended before every End-of-RIB came.
type endedWait struct {
	// retained is the connection the retained cycle is addressed by, whose stale
	// routes go.
	retained grSource
	families []family.Family // sorted
	length   time.Duration
	// complete is true when the cycle held no other family, and is gone.
	complete bool
}

// endOfRIBWaitOf reads end-of-rib-wait of one graceful-restart block, in seconds,
// the default when the block states none.
func endOfRIBWaitOf(block map[string]any) (uint16, error) {
	raw, stated := block[endOfRIBWaitLeaf]
	// refuse-by-default: guards readStaleLimits -- a block that states no wait has the YANG default, never an unlimited wait
	if !stated {
		return endOfRIBWaitDefault, nil
	}
	seconds, valid := configvalue.Int(raw)
	if !valid {
		return 0, fmt.Errorf("%s %v is not a whole number", endOfRIBWaitLeaf, raw)
	}
	if seconds < endOfRIBWaitMin {
		return 0, fmt.Errorf("%s %d is below the smallest value %d", endOfRIBWaitLeaf, seconds, endOfRIBWaitMin)
	}
	if seconds > endOfRIBWaitMax {
		return 0, fmt.Errorf("%s %d is above the largest value %d", endOfRIBWaitLeaf, seconds, endOfRIBWaitMax)
	}
	return uint16(seconds), nil
}

// endOfRIBWaitFor answers the installed end-of-rib-wait of one peer in seconds.
// Before the first install, and for a peer configuration does not name, it is the
// default. Safe for concurrent use.
func (gp *grPlugin) endOfRIBWaitFor(instance string, peer grConfiguredPeer) uint16 {
	limits, configured := gp.retentionLimitsOf(instance, peer)
	if !configured {
		return endOfRIBWaitDefault
	}
	return limits.endOfRIBWait
}

// awaitEndOfRIB bounds how long the routes that are still stale stay after the
// session returned as source, at returnedAt. bgp-rib gets the new deadline of each
// family first, for a bgp-gr that stops before the wait ends: its own timer runs a
// few seconds longer. bgp-rib marks only what the original connection sent, so a
// route the peer sent again stays fresh.
//
// The length is read once, so a reload applies to the next return.
//
// RFC 4724 Section 4.2: "To put an upper bound on the amount of time a router
// retains the stale routes, an implementation MAY support a (configurable) timer
// that imposes this upper bound."
func (gp *grPlugin) awaitEndOfRIB(mgr *grStateManager, source grSource, peer grConfiguredPeer, returnedAt time.Time) {
	retained, families := mgr.awaitedFamilies(source)
	if len(families) == 0 {
		return
	}
	seconds := gp.endOfRIBWaitFor(source.networkInstance, peer)
	for _, fam := range families {
		gp.dispatchSource(retained, cmdRIBSourceMarkStale, grRestartTimeLeaf, textbuf.StringUint16(seconds), "family", fam.String())
	}
	mgr.startEndOfRIBWait(source, returnedAt, time.Duration(seconds)*time.Second)
}

// removeUnansweredFamilies removes the stale routes of the families whose End-of-RIB
// did not come in time, as their End-of-RIB would have.
func (gp *grPlugin) removeUnansweredFamilies(ended endedWait) {
	gp.mu.Lock()
	peer := gp.ensureStateForInstanceLocked(ended.retained.networkInstance).configuredPeers[ended.retained.owner]
	gp.mu.Unlock()
	names := make([]string, len(ended.families))
	for i, fam := range ended.families {
		names[i] = fam.String()
	}
	logger().Info("no End-of-RIB from the peer within end-of-rib-wait, removing the routes that are still stale",
		"network-instance", ended.retained.networkInstance,
		"peer", ended.retained.peer(),
		"name", peer.name,
		"group", peer.group,
		"families", names,
		"wait-seconds", int64(ended.length/time.Second))
	gp.endStaleFamilies(ended.retained, ended.families, ended.complete)
}

// endStaleFamilies removes the routes of families that are still stale from every
// connection the cycle addressed by retained holds. With complete the cycle is over,
// and bgp-rib releases it with its safety timer.
func (gp *grPlugin) endStaleFamilies(retained grSource, families []family.Family, complete bool) {
	for _, fam := range families {
		gp.dispatchRetained(retained, "request bgp rib source purge-stale", "family", fam.String())
	}
	if !complete {
		return
	}
	gp.dispatchRetained(retained, "request bgp rib source release-routes")
	gp.forgetEarlierRetained(retained)
}

// awaitedFamilies answers the connection the retained cycle is addressed by and the
// families that wait for the End-of-RIB of source, sorted. It answers no family when
// source is not the session that returned, or already has its wait. Safe for
// concurrent use.
func (m *grStateManager) awaitedFamilies(source grSource) (grSource, []family.Family) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.peers[source.owner]
	// refuse-by-default: guards awaitEndOfRIB -- a peer with no retained cycle has no stale route to bound
	if state == nil {
		return grSource{}, nil
	}
	if state.reestablishedConnectionID != source.connectionID {
		return grSource{}, nil
	}
	if state.endOfRIBWait != nil {
		return grSource{}, nil
	}
	return state.source, state.awaitedLocked()
}

// startEndOfRIBWait starts the wait of the returned session source. It counts from
// returnedAt, so the time the marks took is part of it. Safe for concurrent use.
// Callers MUST NOT hold m.mu.
func (m *grStateManager) startEndOfRIBWait(source grSource, returnedAt time.Time, length time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.peers[source.owner]
	if state == nil {
		return
	}
	if state.reestablishedConnectionID != source.connectionID {
		return
	}
	state.stopEndOfRIBWaitLocked()
	state.endOfRIBWait = &endOfRIBWait{
		Timer: time.AfterFunc(time.Until(returnedAt.Add(length)), func() {
			m.handleEndOfRIBWaitEnded(source, state)
		}),
		length: length,
	}
}

// handleEndOfRIBWaitEnded ends the wait of the returned session source. Each family
// still waiting is treated as if its End-of-RIB had arrived. A family in its
// long-lived period is not among them: its own timer goes on.
//
// owner is the cycle that started the timer. Timer.Stop cannot cancel a callback that
// already waits for m.mu, and a consecutive restart can keep the cycle, so the
// callback also checks that its session is still the returned one.
func (m *grStateManager) handleEndOfRIBWaitEnded(source grSource, owner *grPeerState) {
	m.mu.Lock()
	if m.peers[source.owner] != owner {
		m.mu.Unlock()
		return
	}
	if owner.reestablishedConnectionID != source.connectionID {
		m.mu.Unlock()
		return
	}
	if owner.endOfRIBWait == nil {
		m.mu.Unlock()
		return
	}
	defer m.beginExpiryLocked(source.owner)()
	ended := endedWait{retained: owner.source, families: owner.awaitedLocked(), length: owner.endOfRIBWait.length}
	owner.endOfRIBWait = nil
	for _, fam := range ended.families {
		delete(owner.staleFamilies, fam)
	}
	if len(owner.staleFamilies) == 0 && len(owner.llstExpiredDuringSync) == 0 {
		m.deletePeerLocked(source.grPeer)
		ended.complete = true
	}
	m.mu.Unlock()

	if m.onEndOfRIBWaitEnded != nil {
		m.onEndOfRIBWaitEnded(ended)
	}
}

// awaitedLocked answers the retained families that are in no long-lived period,
// sorted. A family in that period keeps its own timer. RFC 9494 Section 4.2: "The
// timer is neither stopped nor updated until the EoR marker is received for the
// relevant AFI/SAFI from the peer." The caller MUST hold the mu of the state manager.
func (s *grPeerState) awaitedLocked() []family.Family {
	awaited := make([]family.Family, 0, len(s.staleFamilies))
	for fam := range s.staleFamilies {
		if _, longLived := s.llgrFamilies[fam]; longLived {
			continue
		}
		awaited = append(awaited, fam)
	}
	slices.SortFunc(awaited, func(a, b family.Family) int { return cmp.Compare(a.String(), b.String()) })
	return awaited
}

// stopEndOfRIBWaitLocked ends the wait without removing a route. The caller MUST hold
// the mu of the state manager.
func (s *grPeerState) stopEndOfRIBWaitLocked() {
	if s.endOfRIBWait == nil {
		return
	}
	s.endOfRIBWait.Stop()
	s.endOfRIBWait = nil
}
