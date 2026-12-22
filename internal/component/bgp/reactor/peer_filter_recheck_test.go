// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Related: peer_filter_recheck.go -- the worker under test
// Related: peer_wait_test.go -- peerWait, the peer these tests run
// Related: peer_readiness_test.go -- scriptedReadiness, which answers the questions

package reactor

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// gateNext keeps the next question unanswered until release. asked closes once a
// plugin has the question.
func (s *scriptedReadiness) gateNext() (asked <-chan struct{}, release func()) {
	received, gate := make(chan struct{}), make(chan struct{})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onAsked = func() {
		close(received)
		<-gate
	}
	return received, sync.OnceFunc(func() { close(gate) })
}

// bringTo opens a connection and drives its session to OpenSent or OpenConfirm.
func (w *peerWait) bringTo(t *testing.T, state fsm.State) (net.Conn, *Session) {
	t.Helper()
	far := w.connect(t)
	delayOpenReadType(t, far, 1)
	session := w.peer.currentSession()
	require.NotNil(t, session)
	if state == fsm.StateOpenConfirm {
		delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
		delayOpenReadType(t, far, 4)
	}
	delayOpenAwait(t, func() bool { return session.State() == state })
	return far, session
}

// awaitRecheckPass returns once the worker finished the pass it was in.
func (w *peerWait) awaitRecheckPass(t *testing.T) {
	t.Helper()
	w.peer.wakeRecheck()
	delayOpenAwait(t, func() bool { return len(w.peer.recheckWake) == 0 })
}

func (w *peerWait) reportedWait() filterHeld {
	w.peer.mu.RLock()
	defer w.peer.mu.RUnlock()
	return w.peer.filterHeld
}

func readySource(_ *PeerSettings, _ *Reactor, source *scriptedReadiness) {
	source.answer(rpc.PeerReadyStart, false)
}

// TestPeerCommitWaitsForNoPlugin commits an import filter whose plugin does not
// answer, while the session is in OpenConfirm.
//
// VALIDATES: the commit returns. The neighbor's KEEPALIVE is held until the
// answer, with the UPDATE behind it unread, and then brings the session up.
// PREVENTS: a commit that spends its apply budget on plugins, and a session that
// reaches Established before its filter was asked.
func TestPeerCommitWaitsForNoPlugin(t *testing.T) {
	w := startPeerWait(t, readySource, func(settings *PeerSettings, _ *Reactor, _ *scriptedReadiness) {
		settings.ImportPolicy = compiledPolicy(t)
	})
	far, session := w.bringTo(t, fsm.StateOpenConfirm)
	asked, release := w.source.gateNext()
	defer release()

	commit := w.commitImport(t, routepolicy.Ref{Name: "lists:import"})
	committed := make(chan struct{})
	var commitErr error
	go func() {
		defer close(committed)
		commitErr = commit()
	}()
	awaitSignal(t, committed, "the commit waits for a plugin's answer")
	require.NoError(t, commitErr)

	delayOpenWrite(t, far, &message.Keepalive{})
	awaitSignal(t, asked, "nothing asked the plugin about the connection")
	require.True(t, session.filterKeepalive.Load())
	_, err := far.Write(emptyUpdate())
	require.NoError(t, err)
	assert.Equal(t, fsm.StateOpenConfirm, session.State())

	go io.Copy(io.Discard, far) //nolint:errcheck // ends with the connection
	release()
	delayOpenAwait(t, func() bool { return session.State() == fsm.StateEstablished })
	// The second one is read after the UPDATE and the first one were handled.
	delayOpenWrite(t, far, &message.Keepalive{})
	delayOpenWrite(t, far, &message.Keepalive{})
	assert.Equal(t, fsm.StateEstablished, session.State())
	assert.False(t, session.tearingDown.Load())
	assert.False(t, session.filterKeepalive.Load())
}

// TestPeerRecheckLeavesEstablished brings the session up between the last question
// and its answer. The plugin declares meanwhile that its filter holds nobody back,
// so the neighbor's next KEEPALIVE has nothing to wait for.
//
// VALIDATES: a session that is Established when the answer is no stays up, and its
// read loop is not held any more.
// PREVENTS: a running session stopped for a missing list.
func TestPeerRecheckLeavesEstablished(t *testing.T) {
	w := startPeerWait(t, readySource)
	far, session := w.bringTo(t, fsm.StateOpenConfirm)
	w.source.answer(rpc.PeerReadyWait, false)
	asked, release := w.source.gateNext()
	defer release()

	go io.Copy(io.Discard, far) //nolint:errcheck // ends with the connection
	delayOpenWrite(t, far, &message.Keepalive{})
	awaitSignal(t, asked, "nothing asked the plugin about the connection")
	w.source.mu.Lock()
	w.source.free = true
	w.source.mu.Unlock()
	delayOpenWrite(t, far, &message.Keepalive{})
	delayOpenAwait(t, func() bool { return session.State() == fsm.StateEstablished })
	release()
	w.awaitRecheckPass(t)

	assert.Same(t, session, w.peer.currentSession())
	assert.Equal(t, fsm.StateEstablished, session.State())
	assert.False(t, session.tearingDown.Load())
	assert.False(t, session.filterKeepalive.Load())
}

