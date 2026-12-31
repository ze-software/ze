// Design: docs/architecture/behavior/peer-lifecycle.md — the startup convergence hold
// Detail: peer_initial_sync.go — sendInitialRoutes, the initial routing update this hold owns
// Related: peer_run.go — startInitialRoutes and updateDelayPeerDown, the two sites that drive it
// Related: reactor_notify.go — the inbound End-of-RIB site that settles an expected peer
// RFC: standards/rfc/short/rfc4724.md — deferred route selection, its exclusions and its upper-bound timer

package reactor

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
)

// UpdateDelay is what an operator wrote under `bgp update-delay` of one network
// instance. It answers one question: how long does this speaker defer its
// initial routing update so a reboot advertises one settled set of routes rather
// than a churn of partial ones.
//
// The zero value says that the operator wrote nothing. A restarting start then
// defers for the default bound, and a cold one does not defer (DeferralBound,
// deferral_bound.go). Off is the operator's off switch.
//
// RFC 4724 Section 4.1 describes the same behavior for a Restarting Speaker and
// requires the outer bound this type carries: "To put an upper bound on the
// amount of time a router defers its route selection, an implementation MUST
// support a (configurable) timer that imposes this upper bound." MaxDelay is
// that timer, offered for a cold start as well as a graceful one.
type UpdateDelay struct {
	// MaxDelay is the outer bound. When it expires the hold releases whatever
	// the peers are doing. Zero says that the operator wrote no bound above
	// zero, and Off says whether he wrote the zero.
	MaxDelay time.Duration

	// Off says that the operator wrote `max-delay 0`: no start defers.
	Off bool

	// EstablishWait is how long to wait for the expected peers to finish their
	// initial routing update before releasing on the peers that DID come up.
	// Zero means the operator set no early deadline, and only MaxDelay and full
	// convergence can release the hold. It MUST NOT exceed MaxDelay;
	// ParseUpdateDelay (internal/component/bgp/config/update_delay.go) refuses a
	// config where it does, so no larger value reaches this struct.
	EstablishWait time.Duration
}

// Enabled reports whether there is a bound to hold for. What a start does with a
// setting the operator did not write is DeferralBound's answer.
func (u UpdateDelay) Enabled() bool {
	return u.MaxDelay > 0
}

// updateDelayReleaseReason says which condition ended the hold.
// It is a named type rather than a bool or a string so a reader of the log line,
// of `show bgp update-delay` and of a future gauge sees the same closed set the
// code branches on.
type updateDelayReleaseReason uint8

const (
	// updateDelayNotReleased is the zero value and is NOT a reason: it says the
	// hold has not ended. releaseLocked refuses it, so a caller that forgets to
	// name a reason panics rather than writing "released for no reason" into the
	// log (ai/rules/principles.md).
	updateDelayNotReleased updateDelayReleaseReason = iota
	// updateDelayConverged: every expected peer finished its initial routing
	// update to this speaker.
	updateDelayConverged
	// updateDelayEstablishWait: the establish-wait deadline expired with at
	// least one peer held.
	updateDelayEstablishWait
	// updateDelayMaxDelay: the outer bound expired.
	updateDelayMaxDelay
	// updateDelaySelectionNotReported: one of the rules above was met, and nobody
	// said in time that the routes of the instance are selected (awaitSelection).
	updateDelaySelectionNotReported
)

// String names the reason for a log line and for the operational report.
func (r updateDelayReleaseReason) String() string {
	switch r {
	case updateDelayConverged:
		return "converged"
	case updateDelayEstablishWait:
		return "establish-wait"
	case updateDelayMaxDelay:
		return "max-delay"
	case updateDelaySelectionNotReported:
		return "selection-not-reported"
	case updateDelayNotReleased:
		return plugin.UpdateDelayReasonNotReleased
	default:
		panic("BUG: unknown update-delay release reason")
	}
}

// updateDelayPeer is what the hold remembers about ONE expected peer between its
// establishment and its convergence.
//
// owed is the SET of address families whose End-of-RIB marker this peer still
// has to send, taken once at establishment from the negotiated capabilities. A
// set and not a count: RFC 4724 Section 4.1 defers route selection "for an
// address family", and a count is satisfied by two markers for one family, or
// by a marker for a family that was never negotiated, either of which settles
// the peer while a family it agreed to carry has sent nothing.
//
// An empty owed set with settled false cannot happen: every path that empties it
// settles the peer in the same call, because a peer that owes no marker has
// nothing left to wait for (ai/rules/principles.md, a zero is never an answer).
type updateDelayPeer struct {
	owed    map[family.Family]struct{}
	settled bool
}

