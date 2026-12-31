// Design: docs/architecture/plugin/plugin-system.md — peer-up delivery and the initial sync that follows it
// Related: peer_run.go — the FSM Established callback, which calls startEstablishedSession
// Related: peer_initial_sync.go — sendInitialRoutes, the sync that waits on the delivery
// Related: peer_removal.go — completeRemovals, whose down comes after a claimed notification
// Related: forward_pool.go — tryDispatchBound, where a joined writer reports that it waits on the gate
// RFC: standards/rfc/short/rfc4724.md — End-of-RIB marker: sent once the initial routing update completes

package reactor

import (
	"context"
	"sync"
	"sync/atomic"
)

// peerUpDelivery is one session's peer-up notification, as the initial sync of
// that session reads it. The FSM Established callback opens it before it starts
// the sync and finishes it when the plugin notification has returned
// (Peer.startEstablishedSession).
//
// The sync starts when the notification has returned, which keeps every route a
// plugin writes from its peer-up handler ahead of Ze's own table, as it was when
// the callback started the sync after the notification. It starts earlier in
// exactly one case: a writer the engine joins is parked behind this session's
// initial-sync gate (Peer.forwardOrderHold). Only the sync opens that gate, so a
// handler waiting on such a writer can return only once the sync has run, and a
// sync that waited for the handler to return would wait on itself.
//
// Three goroutines can come to deliver the notification: the FSM callback, the
// release of a startup convergence hold (runHeldPeerUpDelivery), and the end of the
// session (Peer.settlePeerUp). The one that wins claim delivers it, so the plugins
// hear one up of the session, and hear it before its down. Nobody delivers the one
// of a peer that was removed (Peer.deliverPeerUp).
//
// Safe for concurrent use.
type peerUpDelivery struct {
	// claimed says that one goroutine took the notification, to deliver it (claim).
	claimed atomic.Bool
	// settled is closed by the goroutine that won the claim, once the plugins were told
	// or the notification was dropped. It is apart from returned, which a hold closes
	// too when it gives the notification up and nobody told the plugins yet.
	settled chan struct{}
	// returned is closed when the plugin notification has returned.
	returned     chan struct{}
	returnedOnce sync.Once
	// gateWaiter is closed when a joined writer parked behind the session's
	// initial-sync gate while the notification was still running.
	gateWaiter     chan struct{}
	gateWaiterOnce sync.Once
	// replay is the progress of the session's first routes, nil when no process owes
	// it any. enterEstablished sets it before it publishes Established, so before a
	// second goroutine can call finish (Peer.takeInitialReplayReceipt).
	replay *replayProgress
}

// openPeerUpDelivery opens this session's peer-up notification. The caller MUST
// open it before it starts the session's initial sync, and MUST call finish on
// the answer once the notification has returned: the sync waits for one of the
// two. Called once per session, by Peer.startEstablishedSession.
func (s *Session) openPeerUpDelivery() *peerUpDelivery {
	if existing := s.peerUpDelivery.Load(); existing != nil {
		return existing
	}
	delivery := &peerUpDelivery{settled: make(chan struct{}), returned: make(chan struct{}), gateWaiter: make(chan struct{})}
	if s.peerUpDelivery.CompareAndSwap(nil, delivery) {
		return delivery
	}
	return s.peerUpDelivery.Load()
}

// claim reports whether the caller is the one that delivers the notification. It
// answers true once. The winner MUST deliver it, or drop it when the peer was removed,
// then call finish and close settled, whatever happened to the session meanwhile: the
// end of the session and the removal of the peer wait for settled before they tell the
// plugins down (Peer.settlePeerUp, Session.awaitClaimedPeerUp).
func (d *peerUpDelivery) claim() bool {
	return d.claimed.CompareAndSwap(false, true)
}