// TestPeerRecheckCountsHoldDownFromNewUp serves the 80 s BFD hold-down of a
// strict-mode session, then holds the neighbor's KEEPALIVE for an import filter.
// OpenConfirm ignores BfdAdminDown and the BfdUp that follows it.
//
// VALIDATES: a BFD session that left Up during the filter's hold owes the interval
// from its new Up, and one that stayed Up owes nothing. The end of the new
// interval asks the filter once more, because its data can be gone by then.
// PREVENTS: a session that establishes on an interval served before BFD left Up,
// or on an answer from before that interval.
// MUTATION: keep bfdHoldDownObserved in holdKeepaliveForFilterLocked.
func TestPeerRecheckCountsHoldDownFromNewUp(t *testing.T) {
	for _, path := range holdDownPaths {
		for _, flap := range []bool{true, false} {
			name := path.name + "/bfd-stays-up"
			if flap {
				name = path.name + "/bfd-comes-back"
			}
			t.Run(name, func(t *testing.T) {
				f := newHoldDownFixture(t, path.early, true)
				asks := 0
				f.session.filterMustAnswer = func() bool { return true }
				f.session.filterAsk = func() { asks++ }
				f.clock.Add(80 * time.Second) // t=80, the end of the hold-down.
				require.Equal(t, fsm.StateOpenConfirm, f.session.State())
				require.True(t, f.session.filterKeepalive.Load(), "the filter holds the KEEPALIVE")
				require.Equal(t, 1, asks)
				require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())

				f.clock.Add(10 * time.Second) // t=90.
				if flap {
					f.bfd, f.since = api.StateAdminDown, f.clock.Now()
					require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdAdminDown))
				}
				f.clock.Add(10 * time.Second) // t=100.
				if flap {
					f.bfd, f.since = api.StateUp, f.clock.Now()
					require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
				}
				f.clock.Add(10 * time.Second) // t=110.
				require.True(t, f.session.resumeAfterRecheck(func() bool { return true }))
				require.Equal(t, 1, asks)
				if !flap {
					require.Equal(t, fsm.StateEstablished, f.session.State())
					require.False(t, f.session.bfdHoldsReader())
					return
				}
				requireHeldInOpenConfirm(t, f, "BFD has been Up for 10 s of the 80 s")
				f.clock.Add(69 * time.Second) // t=179.
				requireHeldInOpenConfirm(t, f, "BFD has been Up for 79 s of the 80 s")
				require.True(t, f.session.bfdHoldsReader())
				f.clock.Add(time.Second) // t=180.
				require.Equal(t, fsm.StateOpenConfirm, f.session.State())
				require.True(t, f.session.filterKeepalive.Load())
				require.Equal(t, 2, asks, "the end of the new interval asks again")
				require.True(t, f.session.resumeAfterRecheck(func() bool { return true }))
				require.Equal(t, fsm.StateEstablished, f.session.State())
				require.False(t, f.session.bfdHoldsReader())
			})
		}
	}
}

// TestPeerWaitExpiryBeforeRun lets the bound of a wait pass after the connection
// was accepted and before the run loop takes it.
//
// VALIDATES: each entry of the run loop answers ErrTeardown, which owes no
// backoff.
// PREVENTS: ErrNotConnected, which makes the peer sit out a backoff.
func TestPeerWaitExpiryBeforeRun(t *testing.T) {
	accept := func(t *testing.T, session *Session) {
		t.Helper()
		t.Cleanup(func() { session.closeConn(); session.stopSessionTimers() })
		require.NoError(t, session.startDamped())
		local, far := net.Pipe()
		t.Cleanup(func() { closeConnQuietly(far) })
		require.NoError(t, session.Accept(local))
	}
	t.Run("adopted", func(t *testing.T) {
		w := newPeerWait(t)
		session := w.peer.newIncomingSession()
		accept(t, session)
		w.clock.Add(openWaitTime())
		err := session.adoptIncoming(func(_, _ fsm.State, _ fsm.Event) {}, &sessionLeave{}, false)
		require.ErrorIs(t, err, ErrTeardown)
		session.openMu.Lock()
		defer session.unlockOpen()
		assert.ErrorIs(t, session.selectedOpenReady(), ErrTeardown)
	})
	t.Run("its OPEN answered", func(t *testing.T) {
		w := newPeerWait(t)
		session := w.peer.newSession()
		accept(t, session)
		require.NoError(t, session.processOpen(delayOpenRemote(peerWaitFirstID)))
		w.clock.Add(filterHoldMax)
		assert.ErrorIs(t, session.answerPendingOpen(), ErrTeardown)
	})
}