// updateDelayHold defers the initial routing update of every peer that reaches
// Established while it is armed, and runs all of them when it releases.
//
// It owns NO goroutine. Its deadlines are clock.AfterFunc timers, so the hold
// runs on the caller's goroutine and on the timer's, and a test drives it with
// a fake clock rather than a wall-clock sleep. Every timer is stopped by
// releaseLocked, and every callback refuses to act once the reactor's context is
// done, so none can outlive the reactor.
//
// Two facts end it, in either order: its rule was met (meetRuleLocked), and the
// routes of its instance are selected (selectionComplete). The second one is
// needed only where somebody can report it (awaitSelection). The establish-wait of
// a cold start ends the hold alone, as the operator asked.
//
// Safe for concurrent use. Every field below is read and written under mu.
//
// What the hold does NOT do is suppress anything on the outbound path. It
// withholds the spawn of Peer.sendInitialRoutes, and the three suppressions that
// buys are the ones establishment already has: Peer.shouldQueue queues a route
// operation, Peer.forwardOrderHold parks a forwarded UPDATE in the destination
// worker's overflow buffer, and the End-of-RIB marker is not sent because the
// initial routing update has not completed. RFC 4724 Section 4.1: "Once the
// initial update is complete for an address family (including the case that
// there is no routing update to send), the End-of-RIB marker MUST be sent." A
// marker sent from under the hold would claim a completion that has not
// happened.
type updateDelayHold struct {
	mu sync.Mutex

	// settings is what the hold runs with, whatever a reload writes later.
	// Written once by arm.
	settings UpdateDelay

	// instance is the network instance whose peers this holds, "" for the
	// default one. byDefault says that its max-delay is the default bound of a
	// restarting start. Both are written once by armInstance.
	instance  string
	byDefault bool

	// absent says that a reload removed the instance and none brought it back yet
	// (instanceRemoved, instanceReturned).
	absent bool

	// ctx is the reactor's context. The timer callbacks read it and refuse
	// to release once it is done: a shutdown must stop the WAIT, and must not
	// put a routing update on a wire that is closing.
	ctx context.Context

	// armed says the hold is running: it owns the initial routing update of
	// every peer that establishes until released goes true.
	armed bool

	// released says the hold has ended. A peer that establishes after this is
	// on the unheld path, and arm refuses to run twice.
	released bool

	// reason is why the hold ended. updateDelayNotReleased until release.
	reason updateDelayReleaseReason

	// rule is the rule that was met first: updateDelayConverged or
	// updateDelayMaxDelay, and updateDelayNotReleased while none was. It is the
	// reason of a hold that ends by its rule, whenever the selection is reported.
	rule updateDelayReleaseReason

	// selectionAwaited says that the rule alone does not end the hold, because a
	// process was told of the bound and reports its selection (awaitSelection).
	selectionAwaited bool

	// selected says that this report came since the hold was armed.
	selected bool

	// atStart names the neighbors this hold was armed for, by address and port.
	// It never changes while the hold runs: a neighbor that a later reload adds
	// is not part of this start, and counting it would move the finish line
	// after the race started.
	atStart map[netip.AddrPort]struct{}

	// expected is every neighbor this hold waits for, with its current peer
	// object: those of atStart that are still configured. A reload can replace
	// the object (adopt), and an accepted one decides who is left
	// (settleExpected).
	//
	// It names neighbors rather than counting them, because held is populated
	// by any peer that establishes, dynamic-group members included, and a count
	// would let an inbound dynamic session satisfy a denominator that was
	// measured over the statically configured peers alone. A dynamic member is
	// HELD like every other peer and is never COUNTED.
	expected map[netip.AddrPort]*Peer

	// held is the set of peers whose initial routing update (and, when
	// established through startEstablishedSession, deferred peer-up delivery)
	// this hold owns. A later session of the same peer replaces the earlier
	// one. Pruned by peerDown, so it means "is Established and still held"
	// rather than "has been Established at some point".
	held map[*Peer]heldInitialUpdate

	// tracked carries the convergence state of the neighbors of atStart that
	// have established, one that is not expected included: a reload that is not
	// accepted yet can make it so. A peer leaves it when it leaves Established,
	// so a session that came up and dropped stops counting toward the release.
	tracked map[*Peer]*updateDelayPeer

	// maxDelay and establishWait are the two deadlines, and selectionLimit is the
	// latest end of a hold that waits for the selection. All stop on release.
	maxDelay       clock.Timer
	establishWait  clock.Timer
	selectionLimit clock.Timer

	// finalExpected, finalHeld and finalConverged are the three counts as they
	// stood at the release, frozen by releaseLocked because it drops every map
	// in the same call. `show bgp update-delay` reads them once released.
	finalExpected  int
	finalHeld      int
	finalConverged int
}

// armInstance arms the hold with what this start decided for its instance, over
// the neighbors of that instance it waits for (Reactor.deferAtStart).
func (h *updateDelayHold) armInstance(ctx context.Context, clk clock.Clock, deferral *instanceDeferral) {
	h.mu.Lock()
	h.instance = deferral.instance
	h.byDefault = deferral.byDefault
	h.mu.Unlock()
	h.arm(ctx, clk, UpdateDelay{MaxDelay: deferral.bound, EstablishWait: deferral.establishWait}, deferral.awaited)
}

