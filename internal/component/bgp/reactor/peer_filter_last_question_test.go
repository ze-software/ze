// Design: docs/architecture/behavior/peer-lifecycle.md -- the last question before Established
// Related: peer_filter_recheck.go -- the worker that asks it
// Related: peer_filter_recheck_test.go -- bringTo and gateNext
// Related: peer_wait_test.go -- peerWait, the peer these tests run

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
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// lastQuestionPaths brings a connection to OpenConfirm on each path that ends in
// Established, with every question before it answered ready. session answers the
// one the KEEPALIVE of far belongs to.
var lastQuestionPaths = map[string]func(t *testing.T) (w *peerWait, far net.Conn, session *Session){
	"accepted": func(t *testing.T) (*peerWait, net.Conn, *Session) {
		t.Helper()
		w := startPeerWait(t, readySource)
		far, session := w.bringTo(t, fsm.StateOpenConfirm)
		return w, far, session
	},
	"dialed": func(t *testing.T) (*peerWait, net.Conn, *Session) {
		t.Helper()
		listener, dials := peerWaitListener(t)
		w := startPeerWait(t, dials, readySource)
		far, err := listener.Accept()
		require.NoError(t, err)
		t.Cleanup(func() { closeConnQuietly(far) })
		delayOpenReadType(t, far, 1)
		delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
		delayOpenReadType(t, far, 4)
		session := w.peer.currentSession()
		require.NotNil(t, session)
		return w, far, session
	},
	"listen range": func(t *testing.T) (*peerWait, net.Conn, *Session) {
		t.Helper()
		w := startPeerWait(t, listenRangeWait(t), readySource)
		far := w.connect(t)
		session := w.awaitHeld(t, nil, false)
		delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
		delayOpenReadType(t, far, 1)
		delayOpenReadType(t, far, 4)
		return w, far, session
	},
	"second connection": func(t *testing.T) (*peerWait, net.Conn, *Session) {
		t.Helper()
		w := startPeerWait(t, readySource)
		first, old := w.bringTo(t, fsm.StateOpenSent)
		go io.Copy(io.Discard, first) //nolint:errcheck // ends with the connection
		far := w.connect(t)
		delayOpenReadType(t, far, 1)
		delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
		delayOpenReadType(t, far, 4)
		// The run loop may have taken it already, in place of the first.
		var session *Session
		delayOpenAwait(t, func() bool {
			for _, open := range w.peer.snapshotOpenSessions().sessions {
				if open.session != old {
					session = open.session
				}
			}
			return session != nil
		})
		return w, far, session
	},
}

// TestSessionLastQuestionAskedOnce delivers the neighbor's KEEPALIVE in
// OpenConfirm, and a BFD Up that follows it with no hold-down to serve.
//
// VALIDATES: the session stays in OpenConfirm with Ze's KEEPALIVE sent and the
// read loop held. One question is asked, and its ready answer establishes the
// session with no second look at the filters.
// PREVENTS: the BFD path entering Established with no question, and an answer
// that leads to another question.
// MUTATION: drop the filterAnswered check of holdKeepaliveForFilterLocked.
func TestSessionLastQuestionAskedOnce(t *testing.T) {
	for _, bfd := range []bool{false, true} {
		t.Run(map[bool]string{false: "KEEPALIVE", true: "BFD Up"}[bfd], func(t *testing.T) {
			var settings *BFDSettings
			open := validOpenBody()
			if bfd {
				settings = &BFDSettings{Enabled: true, Strict: true, HoldTime: 5}
				open = openBodyWithBFDStrict(90)
			}
			f := newOpenConfirmFixture(t, 90*time.Second, settings, api.StateDown)
			looks, asks := 0, 0
			f.session.filterMustAnswer = func() bool { looks++; return true }
			f.session.filterAsk = func() { asks++ }
			require.NoError(t, f.session.handleOpen(open))
			require.NoError(t, f.session.handleKeepalive())
			if bfd {
				require.Zero(t, asks, "BFD holds the KEEPALIVE first")
				f.bfd = api.StateUp
				require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
			}
			require.Equal(t, fsm.StateOpenConfirm, f.session.State())
			require.Equal(t, 1, f.keepalives(t))
			require.True(t, f.session.bfdHoldsReader())
			require.Equal(t, 1, asks)

			require.True(t, f.session.resumeAfterRecheck(func() bool { return true }))
			assert.Equal(t, fsm.StateEstablished, f.session.State())
			assert.False(t, f.session.bfdHoldsReader())
			assert.Equal(t, 1, asks)
			assert.Equal(t, 1, looks)
		})
	}
}