// deliverPeerUp tells the plugins that session is up and finishes delivery, unless
// another goroutine did or does. It reports whether this call won the claim. The
// caller MUST hold neither r.mu nor p.mu.
//
// The up of a removed peer (Reactor.removalLocked) is claimed and dropped. A plugin that
// heard it after the down of the removal would keep the peer as up for good: the
// delivery graph loses the peer next, so the down of the session reaches nobody. The
// down of a removal needs no up before it. Every other peer stays in the graph and gets
// its up, also when its reactor stops: a plugin can outlive the reactor, and bgp-rib
// ignores a down without an up.
func (p *Peer) deliverPeerUp(r *Reactor, session *Session, delivery *peerUpDelivery) bool {
	if !delivery.claim() {
		return false
	}
	// Deferred, so a notification that panics leaves nobody waiting for a return
	// that cannot come.
	defer close(delivery.settled)
	defer delivery.finish()
	// Read after the claim. A removal sets the mark and then reads the claim
	// (awaitClaimedPeerUp), so either this sees the mark or the removal waits.
	if p.removed.Load() {
		return true
	}
	// announceEstablished marks the phases a reload racing this delivery reads
	// (applyHotSwappableSettings).
	p.announceEstablished(r, session)
	return true
}

// settlePeerUp makes sure that the plugins heard the up of a session that ended,
// before they hear its down. The UPDATEs of a session that a startup convergence
// hold keeps reach the plugins, and its up does not. A plugin that knows a session
// from its up alone, bgp-rib for one, ignores a down without it and keeps the routes.
//
// An up that no goroutine took is delivered here, unless the peer was removed
// (deliverPeerUp). One that is being delivered is waited for. That wait ends when the
// handlers of the plugins return, as the wait of sessionDown for the FSM callback does
// when the callback delivers the up.
//
// The leave arm cleared the forward facts of the session, so an up delivered here names
// no selected owner and does not say `rib from disable` (boundPeerInfo). bgp-rib can
// then start a replay to the session that is gone, and the down that follows cancels
// it. The facts are not kept for this: with them bgp-rib would start a replay to the
// same dead session, for every peer without `rib from disable`.
//
// MUST be called by sessionDown alone, on the runOnce goroutine, after the leave arm
// ran and the UPDATEs of the session were published. The caller MUST hold no lock:
// the delivery takes r.mu and p.mu.
func (p *Peer) settlePeerUp(r *Reactor, session *Session) {
	delivery := session.peerUpDelivery.Load()
	if delivery == nil {
		return // The Established arm opens one before it publishes the session.
	}
	if !p.deliverPeerUp(r, session, delivery) {
		<-delivery.settled
	}
	// An up that a release delivered beside the leave arm can have put the peer back
	// in the group that forgetClosedPeer took it from.
	if r.updateGroups != nil {
		r.updateGroups.Remove(p)
	}
}

// awaitClaimedPeerUp blocks until the peer-up notification that a goroutine took has
// returned. It does not wait for one that nobody took: once the peer is removed,
// nobody delivers it (Peer.deliverPeerUp). A nil session has no notification.
//
// The caller MUST have marked the peer removed first, and MUST hold no lock. The wait
// ends when the handlers of the plugins return, and the down that the caller delivers
// next queues behind the same handlers.
func (s *Session) awaitClaimedPeerUp() {
	if s == nil {
		return
	}
	delivery := s.peerUpDelivery.Load()
	if delivery == nil {
		return
	}
	if delivery.claimed.Load() {
		<-delivery.settled
	}
}

// finish records that the plugin notification has returned or was dropped, or that a
// hold gave it up and leaves it to the end of the session (settlePeerUp). The owners of the
// session's first routes start their replay when they are told of the session, so
// the replay fence counts its time without progress afresh from here, after a
// startup hold too. Safe to call more than once.
func (d *peerUpDelivery) finish() {
	if d == nil {
		return
	}
	d.returnedOnce.Do(func() {
		d.replay.restart()
		close(d.returned)
	})
}