// arm starts the hold. It MUST be called before any peer can reach Established,
// which is why StartPeers calls it before it starts a single peer.
//
// peers is the expected set: the configured peers the reactor is about to
// start (awaitedPeers, deferral_bound.go). A dynamic-group member is never in
// it, even one accepted while the peer start barrier was closed and so started
// with the configured peers. An EMPTY set still arms the hold. That separation is deliberate and it is two jobs, not
// one: whether the feature runs is decided by the bound of the instance, and
// whether CONVERGENCE can end the hold is decided by the expected set
// (releaseIfConvergedLocked refuses an empty one). Folding them together made
// the feature silently inert on a config that declares only dynamic groups,
// which is the deployment it exists for, and it did so through a guard whose
// comment claimed it failed closed.
//
// Returns false and arms nothing when the operator configured no hold, or when
// the hold has already run.
func (h *updateDelayHold) arm(ctx context.Context, clk clock.Clock, settings UpdateDelay, peers []*Peer) bool {
	if !settings.Enabled() {
		return false
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.armed || h.released {
		return false
	}

	h.settings = settings
	h.ctx = ctx
	h.armed = true
	h.atStart = make(map[netip.AddrPort]struct{}, len(peers))
	h.expected = make(map[netip.AddrPort]*Peer, len(peers))
	for _, p := range peers {
		key := p.fwdKey().peerAddr
		h.atStart[key] = struct{}{}
		h.expected[key] = p
	}
	h.held = make(map[*Peer]heldInitialUpdate, len(peers))
	h.tracked = make(map[*Peer]*updateDelayPeer, len(peers))

	reactorLogger().Info("update-delay armed: the initial routing update is held",
		"expected-peers", len(h.expected),
		"max-delay", settings.MaxDelay,
		"establish-wait", settings.EstablishWait,
		"network-instance", metricInstanceLabel(h.instance))

	h.startDeadlinesLocked(clk)
	return true
}

// adopt gives an expected neighbor the peer object that replaces its old one:
// a reload removes and adds a peer whose settings changed, and the undo of a
// refused reload adds a removed one again. The new object owes its own
// End-of-RIB. A neighbor that is not expected stays so.
//
// It releases nothing, so the caller can hold r.mu.
func (h *updateDelayHold) adopt(key netip.AddrPort, next *Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.runningLocked() {
		return
	}
	old, expected := h.expected[key]
	if !expected {
		return
	}
	if old != next {
		h.forgetLocked(old)
		h.expected[key] = next
	}
}

// settleExpected takes what an accepted reload left: configured holds every
// neighbor of the instance that can be awaited. One of the start that is not
// configured any more is no longer expected, and one that is configured again is
// expected again. When none is left, or when all of those are done, the rule of
// the hold is met as converged.
//
// It runs when a reload is accepted and not at each removal, because a changed
// peer is removed first and added after.
func (h *updateDelayHold) settleExpected(configured map[netip.AddrPort]*Peer) {
	h.mu.Lock()
	if !h.runningLocked() {
		h.mu.Unlock()
		return
	}
	for key := range h.atStart {
		next := configured[key]
		old := h.expected[key]
		if old == next {
			continue
		}
		if old != nil {
			h.forgetLocked(old)
		}
		if next == nil {
			delete(h.expected, key)
		} else {
			h.expected[key] = next
		}
	}
	var updates []heldInitialUpdate
	switch {
	case h.stoppingLocked():
		// A shutdown stops the wait. It does not advertise (release).
	case len(h.atStart) > 0 && len(h.expected) == 0:
		updates = h.meetRuleLocked(updateDelayConverged)
	default:
		updates = h.releaseIfConvergedLocked()
	}
	h.mu.Unlock()
	runHeldInitialUpdates(updates)
}

// running reports whether the hold was armed and has not ended.
func (h *updateDelayHold) running() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.runningLocked()
}

// holds reports whether the hold keeps the initial routing update of p now. It is
// false for a hold that was never armed and after the release, which drops the set.
func (h *updateDelayHold) holds(p *Peer) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, held := h.held[p]
	return held
}

// runningLocked is running for a caller that holds h.mu.
func (h *updateDelayHold) runningLocked() bool {
	return h.armed && !h.released
}

// endableLocked reports whether the hold runs and the reactor does not stop: a
// shutdown ends the wait without an advertisement. The caller MUST hold h.mu.
func (h *updateDelayHold) endableLocked() bool {
	return h.runningLocked() && !h.stoppingLocked()
}

// forgetLocked drops what the hold keeps of one peer object: the initial routing
// update it owes, with its open peer-up delivery, and its convergence. The hold
// never delivers that peer-up then: the end of the session settles it (settlePeerUp). The
// caller MUST hold h.mu.
func (h *updateDelayHold) forgetLocked(p *Peer) {
	if prev, ok := h.held[p]; ok {
		prev.delivery.finish()
		delete(h.held, p)
	}
	delete(h.tracked, p)
}

// startDeadlinesLocked arms the two deadlines. The caller MUST hold h.mu.
//
// clock.AfterFunc rather than a goroutine selecting on two channels: the hold
// has nothing to do while it waits, so a parked goroutine would be a worker with
// no work, and a fake clock fires an AfterFunc while it leaves a NewTimer
// channel inert (internal/test/sim). The timers are stopped by releaseLocked.
func (h *updateDelayHold) startDeadlinesLocked(clk clock.Clock) {
	h.maxDelay = clk.AfterFunc(h.settings.MaxDelay, h.boundPassed)

	// A zero EstablishWait means the operator set no early deadline, so no timer
	// is armed for it at all.
	if h.settings.EstablishWait > 0 {
		h.establishWait = clk.AfterFunc(h.settings.EstablishWait, h.releaseIfAnyHeld)
	}
}