// TestSessionLastQuestionRestartsHoldTimer holds the KEEPALIVE of a session with a
// hold time of 90 s, 60 s after its OPEN, and answers the question 60 s later.
//
// VALIDATES: the HoldTimer counts from the held KEEPALIVE. An answer of no then
// ends the session with Cease, Other Configuration Change, for a reason that owes
// no backoff if the run loop had not taken the connection yet, and it counts as
// Ze's own stop, not the operator's.
// PREVENTS: a Hold Timer Expired while Ze asks its own plugin.
// MUTATION: drop the filterKeepalive condition of notConnectedLocked, or end the
// session with EventManualStop in endUnfiltered.
func TestSessionLastQuestionRestartsHoldTimer(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	retries := &fsm.ConnectRetryCounter{}
	f.session.SetConnectRetryCounter(retries)
	f.session.filterMustAnswer = func() bool { return true }
	f.session.filterAsk = func() {}
	require.NoError(t, f.session.handleOpen(validOpenBody()))
	f.clock.Add(60 * time.Second)
	// RFC 4271 Section 8.2.2, Event 26
	require.NoError(t, f.session.handleKeepalive())
	f.clock.Add(60 * time.Second)
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())

	require.True(t, f.session.endUnfiltered())
	assert.Equal(t, fsm.StateIdle, f.session.State())
	// RFC 4271 Section 8.2.2, Event 8: "increments the ConnectRetryCounter by 1"
	assert.Equal(t, uint32(1), retries.Load())
	sent := splitMessages(t, f.conn.written())
	last := sent[len(sent)-1]
	// RFC 4486 Section 4
	assert.Equal(t, []byte{3, byte(message.NotifyCease), message.NotifyCeaseOtherConfigChange},
		last[message.HeaderLen-1:message.HeaderLen+2])
	assert.ErrorIs(t, f.session.notConnected(), ErrTeardown)
}

// TestSessionLastQuestionAfterTeardownBegan delivers the ready answer to a session
// that an operator's teardown sealed, before its Cease went out.
//
// VALIDATES: the session does not establish and its read loop stays held. The
// teardown then sends its Cease and ends the session in Idle.
// PREVENTS: a session published as Established after the teardown, and an FSM Error
// about an UPDATE behind the held KEEPALIVE beside the Cease.
// MUTATION: drop the tearingDown check of resumeAfterRecheck.
func TestSessionLastQuestionAfterTeardownBegan(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	f.session.filterMustAnswer = func() bool { return true }
	f.session.filterAsk = func() {}
	require.NoError(t, f.session.handleOpen(validOpenBody()))
	require.NoError(t, f.session.handleKeepalive())

	f.session.seal()
	require.True(t, f.session.resumeAfterRecheck(func() bool { return true }), "no question is owed")
	assert.Equal(t, fsm.StateOpenConfirm, f.session.State())
	assert.True(t, f.session.bfdHoldsReader())

	require.NoError(t, f.session.Teardown(message.NotifyCeaseAdminShutdown, ""))
	assert.Equal(t, fsm.StateIdle, f.session.State())
	sent := splitMessages(t, f.conn.written())
	last := sent[len(sent)-1]
	// RFC 4486 Section 4
	assert.Equal(t, []byte{3, byte(message.NotifyCease), message.NotifyCeaseAdminShutdown},
		last[message.HeaderLen-1:message.HeaderLen+2])
}

