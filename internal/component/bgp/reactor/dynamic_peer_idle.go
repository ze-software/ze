// Design: docs/architecture/behavior/peer-lifecycle.md -- when an idle dynamic member is removed
// Related: reactor_dynamic.go -- createDynamicPeer, removeDynamicPeer
// Related: peer_run.go -- runOnce, which stops the idle time at Established and starts it when the session ended
// Related: peer_removal.go -- removalLocked, which ends the timer of a removed member

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
)

// dynamicIdleTimer is one start of a dynamic member's idle time. Its address
// names that start: a callback whose timer Stop came too late finds another one
// on the peer, or none, and does nothing.
type dynamicIdleTimer struct {
	timer clock.Timer
}

// scheduleDynamicPeerCleanup starts the idle time of a dynamic member whose
// session ended. The member is removed after the group's connect-retry timeout
// if no connection arrives. The time counts from the end of the last session:
// a timer an earlier session left is stopped. restartIdleTime calls it.
// Safe for concurrent use. The caller MUST NOT hold r.mu.
func (r *Reactor) scheduleDynamicPeerCleanup(peer *Peer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, exists := r.findPeerByAddr(peer.Settings().Address)
	if !exists {
		return // A removal ended this session, and the member left with it.
	}
	if current != peer {
		return // The address has another peer now.
	}
	r.startIdleTimerLocked(peer)
}

// restartIdleTime starts the idle time of a dynamic member once session ended.
// runOnce defers it for every session it published, so it also runs when the
// session was refused before its peer-up and when its down panicked. A session
// that never reached Established stopped no idle time and starts none.
// The caller MUST have ended the session, and MUST hold neither r.mu nor p.mu.
func (p *Peer) restartIdleTime(session *Session, leave *sessionLeave) {
	if !p.settings.IsDynamic {
		return
	}
	if !leave.selected {
		return // The peer never saw this session's transitions.
	}
	if !session.fsm.EnteredEstablished() {
		return
	}
	p.mu.RLock()
	r := p.reactor
	p.mu.RUnlock()
	if r == nil {
		return
	}
	r.scheduleDynamicPeerCleanup(p)
}

// stopIdleTime ends peer's idle time because a session of it is Established. A
// timer left running could fire while that session's down is delivered, and
// remove the member with the paths Graceful Restart has just retained.
// Safe for concurrent use. The caller MUST NOT hold r.mu.
func (r *Reactor) stopIdleTime(peer *Peer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	peer.stopIdleTimerLocked()
}

// startIdleTimerLocked starts peer's idle time again, in place of the one that
// runs. The caller MUST hold r.mu for writing, and peer MUST be in r.peers:
// removalLocked stops the timer of a peer that leaves.
func (r *Reactor) startIdleTimerLocked(peer *Peer) {
	peer.stopIdleTimerLocked()
	timeout := peer.Settings().ConnectRetry
	if timeout == 0 {
		timeout = DefaultConnectRetry
	}
	started := &dynamicIdleTimer{}
	started.timer = r.clock.AfterFunc(timeout, func() { r.removeIdleDynamicPeer(peer, started) })
	peer.idleTimer = started
}

// stopIdleTimerLocked ends p's idle time, if it runs. The caller MUST hold the
// reactor's r.mu for writing.
func (p *Peer) stopIdleTimerLocked() {
	if p.idleTimer == nil {
		return
	}
	p.idleTimer.timer.Stop()
	p.idleTimer = nil
}

// removeIdleDynamicPeer is the end of the idle time fired started. It removes
// the member unless fired no longer runs, or the member holds a connection. An
// Established session stopped fired (stopIdleTime).
//
// A member with a connection is in its OPEN exchange, or about to be, and its
// idle time starts again: an exchange that fails starts none (restartIdleTime),
// so without this start it would leave the member for good.
func (r *Reactor) removeIdleDynamicPeer(peer *Peer, fired *dynamicIdleTimer) {
	r.mu.Lock()
	if peer.idleTimer != fired {
		r.mu.Unlock()
		return
	}
	peer.idleTimer = nil
	if peer.holdsConnection() {
		r.startIdleTimerLocked(peer)
		r.mu.Unlock()
		return
	}
	removal := r.removeDynamicPeer(peer, message.NotifyCeasePeerDeconfigured)
	r.mu.Unlock()
	r.completeRemovals(removal)
	settings := peer.Settings()
	reactorLogger().Info("dynamic peer removed after idle timeout", "addr", settings.Address, "group", settings.GroupName)
}

// holdsConnection reports whether the neighbor has a connection to p: the one
// p's session runs on, one that waits for p's next session, one whose OPEN
// decides a collision, or one a session is taking. It takes no Session lock,
// because its caller holds r.mu.
//
// The order of the reads matters. inboundAccepts is raised before a connection
// leaves the inbound slot and lowered after the session stored its transport, so
// it is read after the slot and before the transport.
// Safe for concurrent use. The caller MUST NOT hold p.mu.
func (p *Peer) holdsConnection() bool {
	p.mu.RLock()
	session := p.session
	waiting := p.inbound != nil
	undecided := p.pending != nil
	p.mu.RUnlock()
	if waiting {
		return true
	}
	if undecided {
		return true
	}
	if p.inboundAccepts.Load() > 0 {
		return true
	}
	if session == nil {
		return false
	}
	return session.transport.Load() != nil
}