// instanceRemoved records that a reload removed the instance of a running hold. The
// hold goes on, because a later reload can bring the instance back. It releases
// nothing, so the caller can hold r.mu.
func (h *updateDelayHold) instanceRemoved() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.absent = h.runningLocked()
}

// instanceReturned records that the instance is configured again. A selection that
// was reported before the removal still counts: the routes of an instance whose
// selection had ended are selected at once when it comes back. It releases nothing,
// so the caller can hold r.mu.
func (h *updateDelayHold) instanceReturned() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.absent = false
}

// boundPassed is the callback of max-delay. An instance that is not configured at
// this moment runs no selection that anybody could report, so the hold stops
// waiting for one.
func (h *updateDelayHold) boundPassed() {
	h.mu.Lock()
	if !h.endableLocked() {
		h.mu.Unlock()
		return
	}
	if h.absent {
		h.selectionAwaited = false
	}
	updates := h.meetRuleLocked(updateDelayMaxDelay)
	h.mu.Unlock()
	runHeldInitialUpdates(updates)
}

// awaitSelection makes a running hold wait for the selection of its instance too
// (selectionComplete), for limit at most. The caller MUST call it only when a
// process was told of the bound, because nobody reports the selection otherwise,
// and MUST call it before the first peer starts. A report that is here already
// counts.
//
// RFC 4724 Section 4.1: "To put an upper bound on the amount of time a router defers its route selection, an implementation MUST support a (configurable) timer that imposes this upper bound."
func (h *updateDelayHold) awaitSelection(clk clock.Clock, limit time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.runningLocked() {
		return
	}
	if h.selected {
		return
	}
	h.selectionAwaited = true
	instance := h.instance
	h.selectionLimit = clk.AfterFunc(limit, func() {
		if h.release(updateDelaySelectionNotReported) {
			warnSelectionNotReported(instance, limit)
		}
	})
}

// selectionComplete records that the routes of this instance are selected and
// published, and ends the hold when its rule was met before. A report for a hold
// that is not running changes nothing, and neither does a second one.
//
// A report for an instance that a reload removed does not count. It says that
// nothing is selected there any more, and the instance can come back during its
// wait: its selection then goes on, and is reported again when it ends.
func (h *updateDelayHold) selectionComplete() {
	h.mu.Lock()
	if !h.endableLocked() {
		h.mu.Unlock()
		return
	}
	if h.absent {
		h.mu.Unlock()
		return
	}
	h.selected = true
	if h.rule == updateDelayNotReleased {
		h.mu.Unlock()
		return
	}
	updates := h.releaseLocked(h.rule)
	h.mu.Unlock()
	runHeldInitialUpdates(updates)
}

// meetRuleLocked records that a rule which ends the hold was met, and ends the hold
// unless the selection of its instance is still awaited. The first rule stands: it
// is the reason the hold reports. A rule that was met is not taken back, so a
// neighbor that drops during the wait for the selection does not start the wait for
// its End-of-RIB again. Returns nil when the hold goes on. The caller MUST hold
// h.mu and MUST run the returned updates after it drops the lock.
func (h *updateDelayHold) meetRuleLocked(rule updateDelayReleaseReason) []heldInitialUpdate {
	if h.rule == updateDelayNotReleased {
		h.rule = rule
	}
	if h.selectionAwaited && !h.selected {
		reactorLogger().Info("update-delay waits for the route selection: its own rule is met",
			"rule", h.rule.String(),
			"network-instance", metricInstanceLabel(h.instance))
		return nil
	}
	return h.releaseLocked(h.rule)
}

// holdInitialUpdate registers this peer's initial routing update with the hold,
// and reports whether the hold now owns it.
//
// A true answer is a promise: this hold WILL start session's initial sync
// through its start latch when it releases (runHeldInitialUpdates), and the
// caller MUST NOT start it. A false answer means the caller owns it as it
// always did.
//
// EVERY establishing peer is held, whether or not it is expected. The hold is
// about what this speaker advertises, and a dynamic-group member's session is
// exactly as premature as a configured peer's. Only the RELEASE condition
// distinguishes them.
//
// Registering and evaluating the release happen under one lock, so a peer can
// neither be counted after the release that would have carried it nor be left
// behind by a release that started between the two halves.
func (h *updateDelayHold) holdInitialUpdate(p *Peer, session *Session) bool {
	owned, _ := h.holdInitialUpdateWithDelivery(p, session, nil)
	return owned
}