// noteInitialGateWaiter records that a writer the engine joins is parked behind
// this session's initial-sync gate. It releases the sync's start when the
// peer-up notification is still running, and changes nothing otherwise: a
// session whose notification was never opened, or has returned, starts its sync
// without it. It takes no peer, session or pool lock, because the forward pool
// calls it for the carrier it parked (fwdPool.tryDispatchBound).
func (s *Session) noteInitialGateWaiter() {
	delivery := s.peerUpDelivery.Load()
	if delivery == nil {
		return
	}
	delivery.gateWaiterOnce.Do(func() { close(delivery.gateWaiter) })
}

// initialSyncStart is what let a session's initial sync start
// (Session.awaitInitialSyncStart). The values start at one, so the zero value is
// no outcome and the wait never answers it.
type initialSyncStart uint8

const (
	// The peer-up notification has returned, or none was opened for the session.
	initialSyncStartDelivered initialSyncStart = iota + 1
	// A joined writer waits on the session's gate while the notification runs.
	initialSyncStartGateWaiter
	// The session ended first.
	initialSyncStartSessionEnded
)

// awaitInitialSyncStart blocks until this session's initial sync may start, and
// reports what let it: the peer-up notification returned, a joined writer is
// parked behind the session's gate, or the session ended. A notification that
// has already returned wins over a waiting writer, so a sync started after the
// callback, by the startup convergence hold for one, reads as delivered.
//
// A session with no notification opened answers delivered at once: a sync
// driven without the FSM callback has nothing to wait for.
//
// The wait has no timeout on purpose. Before the sync could start during the
// notification, the callback started it only after the notification returned,
// however long that took, so this waits no longer than that did. MUST be called
// on the session's sync goroutine (Peer.sendInitialRoutes).
func (s *Session) awaitInitialSyncStart() initialSyncStart {
	delivery := s.peerUpDelivery.Load()
	if delivery == nil {
		return initialSyncStartDelivered
	}
	select {
	case <-delivery.returned:
		return initialSyncStartDelivered
	default:
	}
	select {
	case <-delivery.returned:
		return initialSyncStartDelivered
	case <-delivery.gateWaiter:
		return initialSyncStartGateWaiter
	case <-s.Done():
		return initialSyncStartSessionEnded
	}
}

// awaitPeerUpDeliveryReturn blocks until this session's peer-up notification
// has returned, and reports false when the session ended first. A session with
// no notification opened answers true at once.
func (s *Session) awaitPeerUpDeliveryReturn() bool {
	delivery := s.peerUpDelivery.Load()
	if delivery == nil {
		return true
	}
	select {
	case <-delivery.returned:
		return true
	case <-s.Done():
		return false
	}
}

