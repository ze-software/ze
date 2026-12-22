// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Related: session_filter_wait.go -- how a held connection ends its wait
// Related: peer_readiness.go -- the questions to the plugins, and the wait between two cycles
// Related: peer_wait_test.go -- peerWait, the peer these tests run

package reactor

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// awaitAnswering waits until Run is the one that waits for the filters of
// session, which received the neighbor's OPEN.
func awaitAnswering(t *testing.T, session *Session) {
	t.Helper()
	select {
	case <-session.filterHold.done:
	case <-time.After(peerWaitBound):
		t.Fatal("the wait before the OPEN did not end")
	}
}

// requireCease reads a Cease with subcode.
func requireCease(t *testing.T, far net.Conn, subcode uint8) {
	t.Helper()
	got := delayOpenReadType(t, far, 3)
	assert.Equal(t, []byte{byte(message.NotifyCease), subcode}, got[message.HeaderLen:message.HeaderLen+2])
}

// commitImport answers a commit that changes the import chain alone.
func (w *peerWait) commitImport(t *testing.T, refs ...routepolicy.Ref) func() error {
	t.Helper()
	next := *w.peer.Settings()
	next.ImportPolicy = compiledPolicy(t, refs...)
	return func() error {
		return w.peer.applyHotSwappableSettings(&next, func(dst, src *PeerSettings) { dst.ImportPolicy = src.ImportPolicy })
	}
}

// TestPeerWaitStopSendsCease stops the daemon while a peer waits after its OPEN.
//
// VALIDATES: AC-10: Reactor.stop seals the session first and notifies later. The
// connection stays open in between, and then carries Cease, Administrative
// Shutdown (RFC 4486 Section 4).
// PREVENTS: Run closing the connection as soon as the seal ends its wait, which
// cuts the NOTIFICATION off.
func TestPeerWaitStopSendsCease(t *testing.T) {
	w := startPeerWait(t)
	far := w.connect(t)
	delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
	awaitAnswering(t, w.awaitHeld(t, nil, true))

	w.peer.sealSession()
	delayOpenNoBytes(t, far)
	notified := make(chan struct{})
	go func() {
		defer close(notified)
		w.peer.shutdownNotify()
	}()
	requireCease(t, far, message.NotifyCeaseAdminShutdown)
	<-notified
}