// holdInitialUpdateWithDelivery registers this peer's initial routing update
// (and optional deferred peer-up delivery) with the hold.
//
// It returns (owned, stillHeld):
//   - owned == false: the hold is not armed or already released; the caller
//     owns starting the initial sync and delivering peer-up.
//   - owned == true, stillHeld == true: the hold kept ownership of both the
//     initial sync and delivery until release; the caller MUST NOT start the
//     sync, call delivery.finish, or call announceEstablished.
//   - owned == true, stillHeld == false: this establishment converged and
//     released the hold immediately; the hold started session's initial sync
//     (plus sync and deferred peer-up delivery for any previously held peers),
//     and the caller still owns delivery.finish and announceEstablished for p.
func (h *updateDelayHold) holdInitialUpdateWithDelivery(p *Peer, session *Session, delivery *peerUpDelivery) (owned, stillHeld bool) {
	key := p.fwdKey().peerAddr
	// The replay-fence owners are told of the session at the release, so the timer
	// of the fence does not run before it. It stops before the hold can own the
	// session, so no release comes in between, and the sync that this session gets
	// starts it afresh (runInitialSync), whoever starts that sync.
	if h.running() {
		p.suspendReplayFenceTimer()
	}
	h.mu.Lock()

	if !h.runningLocked() {
		h.mu.Unlock()
		return false, false
	}

	// One entry per peer: a later session of the same peer replaces an earlier
	// one peerDown has not yet pruned, so the release starts the current
	// session's sync and nothing for the one that ended.
	if prev, ok := h.held[p]; ok {
		prev.delivery.finish()
	}
	h.held[p] = heldInitialUpdate{peer: p, session: session, delivery: delivery}
	if _, atStart := h.atStart[key]; atStart {
		h.trackLocked(p)
	}

	peers := h.releaseIfConvergedLocked()
	if peers == nil {
		h.mu.Unlock()
		return true, true
	}
	// Released immediately on this establishment: this caller still owns its
	// own announceEstablished and delivery.finish, while previously held peers
	// keep their deferred deliveries.
	for i := range peers {
		if peers[i].peer == p && peers[i].session == session {
			peers[i].delivery = nil
		}
	}
	h.mu.Unlock()
	runHeldInitialUpdates(peers)
	return true, false
}

// trackLocked records the convergence of one neighbor of the start, and settles
// it at once when RFC 4724 excludes it from the wait. The caller MUST hold h.mu.
//
// RFC 4724 Section 4.1 names both exclusions, and this is the same sentence the
// deferral itself comes from: the speaker defers "until it either (a) receives
// the End-of-RIB marker from all its peers (excluding the ones with the "Restart
// State" bit set in the received capability and excluding the ones that do not
// advertise the graceful restart capability) or (b) the Selection_Deferral_Timer
// referred to below has expired."
//
// So a peer that advertised no Graceful Restart capability has undertaken
// nothing about a marker, and waiting for one it never promised would hold this
// speaker to max-delay against a peer that is behaving correctly. It is settled
// on Established. A peer whose capability carries the Restart State bit is
// itself restarting and its own initial update is deferred, so it is excluded
// for the same reason.
func (h *updateDelayHold) trackLocked(p *Peer) {
	record := &updateDelayPeer{}
	h.tracked[p] = record

	nc := p.negotiated.Load()
	if nc == nil || nc.GracefulRestart == nil || nc.GracefulRestart.RestartState {
		record.settled = true
		return
	}

	families := nc.Families()
	if len(families) == 0 {
		// A session with no negotiated family owes no marker for any of them,
		// so there is nothing this peer can still send. Settled here rather
		// than left with an empty set, so no later membership test reads that
		// emptiness as a wait that can never end.
		record.settled = true
		return
	}
	record.owed = make(map[family.Family]struct{}, len(families))
	for _, fam := range families {
		record.owed[fam] = struct{}{}
	}
}

// peerEndOfRIB records the End-of-RIB marker this peer sent FOR ONE FAMILY, and
// meets the rule of the hold when that was the last family an expected peer owed.
//
// fam is what the marker itself names (WireUpdate.IsEOR), not a count. RFC 4724
// Section 4.1 defers "for an address family", so a second marker for a family
// already struck off changes nothing, and a marker for a family this session
// never negotiated settles nothing.
//
// Called from the reactor's inbound decode (reactor_notify.go), beside the
// peer's own EOR counter, so the hold cannot disagree with those counters about
// what arrived. The plugin server decodes the marker a second time for its own
// `eor` event (server/events.go, onMessageReceived and onMessageBatchReceived);
// that decode feeds subscribers and never reaches this hold.
//
// A peer nothing is tracking (not expected, or not currently Established) is
// ignored: the marker is real, but no release condition is measured over it.
//
// ORDERING. trackLocked runs before this can, and one goroutine is what
// guarantees it. Both the KEEPALIVE that establishes the session and the UPDATE
// carrying a marker are read by the session's own read loop, in wire order
// (processMessage, session_read.go), which calls onMessageReceived
// SYNCHRONOUSLY and then fires the corresponding KEEPALIVE or UPDATE FSM event.
// The FSM's callback contract completes the Established callback before Event
// returns in the uncontended case (fsm.go, SetCallback), so startInitialRoutes
// and trackLocked have run before the loop reads the next message. A marker
// cannot precede the KEEPALIVE that establishes the session, so it cannot
// precede the tracking.
//
// The FSM names one exception: a transition racing another goroutine's
// transition may run its callback ordered-async on the draining goroutine. A
// marker arriving inside that window finds no record and is dropped, this peer
// never settles, and the hold runs to max-delay. That is the safe direction --
// a hold held too long, never one released early -- and max-delay is the bound
// that makes it safe. Recorded here rather than defended against, because
// remembering markers for peers nothing tracks costs a second map that every
// ordinary session would pay for.
func (h *updateDelayHold) peerEndOfRIB(p *Peer, fam family.Family) {
	h.mu.Lock()

	if !h.armed || h.released {
		h.mu.Unlock()
		return
	}

	record, tracked := h.tracked[p]
	if !tracked || record.settled {
		h.mu.Unlock()
		return
	}

	if _, owed := record.owed[fam]; !owed {
		// Either a duplicate for a family already struck off, or a family this
		// session never negotiated. Neither is progress toward convergence.
		h.mu.Unlock()
		return
	}
	delete(record.owed, fam)
	if len(record.owed) > 0 {
		h.mu.Unlock()
		return
	}
	record.settled = true

	peers := h.releaseIfConvergedLocked()
	h.mu.Unlock()
	runHeldInitialUpdates(peers)
}