// TestPeerLastQuestion withdraws or keeps the data of an import filter while the
// session is in OpenConfirm, and sends no notice.
//
// VALIDATES: the neighbor's KEEPALIVE leads to one more question, with its AS
// number. A filter that lacks its data ends the session with Cease, Other
// Configuration Change, and a filter that has it lets the session establish.
// PREVENTS: a session that establishes with no list because the plugin sent no
// notice: its answer became needs-as, the notice was lost, or the plugin had
// forgotten the peer.
// MUTATION: answer false in the filterMustAnswer of newSessionWithEpoch.
func TestPeerLastQuestion(t *testing.T) {
	for path, bring := range lastQuestionPaths {
		t.Run(path+"/no data", func(t *testing.T) {
			w, far, session := bring(t)
			asked := len(w.source.questions())
			w.source.answer(rpc.PeerReadyWait, false)
			delayOpenWrite(t, far, &message.Keepalive{})
			// RFC 4486 Section 4
			requireCease(t, far, message.NotifyCeaseOtherConfigChange)
			questions := w.source.questions()
			require.Greater(t, len(questions), asked)
			assert.Equal(t, uint32(65001), questions[asked].RemoteAS)
			delayOpenAwait(t, func() bool { return session.State() == fsm.StateIdle })
		})
		t.Run(path+"/data stored", func(t *testing.T) {
			w, far, session := bring(t)
			asked := len(w.source.questions())
			go io.Copy(io.Discard, far) //nolint:errcheck // ends with the connection
			delayOpenWrite(t, far, &message.Keepalive{})
			awaitPeerState(t, w.peer, PeerStateEstablished)
			assert.Same(t, session, w.peer.currentSession())
			questions := w.source.questions()
			require.Greater(t, len(questions), asked)
			assert.Equal(t, uint32(65001), questions[asked].RemoteAS)
			delayOpenAwait(t, func() bool { return !session.filterKeepalive.Load() })
		})
	}
}

// TestPeerLastQuestionOnlyForWaitingFilters establishes a peer with no external
// import filter, and one whose filter declared no wait.
//
// VALIDATES: neither asks a plugin or holds the KEEPALIVE.
// PREVENTS: a question, and a plugin's delay, for a peer that waits for nothing.
// MUTATION: answer true for every external filter in holdsForFilterData.
func TestPeerLastQuestionOnlyForWaitingFilters(t *testing.T) {
	for name, configure := range map[string]func(*testing.T, *PeerSettings, *scriptedReadiness){
		"no external filter": func(t *testing.T, settings *PeerSettings, _ *scriptedReadiness) {
			t.Helper()
			settings.ImportPolicy = compiledPolicy(t)
		},
		"a filter that holds nobody": func(_ *testing.T, _ *PeerSettings, source *scriptedReadiness) {
			source.free = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := startPeerWait(t, readySource, func(settings *PeerSettings, _ *Reactor, source *scriptedReadiness) {
				configure(t, settings, source)
			})
			far, session := w.bringTo(t, fsm.StateOpenConfirm)
			asked := len(w.source.questions())
			// Any question from here on would never end.
			w.source.answer(rpc.PeerReadyWait, true)
			go io.Copy(io.Discard, far) //nolint:errcheck // ends with the connection
			delayOpenWrite(t, far, &message.Keepalive{})
			awaitPeerState(t, w.peer, PeerStateEstablished)
			w.awaitRecheckPass(t)
			assert.Len(t, w.source.questions(), asked)
			assert.False(t, session.bfdMayHoldReader.Load(), "the read loop never looked for a hold")
		})
	}
}

// TestPeerLastQuestionAfterCommit commits another import chain after the plugins
// answered the last question ready, and before the session acts on that answer.
//
// VALIDATES: the filters of the new chain are asked, and their answer decides.
// PREVENTS: a session that establishes on an answer about an older configuration.
// MUTATION: let the answer always stand in recheckSession.
func TestPeerLastQuestionAfterCommit(t *testing.T) {
	w := startPeerWait(t, readySource)
	far, session := w.bringTo(t, fsm.StateOpenConfirm)
	asked, release := w.source.gateNext()
	defer release()
	delayOpenWrite(t, far, &message.Keepalive{})
	awaitSignal(t, asked, "the KEEPALIVE led to no question")

	// The session acts on an answer under openMu.
	session.openMu.Lock()
	unlock := sync.OnceFunc(session.unlockOpen)
	defer unlock()
	readyToDial := func(set bool) bool {
		w.peer.mu.Lock()
		defer w.peer.mu.Unlock()
		if set {
			w.peer.readyToDial = false
		}
		return w.peer.readyToDial
	}
	readyToDial(true)
	release()
	delayOpenAwait(t, func() bool { return readyToDial(false) })

	w.source.answer(rpc.PeerReadyWait, false)
	commit := w.commitImport(t, routepolicy.Ref{Name: "lists:other"})
	committed := make(chan struct{})
	var commitErr error
	go func() {
		defer close(committed)
		commitErr = commit()
	}()
	awaitSignal(t, committed, "the commit waits for the session")
	require.NoError(t, commitErr)
	before := len(w.source.questions())
	unlock()

	// RFC 4486 Section 4
	requireCease(t, far, message.NotifyCeaseOtherConfigChange)
	questions := w.source.questions()
	require.Greater(t, len(questions), before)
	assert.Equal(t, "other", questions[before].Filters[0].Filter)
}