// startEstablishedSession runs what the FSM Established callback owes a session
// once enterEstablished has published it: the peer-up barrier reset, the BFD
// client, the initial routing update and the plugin notification, in that
// order. session MUST be the one enterEstablished published, with its
// initial-sync gate still closed. The caller MUST hold neither r.mu nor p.mu.
//
// The BFD client starts first, so the peer's liveness detection depends on no
// plugin: a notification that takes long, or never returns, delays no BFD
// session. It is also live before the first UPDATE of the initial update leaves,
// so a BFD Down during the initial flood still tears the peer down. Starting the
// subscriber can deliver a state change through this same Peer, which is why it
// runs here, on the callback goroutine and outside p.mu, as it always did.
//
// The initial routing update starts before the notification and waits for it
// (Session.awaitInitialSyncStart). Started after it, the sync could not run
// while a plugin's peer-up handler was still running, and a handler that joins
// a replay behind the session's initial-sync gate waited on a gate only that
// sync opens: the callback held the gate shut until the handler's own deadline
// ended the replay, and the peer received neither the stored routes nor, with
// the BFD client started after the notification, a BFD session.
func (p *Peer) startEstablishedSession(session *Session) {
	// Reset the peer-up barrier for this session BEFORE plugins are notified
	// below: the dispatcher raises its expected count and the plugins
	// acknowledge inside notifyPeerEstablished, so the barrier state those
	// calls land on must already belong to this session.
	p.ResetPeerUpBarrier()

	// The initial-sync gate is already closed: enterEstablished closes the
	// session's gate before it publishes PeerStateEstablished, so shouldQueue()
	// is true here and stays true through the notification below. Open the
	// peer-up delivery latch before starting BFD so origin offers racing
	// establishment observe it immediately.
	delivery := session.openPeerUpDelivery()

	// Open a BFD session for this peer if the operator opted in via
	// `bgp peer connection bfd { ... }` and the BFD plugin is loaded. No-op
	// otherwise.
	p.startBFDClient()

	// Send static routes from config (one-time per-session lifecycle goroutine),
	// unless the startup convergence hold owns this peer's initial routing
	// update and will run both the initial sync and peer-up delivery when it
	// releases (update_delay.go). Deferring peer-up delivery with the hold
	// keeps the FSM callback / read loop unblocked so inbound routes and
	// End-of-RIB markers settle the hold, and ensures peer-up replays run once
	// the initial-sync gate can open instead of timing out behind a closed gate.
	peerLogger().Debug("spawning sendInitialRoutes", "peer", p.addrString)
	if p.holdOrStartInitialRoutes(session, delivery) {
		return
	}

	// Notify the reactor that the session is established.
	p.mu.RLock()
	reactor := p.reactor
	p.mu.RUnlock()
	if reactor == nil {
		delivery.finish()
		return
	}
	p.deliverPeerUp(reactor, session, delivery)
}

// awaitPeerUpDeliveryForMarker holds the End-of-RIB of a sync that started
// while the peer-up notification was still running, until that notification has
// returned and the peer-up barrier is open. It reports false when the session
// ended first.
//
// RFC 4724 Section 2: "An UPDATE message with no reachable Network Layer
// Reachability Information (NLRI) and empty withdrawn NLRI is specified as the
// End-of-RIB marker that can be used by a BGP speaker to indicate to its peer
// the completion of the initial routing update after the session is
// established."
//
// A replay a plugin joins from its peer-up handler is on the wire when the
// handler returns, so waiting for the notification puts that replay ahead of
// the marker, where it was when the sync started only after the notification.
// The barrier is read after it for the same reason it is skipped earlier in
// such a sync: its acknowledgements are delivery results, and the delivery
// behind a handler that waits on the gate cannot produce one before the gate
// opens (Peer.waitPeerUpBarrier).
//
// The wait for the notification has no timeout, for the reason
// awaitInitialSyncStart has none: a handler that never returns used to keep the
// whole sync from starting, and here it keeps back the marker alone.
func (p *Peer) awaitPeerUpDeliveryForMarker(session *Session) bool {
	if !session.awaitPeerUpDeliveryReturn() {
		return false
	}
	return p.waitPeerUpBarrier(session) != peerUpBarrierSessionEnded
}

// BeginPeerUpDelivery records that process is actively executing its peer-up
// handler inside deliverPeerState for this session. Safe for concurrent use.
func (s *sessionPluginReadiness) BeginPeerUpDelivery(process string) {
	if s == nil {
		return
	}
	if process == "" {
		return
	}
	s.mu.Lock()
	if s.inDelivery == nil {
		s.inDelivery = make(map[string]int)
	}
	s.inDelivery[process]++
	s.mu.Unlock()
}

// EndPeerUpDelivery records that process exited its peer-up handler inside
// deliverPeerState for this session. Safe for concurrent use.
func (s *sessionPluginReadiness) EndPeerUpDelivery(process string) {
	if s == nil {
		return
	}
	if process == "" {
		return
	}
	s.mu.Lock()
	if n := s.inDelivery[process]; n > 1 {
		s.inDelivery[process] = n - 1
	} else {
		delete(s.inDelivery, process)
	}
	s.mu.Unlock()
}