// peerDown drops this peer out of the hold when it leaves Established.
//
// Without it the release condition would read "has been Established", and a peer
// that came up and dropped again would keep counting toward convergence while
// the wire it was counted for is gone. Its initial routing update is dropped
// too: the ended session's start latch would refuse it anyway, and holding a
// dead peer in the release set makes the log line's peer count a lie. The peer-up
// that the hold kept is not lost: the end of the session delivers it before the
// down, because the plugins got the UPDATEs of this session (settlePeerUp).
func (h *updateDelayHold) peerDown(p *Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if !h.runningLocked() {
		return
	}
	h.forgetLocked(p)
}

// release ends the hold for the named reason, whether or not its rule was met or
// the routes are selected, runs every held peer's initial routing update, and
// reports whether this call ended it. It is idempotent: a second call after the
// hold has ended finds released set and does nothing, so the deadlines, the
// convergence test and the report of the selection can race without producing two
// initial updates for one peer.
//
// A release requested after the reactor's context is done is refused. Shutdown
// stops the WAIT; it does not advertise.
func (h *updateDelayHold) release(reason updateDelayReleaseReason) bool {
	h.mu.Lock()
	if !h.endableLocked() {
		h.mu.Unlock()
		return false
	}
	peers := h.releaseLocked(reason)
	h.mu.Unlock()
	runHeldInitialUpdates(peers)
	return true
}

// releaseIfAnyHeld ends the hold when at least one peer is held, and does
// nothing when none is. It is the establish-wait deadline's callback.
//
// The guard is that deadline's whole meaning: the operator asked to wait for
// peers to come up, so a deadline that arrives with no peer up has nothing to
// release ON. Releasing on an empty set would turn establish-wait into a plain
// shorter max-delay and would advertise before the first neighbor answered,
// which is the churn the feature exists to remove.
func (h *updateDelayHold) releaseIfAnyHeld() {
	h.mu.Lock()
	if !h.endableLocked() {
		h.mu.Unlock()
		return
	}
	if len(h.held) == 0 {
		reactorLogger().Info("update-delay establish-wait expired with no peer established: holding until max-delay",
			"max-delay", h.settings.MaxDelay)
		h.mu.Unlock()
		return
	}
	peers := h.releaseLocked(updateDelayEstablishWait)
	h.mu.Unlock()
	runHeldInitialUpdates(peers)
}

// releaseIfConvergedLocked meets the rule of the hold when every expected peer has
// finished its initial routing update to this speaker (meetRuleLocked). The caller
// MUST hold h.mu and MUST run the returned peers after it drops the lock.
//
// An EMPTY expected set never converges. "Every expected peer is settled" is
// true of an empty set, so a hold armed on a config with no statically
// configured peers would release the instant its first dynamic session
// established and report that it converged. The emptiness is refused HERE,
// where the arithmetic is, rather than at arm time, so a config that declares
// only dynamic groups still gets a hold, bounded by its two timers
// (ai/rules/principles.md).
//
// It carries the shutdown guard too, and that is not decoration: this is the one
// release path an EXTERNAL event drives. An End-of-RIB arriving after the
// reactor's context is canceled would otherwise release the hold and spawn the
// initial routing update for every held peer, onto a wire that is closing, which
// is exactly what this type's own comment says a shutdown must not do. The
// deadlines are timers this hold owns; this one is a peer's message.
//
// Returns the held updates to run, nil when nothing was released. It returned a
// second bool nobody read.
func (h *updateDelayHold) releaseIfConvergedLocked() []heldInitialUpdate {
	if h.stoppingLocked() {
		return nil
	}
	if len(h.expected) == 0 {
		return nil
	}
	if h.settledCountLocked() < len(h.expected) {
		return nil
	}
	return h.meetRuleLocked(updateDelayConverged)
}

// heldInitialUpdate is one initial routing update the hold owed: the peer, the
// session that asked for it, and (when deferred from startEstablishedSession)
// its open peer-up delivery to complete once the hold releases.
type heldInitialUpdate struct {
	peer     *Peer
	session  *Session
	delivery *peerUpDelivery
}