// TestTeardownReasonPrecedesCancel ends a session and reads its close reason at
// the instant its context is canceled.
//
// VALIDATES: the reason is ErrTeardown by then, which owes no backoff.
// PREVENTS: a session that waits on that context and wakes to find no reason.
func TestTeardownReasonPrecedesCancel(t *testing.T) {
	s := NewSession(NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	cancel := s.sessionCancel
	var atCancel error
	s.sessionCancel = func() {
		if atCancel == nil {
			atCancel = s.endReason()
		}
		cancel()
	}
	s.beginTeardown(fsm.EventManualStop)
	assert.ErrorIs(t, atCancel, ErrTeardown)
}

// TestPeerWaitExpiryOwesNoBackoff lets the bound of a wait pass on a peer whose
// reconnect delay is an hour.
//
// VALIDATES: the run loop asks its filters again at once, with no clock moved.
// PREVENTS: a peer that stays down for a backoff after each wait that expired.
func TestPeerWaitExpiryOwesNoBackoff(t *testing.T) {
	w := startPeerWait(t)
	far := w.connect(t)
	delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
	awaitAnswering(t, w.awaitHeld(t, nil, true))
	// The run loop, the connection, and the connection with its OPEN.
	require.Eventually(t, func() bool { return len(w.source.questions()) == 3 }, peerWaitBound, time.Millisecond)

	w.clock.Add(filterHoldMax)
	requireSilentClose(t, far)
	require.Eventually(t, func() bool { return len(w.source.questions()) == 4 }, peerWaitBound, time.Millisecond)
	awaitPeerState(t, w.peer, PeerStateIdleHold)
	w.peer.mu.RLock()
	defer w.peer.mu.RUnlock()
	assert.Zero(t, w.peer.retryWait.deadline)
}

// TestPeerWaitCommitAddsFilter commits an import filter while the session with
// no filter is in each state that follows Ze's OPEN.
//
// VALIDATES: AC-8: the commit ends no session. Below Established, the filter is
// asked at the neighbor's KEEPALIVE: the session ends with Cease, Other
// Configuration Change when the filter has no data, and the peer then waits. It
// establishes when the filter has its data. An Established session stays either
// way, with no question asked.
// PREVENTS: a session that comes up with nothing to judge its routes, and a
// commit that resets one that is up.
func TestPeerWaitCommitAddsFilter(t *testing.T) {
	for _, state := range []fsm.State{fsm.StateOpenSent, fsm.StateOpenConfirm, fsm.StateEstablished} {
		for name, answer := range map[string]rpc.PeerReadyAnswer{"no data": rpc.PeerReadyWait, "data stored": rpc.PeerReadyStart} {
			t.Run(state.String()+"/"+name, func(t *testing.T) {
				w := startPeerWait(t, func(settings *PeerSettings, _ *Reactor, source *scriptedReadiness) {
					settings.ImportPolicy = compiledPolicy(t)
					source.answer(answer, false)
				})
				far := w.connect(t)
				delayOpenReadType(t, far, 1)
				session := w.peer.currentSession()
				require.NotNil(t, session)
				if state != fsm.StateOpenSent {
					delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
					delayOpenReadType(t, far, 4)
				}
				if state == fsm.StateEstablished {
					delayOpenWrite(t, far, &message.Keepalive{})
					go io.Copy(io.Discard, far) //nolint:errcheck // ends with the connection
				}
				delayOpenAwait(t, func() bool { return session.State() == state })
				require.Empty(t, w.source.questions())

				require.NoError(t, w.commitImport(t, routepolicy.Ref{Name: "lists:import"})())
				w.awaitRecheckPass(t)
				assert.Same(t, session, w.peer.currentSession())
				assert.False(t, session.tearingDown.Load())
				assert.Equal(t, state, session.State())
				assert.Empty(t, w.source.questions())
				if state == fsm.StateEstablished {
					return
				}

				if state == fsm.StateOpenSent {
					delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
					delayOpenReadType(t, far, 4)
				}
				delayOpenWrite(t, far, &message.Keepalive{})
				if answer == rpc.PeerReadyWait {
					// RFC 4486 Section 4
					requireCease(t, far, message.NotifyCeaseOtherConfigChange)
					w.requireReason(t)
					return
				}
				go io.Copy(io.Discard, far) //nolint:errcheck // ends with the connection
				delayOpenAwait(t, func() bool { return session.State() == fsm.StateEstablished })
				assert.Same(t, session, w.peer.currentSession())
				assert.Len(t, w.source.questions(), 1)
			})
		}
	}
}

// TestPeerWaitReasonEndsAtEstablished removes the filter by a commit that lands
// after the run loop took the neighbor's connection and before the connection
// decides whether to hold its OPEN.
//
// VALIDATES: that connection sends its OPEN with no clock moved, and an
// Established peer reports no wait, in show bgp peer and to show doctor.
// PREVENTS: filter-data-wait shown for as long as the session is up.
func TestPeerWaitReasonEndsAtEstablished(t *testing.T) {
	w := startPeerWait(t)
	w.requireReason(t)
	commit := w.commitImport(t)
	committed := make(chan error, 1)
	w.source.mu.Lock()
	w.source.onDeclared = func() { committed <- commit() }
	w.source.mu.Unlock()

	far := w.connect(t)
	delayOpenReadType(t, far, 1)
	require.NoError(t, <-committed)
	delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
	delayOpenReadType(t, far, 4)
	delayOpenWrite(t, far, &message.Keepalive{})
	go io.Copy(io.Discard, far) //nolint:errcheck // ends with the connection
	awaitPeerState(t, w.peer, PeerStateEstablished)

	assert.NotEqual(t, plugin.PeerStateReasonFilterDataWait, onlyPeerReason(t, peerReasonAdapter(w.peer)).StateReason)
	w.peer.mu.RLock()
	defer w.peer.mu.RUnlock()
	assert.Empty(t, w.peer.filterWait)
	assert.Zero(t, w.peer.filterHeld)
}

// afterWait is one After call of a peer, which the test ends through fire.
type afterWait struct {
	length time.Duration
	fire   chan time.Time
}

// afterClock is a FakeClock whose After calls the test sees and ends one by one.
type afterClock struct {
	*sim.FakeClock
	waits chan afterWait
}

func (c afterClock) After(length time.Duration) <-chan time.Time {
	wait := afterWait{length: length, fire: make(chan time.Time, 1)}
	c.waits <- wait
	return wait.fire
}

func (c afterClock) next(t *testing.T) afterWait {
	t.Helper()
	select {
	case wait := <-c.waits:
		return wait
	case <-time.After(peerWaitBound):
		t.Fatal("the peer began no further wait")
		return afterWait{}
	}
}

// TestPeerRetryWaitAsksOn closes the neighbor's end of a held connection before
// its OPEN, so that the peer enters the wait of its ConnectRetryTimer.
//
// VALIDATES: AC-9: the peer still says it waits for the filter, asks every 10
// seconds, and starts as soon as a notice finds the data stored, while the retry
// wait has not run out.
// PREVENTS: a peer that asks nothing for up to 120 seconds after a neighbor gave
// up, and shows no reason meanwhile.
func TestPeerRetryWaitAsksOn(t *testing.T) {
	w := newPeerWait(t)
	clk := afterClock{FakeClock: w.clock, waits: make(chan afterWait, 64)}
	w.peer.SetClock(clk)
	t.Cleanup(startAndStop(t, w.peer))
	require.Equal(t, filterDataAskInterval, clk.next(t).length, "the run loop")
	far := w.connect(t)
	w.awaitHeld(t, nil, false)
	require.Equal(t, filterDataAskInterval, clk.next(t).length, "the connection")

	require.NoError(t, far.Close())
	require.Greater(t, clk.next(t).length, filterDataAskInterval, "the retry wait")
	again := clk.next(t)
	require.Equal(t, filterDataAskInterval, again.length, "the question during the retry wait")
	w.requireReason(t)
	awaitPeerState(t, w.peer, PeerStateIdleHold)
	w.awaitHeldSince(t)

	asked := len(w.source.questions())
	again.fire <- time.Time{}
	require.Equal(t, filterDataAskInterval, clk.next(t).length)
	require.Len(t, w.source.questions(), asked+1)
	require.Nil(t, w.peer.currentSession(), "the retry wait goes on")

	w.ready()
	delayOpenAwait(t, func() bool { return w.peer.currentSession() != nil })
}

// TestPeerRetryWaitUnheldReadsNoNotice runs the retry wait of a peer no plugin
// holds back, with a notice pending.
//
// VALIDATES: the wait lasts its whole length, asks nothing and leaves the notice.
// PREVENTS: a notice that shortens the backoff of a peer that waits for nothing.
func TestPeerRetryWaitUnheldReadsNoNotice(t *testing.T) {
	w := newPeerWait(t)
	w.peer.ctx = t.Context()
	w.source.answer(rpc.PeerReadyStart, false)
	w.peer.wakeReadiness()
	// select picks at random between two ready channels, so one pass proves little.
	for range 32 {
		elapsed := make(chan time.Time, 1)
		elapsed <- time.Time{}
		require.Equal(t, retryElapsed, w.peer.awaitRetry(elapsed))
	}
	assert.Len(t, w.peer.readinessWake, 1)
	assert.Empty(t, w.source.questions())
}

// TestPeerWaitCandidateOfferChanged changes what a plugin offers while a second
// connection waits beside the first, and sends its OPEN.
//
// VALIDATES: the second connection closes with no message.
// PREVENTS: a Cease, Connection Rejected that tells a waiting neighbor it did
// wrong.
func TestPeerWaitCandidateOfferChanged(t *testing.T) {
	store := &pluginStore{}
	store.set(roleCapability(0))
	w := startPeerWait(t, func(_ *PeerSettings, r *Reactor, _ *scriptedReadiness) { r.pluginCapabilitySeam = store.get })
	w.connect(t)
	w.awaitHeld(t, nil, false)
	far := w.connect(t)
	delayOpenAwait(t, func() bool {
		w.peer.mu.RLock()
		candidate, ok := w.peer.pending.(*incomingCandidate)
		w.peer.mu.RUnlock()
		if !ok {
			return false
		}
		candidate.session.openMu.Lock()
		defer candidate.session.unlockOpen()
		return candidate.session.filterHoldActiveLocked()
	})

	store.set(roleCapability(3))
	open := delayOpenRemote(peerWaitFirstID)
	open.OptionalParams = []byte{2, 3, 9, 1, 3} // Capabilities: code 9, value 3
	delayOpenWrite(t, far, open)
	requireSilentClose(t, far)
}

// awaitHeldCandidate answers the second connection of the peer, once it holds
// its OPEN beside the first.
func (w *peerWait) awaitHeldCandidate(t *testing.T) *incomingCandidate {
	t.Helper()
	var held *incomingCandidate
	delayOpenAwait(t, func() bool {
		w.peer.mu.RLock()
		candidate, ok := w.peer.pending.(*incomingCandidate)
		w.peer.mu.RUnlock()
		if !ok {
			return false
		}
		candidate.session.openMu.Lock()
		defer candidate.session.unlockOpen()
		held = candidate
		return candidate.session.filterHoldActiveLocked()
	})
	return held
}

// TestPeerWaitReloadedOfferChanged runs the check a reload makes of each
// connection, after a plugin changed what it offers, while the peer's session
// and a second connection beside it wait.
//
// VALIDATES: both close with no message, for a reason that owes no backoff.
// PREVENTS: a Cease to a neighbor that only waits for Ze's filter.
func TestPeerWaitReloadedOfferChanged(t *testing.T) {
	store := &pluginStore{}
	store.set(roleCapability(0))
	w := startPeerWait(t, func(_ *PeerSettings, r *Reactor, _ *scriptedReadiness) { r.pluginCapabilitySeam = store.get })
	current := w.connect(t)
	session := w.awaitHeld(t, nil, false)
	second := w.connect(t)
	candidate := w.awaitHeldCandidate(t)
	open := w.peer.snapshotOpenSessions()
	require.Len(t, open.sessions, 2)

	store.set(roleCapability(3))
	reconciled := make(chan struct{})
	go func() {
		defer close(reconciled)
		open.reconcilePluginOffers()
	}()
	requireSilentClose(t, current)
	requireSilentClose(t, second)
	<-reconciled
	assert.ErrorIs(t, session.endReason(), ErrTeardown)
	assert.ErrorIs(t, candidate.session.endReason(), ErrTeardown)
}

// TestPeerWaitAdoptedOfferChanged changes what a plugin offers between the
// collision a waiting connection won and its adoption.
//
// VALIDATES: it closes with no message, for a reason that owes no backoff.
// PREVENTS: the NOTIFICATION and the backoff of a refused connection.
func TestPeerWaitAdoptedOfferChanged(t *testing.T) {
	store := &pluginStore{}
	store.set(roleCapability(0))
	w := newPeerWait(t, func(_ *PeerSettings, r *Reactor, _ *scriptedReadiness) { r.pluginCapabilitySeam = store.get })
	session := w.peer.newIncomingSession()
	t.Cleanup(func() { session.closeConn(); session.stopSessionTimers() })
	require.NoError(t, session.startDamped())
	local, far := net.Pipe()
	t.Cleanup(func() { closeConnQuietly(far) })
	require.NoError(t, session.Accept(local))

	store.set(roleCapability(3))
	adopted := make(chan error, 1)
	go func() {
		session.openMu.Lock()
		defer session.unlockOpen()
		adopted <- session.selectNegotiationEpoch()
	}()
	requireSilentClose(t, far)
	assert.ErrorIs(t, <-adopted, ErrTeardown)
}

// TestPeerWaitDelayOpenExpiryHoldsOpen delivers the expiry of the DelayOpen timer
// to a session that waits.
//
// VALIDATES: no OPEN is sent and the wait goes on, before and after the peer's
// OPEN.
// PREVENTS: a timer callback that was already running when the timer was armed
// again starting an unfiltered session.
func TestPeerWaitDelayOpenExpiryHoldsOpen(t *testing.T) {
	for name, opened := range map[string]bool{"before the OPEN": false, "after the OPEN": true} {
		t.Run(name, func(t *testing.T) {
			w := startPeerWait(t)
			far := w.connect(t)
			if opened {
				delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
			}
			session := w.awaitHeld(t, nil, opened)
			expired := make(chan struct{})
			go func() {
				defer close(expired)
				session.delayOpenExpired()
			}()
			delayOpenNoBytes(t, far)
			<-expired
			assert.Same(t, session, w.awaitHeld(t, nil, opened))
		})
	}
}

// TestPeerWaitFilterThatHoldsNobody runs a peer whose import filter is a plugin's
// and declared no wait.
//
// VALIDATES: AC-6: a connection gets Ze's OPEN at once, though the plugin would
// answer no question about it.
// PREVENTS: every external filter holding connections back.
func TestPeerWaitFilterThatHoldsNobody(t *testing.T) {
	w := startPeerWait(t, func(_ *PeerSettings, _ *Reactor, source *scriptedReadiness) {
		source.free = true
		source.answer(rpc.PeerReadyStart, false)
	})
	awaitPeerState(t, w.peer, PeerStatePassive)
	w.source.answer(rpc.PeerReadyStart, true)
	delayOpenReadType(t, w.connect(t), 1)
	assert.Len(t, w.source.questions(), 1, "the run loop alone asked")
}
