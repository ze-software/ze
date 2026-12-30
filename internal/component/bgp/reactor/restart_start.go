// Design: docs/architecture/hub-architecture.md -- what a start of BGP learned from the last run
// Related: instance.go -- SetInstanceRestartMarker, the restart window of each network instance
// Related: reactor.go -- StopForRestart
// Related: deferral_bound.go -- deferAtStart, which reads RestartingStart
// Related: peer.go -- pluginCapabilitySnapshot, which asks owesRestartState for each OPEN
// Related: peer_run.go -- runOnce, which ends it when the session is Established
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Restart State bit and the forwarding state retained across a restart

package reactor

import (
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// SetRestartStart gives the reactor what this start learned from the restart
// record: the restart windows, whether the record of the retained routes is
// valid, and the recorded prefixes the forwarding plane lost.
// MUST be called before StartWithContext -- not safe for concurrent use.
func (r *Reactor) SetRestartStart(start *retainedroutes.Start) { r.restartStart = start }

// RestartStart answers what SetRestartStart gave, nil for a reactor that was
// built with no store to read a record from.
func (r *Reactor) RestartStart() *retainedroutes.Start { return r.restartStart }

// RestartingStart reports whether BGP ran with graceful restart on this database
// before this reactor, however that run ended. It is the one answer for the
// Restart State bit and for whether a start defers route selection by default.
// False for a reactor that was built with no store to read a record from.
// Safe for concurrent use once StartWithContext was called.
//
// RFC 4724 Section 4: "In the following sections, "Restarting Speaker" refers to a router whose BGP has restarted, and "Receiving Speaker" refers to a router that peers with the restarting speaker."
func (r *Reactor) RestartingStart() bool {
	return r.restartStart != nil && r.restartStart.RanBefore()
}

// restartStateEndsMax bounds the peers restartStateEnds remembers. A dynamic
// range can admit any number of addresses over a long run. A peer past the bound
// is told of the restart again, which only asks it not to wait for Ze.
const restartStateEndsMax = 1 << 16

// restartStatePeer names a peer beyond the life of its Peer: a reload replaces
// that object, and a dynamic peer loses it with its session.
type restartStatePeer struct {
	instance string
	key      netip.AddrPort
}

// restartStateEnds is the set of peers whose session was Established since a
// restarting start. The zero value is empty. Safe for concurrent use.
type restartStateEnds struct {
	mu    sync.Mutex
	peers map[restartStatePeer]struct{}
}

func restartStatePeerOf(settings *PeerSettings) restartStatePeer {
	return restartStatePeer{instance: canonicalInstance(settings.NetworkInstance), key: settings.PeerKey()}
}

// owesRestartState reports whether the next OPEN to the peer says that Ze
// restarted. No time limits it: a peer can come back long after every window.
//
// RFC 4724 Section 4.1: "To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message."
func (r *Reactor) owesRestartState(settings *PeerSettings) bool {
	if !r.RestartingStart() {
		return false
	}
	r.restartState.mu.Lock()
	defer r.restartState.mu.Unlock()
	_, ended := r.restartState.peers[restartStatePeerOf(settings)]
	return !ended
}

// endRestartState records that the session with the peer is back. If it is lost
// later, Ze did not restart, and the peer did or the connection broke.
//
// RFC 4724 Section 4.2: "In re-establishing the session, the "Restart State" bit in the Graceful Restart Capability of the OPEN message sent by the Receiving Speaker MUST NOT be set unless the Receiving Speaker has restarted."
func (r *Reactor) endRestartState(settings *PeerSettings) {
	if !r.RestartingStart() {
		return
	}
	r.restartState.mu.Lock()
	defer r.restartState.mu.Unlock()
	if len(r.restartState.peers) >= restartStateEndsMax {
		return
	}
	if r.restartState.peers == nil {
		r.restartState.peers = make(map[restartStatePeer]struct{})
	}
	r.restartState.peers[restartStatePeerOf(settings)] = struct{}{}
}

// SetRouteTables names the Loc-RIBs StopForRestart closes to BGP. The daemon
// passes the process-wide set. A reactor that has none, as in a simulation,
// closes nothing, because the refusal lasts for the life of the set.
// MUST be called before StartWithContext -- not safe for concurrent use.
func (r *Reactor) SetRouteTables(tables *locrib.TableSet) { r.routeTables = tables }

// RunningTree answers the whole configuration the reactor runs, after every
// accepted reload. The caller MUST NOT modify it.
func (r *Reactor) RunningTree() map[string]any {
	return (&reactorAPIAdapter{r: r}).GetConfigTree()
}

// keepRoutesForRestart makes the Loc-RIBs refuse every later change of BGP. The
// sessions that close next then withdraw nothing, so the forwarding plane keeps
// the routes of every peer while Ze is down, whatever the peer negotiated.
//
// RFC 4724 Section 4.1: "When the Restarting Speaker restarts, it MUST retain, if possible, the forwarding state for the BGP routes in the Loc-RIB and MUST mark them as stale."
func (r *Reactor) keepRoutesForRestart() {
	if r.routeTables != nil {
		r.routeTables.RefuseSource(retainedroutes.Source)
	}
}