// releaseLocked marks the hold ended, stops its timers, and returns the
// initial routing updates it owed. The caller MUST hold h.mu and MUST run the
// returned updates after it drops the lock.
//
// The set is handed back rather than used here because sendInitialRoutes takes
// p.mu and p.staticMu and can block on the wire; holding h.mu across it would
// stall every other peer's Established transition behind one slow socket.
func (h *updateDelayHold) releaseLocked(reason updateDelayReleaseReason) []heldInitialUpdate {
	if reason == updateDelayNotReleased {
		panic("BUG: update-delay released with no reason")
	}

	h.released = true
	h.reason = reason
	if h.maxDelay != nil {
		h.maxDelay.Stop()
	}
	if h.establishWait != nil {
		h.establishWait.Stop()
	}
	if h.selectionLimit != nil {
		h.selectionLimit.Stop()
	}

	updates := make([]heldInitialUpdate, 0, len(h.held))
	for _, entry := range h.held {
		updates = append(updates, entry)
	}

	// The counts are FROZEN into the final report before the maps go, so
	// `show bgp update-delay` on a released hold answers the numbers that were
	// true when it released. Reading them from the maps afterwards printed
	// `reason=converged` beside `peers-converged=0`, two fields of one record
	// contradicting each other.
	h.finalExpected = len(h.expected)
	h.finalHeld = len(updates)
	h.finalConverged = h.settledCountLocked()

	reactorLogger().Info("update-delay released: the initial routing update runs now",
		"reason", reason.String(),
		"peers", h.finalHeld,
		"expected", h.finalExpected,
		"network-instance", metricInstanceLabel(h.instance))

	// Every map goes. Each holds a *Peer for every peer this startup began with,
	// and a hold that has released will never read one again; keeping them
	// pinned every peer the daemon started for the reactor's whole lifetime.
	h.held = nil
	h.tracked = nil
	h.expected = nil
	h.atStart = nil

	return updates
}

// settledCountLocked is how many expected peers have finished their initial
// routing update. The caller MUST hold h.mu.
func (h *updateDelayHold) settledCountLocked() int {
	settled := 0
	for _, p := range h.expected {
		if record := h.tracked[p]; record != nil && record.settled {
			settled++
		}
	}
	return settled
}

// stoppingLocked reports whether the reactor's context is done. The caller MUST
// hold h.mu.
func (h *updateDelayHold) stoppingLocked() bool {
	return h.ctx != nil && h.ctx.Err() != nil
}

// runHeldInitialUpdates starts the initial routing update the hold owed for each
// held session, through that session's start latch, exactly as the unheld path
// starts it (Peer.startInitialRoutes). When a session's peer-up notification
// was deferred with the hold (update.delivery != nil), it also runs
// announceEstablished on a one-time startup-release goroutine beside
// runInitialSync so any plugin peer-up replay joins after the initial-sync gate
// can open and precedes End-of-RIB (RFC 4724 Section 4.1).
//
// A session that ended while it was held is refused by its start latch
// (Session.endInitialSync moved it to ended): neither its sync nor its
// deferred peer-up notification runs here. The end of the session settles that
// notification (Peer.settlePeerUp).
func runHeldInitialUpdates(held []heldInitialUpdate) {
	for _, update := range held {
		if update.delivery == nil {
			update.peer.spawnInitialSync(update.session)
			continue
		}
		if !update.session.claimInitialSyncStart() {
			update.delivery.finish()
			continue
		}
		go update.peer.runInitialSync(update.session)                          // goroutine-lifecycle: per-session lifecycle, not per-event
		go runHeldPeerUpDelivery(update.peer, update.session, update.delivery) // goroutine-lifecycle: one-time update-delay startup release
	}
}

// runHeldPeerUpDelivery delivers a held session's peer-up notification once the
// startup convergence hold has released and the session's initial sync is
// running. Finishing delivery unblocks sendInitialRoutes' End-of-RIB phase.
//
// The session can end at any moment here, and this asks nothing about it: a check
// is out of date when the delivery starts. The claim decides instead
// (deliverPeerUp). When it is won, the end of the session waits for this delivery
// before it tells the plugins down. When it is lost, the end of the session
// settled the up itself.
func runHeldPeerUpDelivery(p *Peer, session *Session, delivery *peerUpDelivery) {
	p.mu.RLock()
	reactor := p.reactor
	p.mu.RUnlock()
	if reactor == nil {
		delivery.finish()
		return
	}
	p.deliverPeerUp(reactor, session, delivery)
}

// UpdateDelayStatus reports the startup convergence hold for `show bgp
// update-delay` (internal/component/bgp/plugins/cmd/peer). It is the
// plugin.ReactorIntrospector half of the feature.
//
// A nil config answers "not configured" rather than panicking. Reactor.New
// always sets one, so this arm is unreachable from the daemon; it is here
// because the caller is a CLI handler, and an operator asking a diagnostic
// question must never be the thing that takes the process down.
func (r *Reactor) UpdateDelayStatus() plugin.UpdateDelayStatus {
	var settings UpdateDelay
	if r.config != nil {
		settings = r.config.UpdateDelay
	}
	return r.updateDelay.report(settings)
}