// IsInPeerUpDelivery reports whether process is currently executing inside
// deliverPeerState for this session. Safe for concurrent use.
func (s *sessionPluginReadiness) IsInPeerUpDelivery(process string) bool {
	if s == nil {
		return false
	}
	if process == "" {
		return false
	}
	s.mu.Lock()
	active := s.inDelivery[process] > 0
	s.mu.Unlock()
	return active
}

// AcknowledgeProcessPeerUp records that process finished handling this
// session's UP state event and wakes every waiter waiting on process. Safe for
// concurrent use.
func (s *sessionPluginReadiness) AcknowledgeProcessPeerUp(process string) {
	if s == nil {
		return
	}
	if process == "" {
		return
	}
	s.mu.Lock()
	if s.acked == nil {
		s.acked = make(map[string]bool)
	}
	s.acked[process] = true
	if ch, ok := s.waiters[process]; ok {
		close(ch)
		delete(s.waiters, process)
	}
	s.mu.Unlock()
}

// toldPeerUp reports whether process handled an up of this session, the
// session's own or an attached one, and did not end since. It stays true for a
// process that a reload detached and told of a down: only a reload feeds that
// process again, and it tells the process without this answer (bindProcesses).
// Safe for concurrent use.
func (s *sessionPluginReadiness) toldPeerUp(process string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.acked[process]
}

// ForgetProcessPeerUp drops the acknowledgement of a process that ended: the
// next process of that name was told nothing. Safe for concurrent use.
func (s *sessionPluginReadiness) ForgetProcessPeerUp(process string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.acked, process)
}

// WaitProcessPeerUp blocks until process acknowledges this session's UP state,
// sessionDone closes, or ctx expires. Returns nil when process acknowledged or
// the session ended, and ctx.Err() on caller cancellation/deadline. Safe for
// concurrent use.
func (s *sessionPluginReadiness) WaitProcessPeerUp(ctx context.Context, process string, sessionDone <-chan struct{}) error {
	return s.waitProcessPeerUpOrReturned(ctx, process, nil, sessionDone)
}

func (s *sessionPluginReadiness) waitProcessPeerUpOrReturned(ctx context.Context, process string, deliveryReturned, sessionDone <-chan struct{}) error {
	if s == nil {
		return nil
	}
	if process == "" {
		return nil
	}
	s.mu.Lock()
	if s.acked[process] {
		s.mu.Unlock()
		return nil
	}
	if s.waiters == nil {
		s.waiters = make(map[string]chan struct{})
	}
	ch, ok := s.waiters[process]
	if !ok {
		ch = make(chan struct{})
		s.waiters[process] = ch
	}
	s.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-deliveryReturned:
		return nil
	case <-sessionDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// waitOwnerPeerUp waits until the deciding process owner has acknowledged this
// session's UP state before an origin offer proceeds to OriginIntake. It skips
// waiting when no peer-up delivery is open, when senderName is itself inside
// deliverPeerState (preventing deadlock for plugins announcing from
// handleStateUp), or when the peer-up notification has already returned.
func (s *Session) waitOwnerPeerUp(ctx context.Context, owner, senderName string) error {
	if s == nil {
		return nil
	}
	if owner == "" {
		return nil
	}
	delivery := s.peerUpDelivery.Load()
	if delivery == nil {
		return nil
	}
	if senderName != "" && s.pluginReadiness.IsInPeerUpDelivery(senderName) {
		return nil
	}
	select {
	case <-delivery.returned:
		return nil
	case <-s.Done():
		return nil
	default:
	}
	return s.pluginReadiness.waitProcessPeerUpOrReturned(ctx, owner, delivery.returned, s.Done())
}