// TestPeerWaitReportSpansCommits commits to a peer that waits, first the chain it
// already runs, then another one.
//
// VALIDATES: the minute of show doctor goes on over the first commit and starts
// again at the second.
// PREVENTS: a peer that is never reported because its configuration is reloaded.
func TestPeerWaitReportSpansCommits(t *testing.T) {
	w := startPeerWait(t)
	w.awaitHeldSince(t)
	first := w.reportedWait().since
	w.clock.Add(time.Second)

	asked := len(w.source.questions())
	require.NoError(t, w.commitImport(t, routepolicy.Ref{Name: "lists:import"})())
	assert.Equal(t, first, w.reportedWait().since)
	delayOpenAwait(t, func() bool { return len(w.source.questions()) > asked })

	require.NoError(t, w.commitImport(t, routepolicy.Ref{Name: "lists:other"})())
	delayOpenAwait(t, func() bool { return w.reportedWait().since.After(first) })
}

// TestPeerWaitReportEndsForDepartedMember stores the data of a listen-range member
// that waited, left, and does not come back.
//
// VALIDATES: the plugin's notice leads to a question with the AS number of the
// member's last OPEN, and the show doctor row goes.
// PREVENTS: a row that stays for as long as the member is away.
func TestPeerWaitReportEndsForDepartedMember(t *testing.T) {
	w := startPeerWait(t, listenRangeWait(t))
	r := w.addPeer(t)
	far := w.connect(t)
	delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
	session := w.awaitHeld(t, nil, true)
	delayOpenAwait(t, func() bool { return w.reportedWait().remoteAS == 65001 })
	w.clock.Add(filterHoldMax)
	requireSilentClose(t, far)
	delayOpenAwait(t, func() bool { return w.peer.currentSession() != session })
	w.clock.Add(filterWaitReportAfter)
	_, reported := w.peer.filterWaitFinding(w.peer.Settings())
	require.True(t, reported)

	w.source.answer(rpc.PeerReadyStart, false)
	r.onPeerReadinessChanged(bgpevents.PeerReadinessChanged{Peers: []string{"edge1"}})
	delayOpenAwait(t, func() bool {
		_, still := w.peer.filterWaitFinding(w.peer.Settings())
		return !still
	})
	questions := w.source.questions()
	assert.Equal(t, uint32(65001), questions[len(questions)-1].RemoteAS)
}

// TestPeerDisableEndsHeldCandidate disables a peer while a second connection waits
// beside its session.
//
// VALIDATES: both get Cease, Administrative Shutdown at once, with no clock moved,
// and the slot of the second one is free.
// PREVENTS: a disabled peer that keeps a connection open for the whole wait.
func TestPeerDisableEndsHeldCandidate(t *testing.T) {
	w := startPeerWait(t)
	first := w.connect(t)
	w.awaitHeld(t, nil, false)
	second := w.connect(t)
	w.awaitHeldCandidate(t)

	disabled := make(chan error, 1)
	go func() { disabled <- w.peer.Disable("maintenance") }()
	// RFC 4486 Section 4
	requireCease(t, second, message.NotifyCeaseAdminShutdown)
	requireCease(t, first, message.NotifyCeaseAdminShutdown)
	require.NoError(t, <-disabled)
	delayOpenAwait(t, func() bool {
		w.peer.mu.RLock()
		defer w.peer.mu.RUnlock()
		return w.peer.pending == nil
	})
}

// TestPeerDisableEndsCandidateHoldingKeepalive disables a peer whose second
// connection is in OpenConfirm. The neighbor's KEEPALIVE arrives on it before the
// Disable, or while the Disable is ending the peer's own session.
//
// VALIDATES: each connection gets one Cease, Administrative Shutdown and closes,
// with no clock moved, and the slot of the second one is free.
// PREVENTS: a neighbor that stays Established with a disabled peer until its
// HoldTimer expires, which with a hold time of 0 is for ever.
// MUTATION: for "before", drop the filterKeepalive condition of shutDownHeld. For
// "after", return on adminDown in recheckSession without shutDownHeldCandidate.
func TestPeerDisableEndsCandidateHoldingKeepalive(t *testing.T) {
	for name, before := range map[string]bool{"before": true, "after": false} {
		t.Run(name, func(t *testing.T) {
			w := startPeerWait(t, readySource)
			first, session := w.bringTo(t, fsm.StateOpenSent)
			second := w.connect(t)
			delayOpenReadType(t, second, 1)
			delayOpenWrite(t, second, delayOpenRemote(peerWaitFirstID))
			delayOpenReadType(t, second, 4)

			if before {
				asked, release := w.source.gateNext()
				defer release()
				delayOpenWrite(t, second, &message.Keepalive{})
				awaitSignal(t, asked, "nothing asked the plugin about the second connection")
			}
			disabled := make(chan error, 1)
			go func() { disabled <- w.peer.Disable("maintenance") }()
			if !before {
				// Disable is past the second connection, and its Cease on the first
				// one blocks until this test reads it.
				delayOpenAwait(t, session.tearingDown.Load)
				delayOpenWrite(t, second, &message.Keepalive{})
			}
			for _, far := range []net.Conn{second, first} {
				// RFC 4486 Section 4
				requireCease(t, far, message.NotifyCeaseAdminShutdown)
				requireSilentClose(t, far) // nothing follows the one Cease
			}
			require.NoError(t, <-disabled)
			delayOpenAwait(t, func() bool {
				w.peer.mu.RLock()
				defer w.peer.mu.RUnlock()
				return w.peer.pending == nil
			})
		})
	}
}