// UpdateDelayStatusInInstance reports the startup convergence hold scoped to
// networkInstance ("" or "default" = default instance).
func (r *Reactor) UpdateDelayStatusInInstance(networkInstance string) plugin.UpdateDelayStatus {
	inst := canonicalInstance(networkInstance)
	if inst == "" {
		return r.UpdateDelayStatus()
	}
	r.mu.RLock()
	ic := r.instances[inst]
	var settings UpdateDelay
	if ic != nil {
		settings = ic.UpdateDelay
	}
	r.mu.RUnlock()
	if ic == nil {
		return (&updateDelayHold{}).report(UpdateDelay{})
	}
	return r.updateDelayOf(inst).report(settings)
}

// report renders the hold's state. settings is what the operator wrote. It gives
// the two bounds of an unarmed hold, which has none: a daemon that has parsed the
// leaves and not yet started its peers must still print what it will do. An armed
// hold reports the bounds it runs with, and whether the operator wrote them. A
// reload changes neither.
func (h *updateDelayHold) report(settings UpdateDelay) plugin.UpdateDelayStatus {
	h.mu.Lock()
	defer h.mu.Unlock()

	bounds := settings
	configured := settings.Enabled()
	if h.armed {
		bounds = h.settings
		configured = !h.byDefault
	}
	out := plugin.UpdateDelayStatus{
		Configured:           configured,
		MaxDelayByDefault:    h.byDefault,
		MaxDelaySeconds:      int(bounds.MaxDelay / time.Second),
		EstablishWaitSeconds: int(bounds.EstablishWait / time.Second),
		Holding:              h.armed && !h.released,
		Released:             h.released,
		Reason:               h.reason.String(),
	}
	if h.released {
		// The maps are gone. releaseLocked froze the three counts as they stood
		// at the release, which is the only moment they describe.
		out.ExpectedPeers = h.finalExpected
		out.PeersHeld = h.finalHeld
		out.PeersConverged = h.finalConverged
		return out
	}
	out.ExpectedPeers = len(h.expected)
	out.PeersHeld = len(h.held)
	out.PeersConverged = h.settledCountLocked()
	return out
}

// startInitialRoutes starts this peer's initial routing update, or hands it to
// the startup convergence hold.
//
// It is the ONE door onto sendInitialRoutes for an establishing peer. The FSM
// callback calls it, through Peer.startEstablishedSession and before it notifies
// the plugins, in place of the bare spawn it used to make (peer_run.go), so
// the hold cannot be bypassed by a second establishment path: a path that
// spawned the goroutine itself would advertise from under a hold that believes
// it owns the peer.
//
// A reactor-less peer (a unit test that builds a Peer with no reactor) takes the
// unheld path, because there is no hold to ask. p.reactor is read WITHOUT p.mu,
// like every other reader of it (peer_run.go, wakeForwardOverflow).
//
// session is the session that reached Established. Both routes start its sync
// through its start latch (spawnInitialSync), so the FSM callback and a hold
// release that both reach one session start one goroutine between them.
func (p *Peer) startInitialRoutes(session *Session) {
	r := p.reactor
	if r != nil && r.updateDelayOf(p.networkInstance()).holdInitialUpdate(p, session) {
		return
	}
	p.spawnInitialSync(session)
}

// holdOrStartInitialRoutes hands session and its open peer-up delivery to the
// startup convergence hold when armed, or starts session's initial sync at
// once. Returns true ONLY when the hold kept ownership of session and delivery
// until a later release (caller must not finish delivery or announce
// Established). Returns false when the initial sync has already started and
// the caller owns finishing delivery and calling announceEstablished.
func (p *Peer) holdOrStartInitialRoutes(session *Session, delivery *peerUpDelivery) bool {
	r := p.reactor
	if r != nil {
		owned, stillHeld := r.updateDelayOf(p.networkInstance()).holdInitialUpdateWithDelivery(p, session, delivery)
		if owned {
			return stillHeld
		}
	}
	p.spawnInitialSync(session)
	return false
}

// initialRoutesHeld reports whether the startup convergence hold keeps this peer's
// initial routing update now. It takes p.mu and the lock of the hold one after the
// other and never nests them, so the caller MUST hold neither.
func (p *Peer) initialRoutesHeld() bool {
	r := p.reactor
	if r == nil {
		return false
	}
	return r.updateDelayOf(p.networkInstance()).holds(p)
}

// updateDelayPeerDown tells the startup convergence hold this peer has left
// Established. A no-op when no hold is armed, and on a reactor-less peer.
func (p *Peer) updateDelayPeerDown() {
	r := p.reactor
	if r == nil {
		return
	}
	r.updateDelayOf(p.networkInstance()).peerDown(p)
}

// updateDelayEndOfRIB tells the startup convergence hold this peer sent the
// End-of-RIB marker for fam. A no-op when no hold is armed.
//
// The FAMILY travels, not a count. RFC 4724 Section 4.1 defers "for an address
// family", so the hold strikes that family off the set this peer owes; a second
// marker for it, or one for a family the session never negotiated, changes
// nothing.
func (p *Peer) updateDelayEndOfRIB(fam family.Family) {
	r := p.reactor
	if r == nil {
		return
	}
	r.updateDelayOf(p.networkInstance()).peerEndOfRIB(p, fam)
}