// TestPeerLastQuestionWaitsForOpen withdraws the data of a filter while the
// configured delay-open still keeps Ze's OPEN back.
//
// VALIDATES: a commit and a notice end nothing then. The OPEN goes out when the
// delay has passed, and the Cease only after it, at the neighbor's KEEPALIVE.
// PREVENTS: a Cease on a connection that carried no OPEN of Ze's.
// MUTATION: ask about every session, not only the ones that hold a KEEPALIVE, in
// filterRecheckWorker.
func TestPeerLastQuestionWaitsForOpen(t *testing.T) {
	w := startPeerWait(t, func(settings *PeerSettings, _ *Reactor, _ *scriptedReadiness) { settings.DelayOpen = 5 * time.Second })
	far := w.connect(t)
	session := w.awaitHeld(t, nil, false)
	w.clock.Add(2 * time.Second)
	w.ready()
	delayOpenAwait(t, func() bool {
		session.openMu.Lock()
		defer session.unlockOpen()
		return !session.filterHoldActiveLocked()
	})

	w.source.answer(rpc.PeerReadyWait, false)
	require.NoError(t, w.commitImport(t, routepolicy.Ref{Name: "lists:other"})())
	w.peer.wakeReadiness()
	w.awaitRecheckPass(t)
	delayOpenNoBytes(t, far)

	// The expiry writes the OPEN, which this end reads below.
	go w.clock.Add(3 * time.Second)
	delayOpenReadType(t, far, 1)
	delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
	delayOpenReadType(t, far, 4)
	delayOpenWrite(t, far, &message.Keepalive{})
	// RFC 4486 Section 4
	requireCease(t, far, message.NotifyCeaseOtherConfigChange)
}

// TestPeerLastQuestionPanicEndsOneSession makes the last question panic.
//
// VALIDATES: the session ends with Cease, Unspecific, the panic is counted, and
// the same worker then lets the neighbor's next connection establish.
// PREVENTS: a panic in a plugin's answer, or in the move to Established that the
// worker runs, ending the daemon.
// MUTATION: drop the Contain of recheckSession.
func TestPeerLastQuestionPanicEndsOneSession(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	before, declared := bgpPanics().guard.Panics("filter")
	require.True(t, declared)
	w := startPeerWait(t, readySource)
	far, session := w.bringTo(t, fsm.StateOpenConfirm)
	w.source.mu.Lock()
	w.source.onAsked = func() { panic("injected peer-ready panic") }
	w.source.mu.Unlock()

	delayOpenWrite(t, far, &message.Keepalive{})
	// RFC 4271 Section 4.5: subcode 0, Unspecific.
	requireCease(t, far, 0)
	delayOpenAwait(t, func() bool { return w.peer.currentSession() != session })
	after, _ := bgpPanics().guard.Panics("filter")
	assert.Equal(t, before+1, after)

	next := w.connect(t)
	delayOpenReadType(t, next, 1)
	delayOpenWrite(t, next, delayOpenRemote(peerWaitFirstID))
	delayOpenReadType(t, next, 4)
	go io.Copy(io.Discard, next) //nolint:errcheck // ends with the connection
	delayOpenWrite(t, next, &message.Keepalive{})
	awaitPeerState(t, w.peer, PeerStateEstablished)
}

// TestPeerDepartedMemberPanicIsContained makes the question about a member that
// left a listen range panic.
//
// VALIDATES: the worker returns from it, and the row of show doctor stays.
// PREVENTS: a panic about a peer with no connection ending the daemon.
// MUTATION: drop the Contain of recheckDepartedMember.
func TestPeerDepartedMemberPanicIsContained(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	w := newPeerWait(t, listenRangeWait(t))
	held := filterHeld{since: w.clock.Now(), reason: testFilterWaitReason, fix: testFilterWaitFix, remoteAS: 65001}
	w.peer.filterHeld = held
	w.source.onAsked = func() { panic("injected peer-ready panic") }
	require.NotPanics(t, func() { w.peer.recheckDepartedMember(t.Context()) })
	assert.Len(t, w.source.questions(), 1)
	assert.Equal(t, held, w.reportedWait())
}
