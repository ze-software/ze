// Design: docs/architecture/behavior/peer-lifecycle.md -- when an idle dynamic member is removed
// Related: reactor_dynamic.go -- createDynamicPeer, removeDynamicPeer
// Related: reactor_notify.go -- notifyPeerClosed, which schedules the cleanup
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
// a timer an earlier session left is stopped. notifyPeerClosed calls it.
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
// the member unless a later start replaced fired, a session is Established, or
// the member holds a connection.
//
// A member with a connection is in its OPEN exchange, or about to be, and its
// idle time starts again: an exchange that fails starts none (sessionDown starts
// one only for a session that reached Established), so without this start it would
// leave the member for good.
func (r *Reactor) removeIdleDynamicPeer(peer *Peer, fired *dynamicIdleTimer) {
	r.mu.Lock()
	if peer.idleTimer != fired {
		r.mu.Unlock()
		return
	}
	peer.idleTimer = nil
	if peer.State() == PeerStateEstablished {
		r.mu.Unlock()
		return // The end of this session starts the next idle time.
	}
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
// p's session runs on, or one that waits for p's next session.
// Safe for concurrent use. The caller MUST NOT hold p.mu.
func (p *Peer) holdsConnection() bool {
	p.mu.RLock()
	session := p.session
	waiting := p.inbound != nil
	p.mu.RUnlock()
	if waiting {
		return true
	}
	if session == nil {
		return false
	}
	return session.Conn() != nil
}
