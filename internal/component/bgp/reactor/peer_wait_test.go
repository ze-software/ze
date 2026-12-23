// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Related: session_filter_wait.go -- the connection that holds its OPEN
// Related: peer_readiness_test.go -- the wait before a dial, and scriptedReadiness

package reactor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	peerWaitFirstID = 0x02020202
	peerWaitBound   = 5 * time.Second // how long a test waits for the peer, in real time
)

// peerWait is a running peer whose import filter lists:import answers wait, on
// a clock only the test moves.
type peerWait struct {
	peer   *Peer
	source *scriptedReadiness
	clock  *sim.FakeClock
}

func startPeerWait(t *testing.T, configure ...func(*PeerSettings, *Reactor, *scriptedReadiness)) *peerWait {
	t.Helper()
	w := newPeerWait(t, configure...)
	t.Cleanup(startAndStop(t, w.peer))
	return w
}

func newPeerWait(t *testing.T, configure ...func(*PeerSettings, *Reactor, *scriptedReadiness)) *peerWait {
	t.Helper()
	settings := NewPeerSettings(mustParseAddr("127.0.0.1"), 65000, 65001, 0x01010101)
	settings.Name = "edge1"
	settings.Connection = ConnectionPassive
	settings.ImportPolicy = compiledPolicy(t, routepolicy.Ref{Name: "lists:import"})
	source := &scriptedReadiness{}
	source.answer(rpc.PeerReadyWait, false)
	r := New(&Config{})
	r.readiness = source
	for _, apply := range configure {
		apply(settings, r, source)
	}
	fc := sim.NewFakeClock(time.Now())
	peer := NewPeer(settings)
	peer.SetClock(fc)
	peer.SetReactor(r)
	peer.setReconnectDelay(time.Hour, time.Hour)
	return &peerWait{peer: peer, source: source, clock: fc}
}

// connect opens a connection to the peer the way a listener delivers one, and
// answers the neighbor's end.
func (w *peerWait) connect(t *testing.T) net.Conn {
	t.Helper()
	local, far := net.Pipe()
	t.Cleanup(func() { closeConnQuietly(far) })
	require.True(t, (&Reactor{clock: clock.RealClock{}}).acceptOrReject(local, w.peer, nil))
	return far
}

// connectOpened opens a connection that no filter holds, and reads Ze's OPEN. Ze
// can write it while it takes the connection, and a pipe holds a write until it is
// read, so the read does not wait for the accept to end.
func (w *peerWait) connectOpened(t *testing.T) net.Conn {
	t.Helper()
	local, far := net.Pipe()
	t.Cleanup(func() { closeConnQuietly(far) })
	accepted := make(chan bool, 1)
	go func() { accepted <- (&Reactor{clock: clock.RealClock{}}).acceptOrReject(local, w.peer, nil) }()
	delayOpenReadType(t, far, 1)
	require.True(t, <-accepted)
	return far
}

// ready gives the filter its data and tells the peer.
func (w *peerWait) ready() {
	w.source.answer(rpc.PeerReadyStart, false)
	w.peer.wakeReadiness()
}

// awaitHeld answers the peer's session once one other than old holds its OPEN.
// opened also waits until the neighbor's OPEN passed every check.
func (w *peerWait) awaitHeld(t *testing.T, old *Session, opened bool) *Session {
	t.Helper()
	var session *Session
	require.Eventually(t, func() bool {
		session = w.peer.currentSession()
		if session == nil || session == old {
			return false
		}
		session.openMu.Lock()
		defer session.unlockOpen()
		return session.filterHoldActiveLocked() && session.filterHold.openArrived == opened
	}, peerWaitBound, time.Millisecond, "a connection holds its OPEN")
	return session
}

func (w *peerWait) requireReason(t *testing.T) {
	t.Helper()
	adapter := peerReasonAdapter(w.peer)
	require.Eventually(t, func() bool {
		return onlyPeerReason(t, adapter).StateReason == plugin.PeerStateReasonFilterDataWait
	}, peerWaitBound, time.Millisecond, "the peer says why it waits")
}

// requireAnswered reads the OPEN and KEEPALIVE that answer the neighbor's OPEN.
func (w *peerWait) requireAnswered(t *testing.T, far net.Conn, session *Session) {
	t.Helper()
	delayOpenReadType(t, far, 1)
	delayOpenReadType(t, far, 4)
	delayOpenAwait(t, func() bool { return session.State() == fsm.StateOpenConfirm })
	assert.NotEqual(t, plugin.PeerStateReasonFilterDataWait, onlyPeerReason(t, peerReasonAdapter(w.peer)).StateReason)
}

// requireSilentCloseAfter moves the clock by d and requires that the connection
// closes with no message. The expiry runs inside the clock's Add and a pipe drops a
// write that nobody reads, so the read goes on during the Add: read after it, a
// NOTIFICATION would be missed.
func (w *peerWait) requireSilentCloseAfter(t *testing.T, far net.Conn, d time.Duration) {
	t.Helper()
	moved := make(chan struct{})
	go func() {
		defer close(moved)
		w.clock.Add(d)
	}()
	requireSilentClose(t, far)
	<-moved
}

// requireSilentClose reads the end of a connection that carried nothing. The caller
// MUST be here while Ze can still write to it (requireSilentCloseAfter).
func requireSilentClose(t *testing.T, far net.Conn) {
	t.Helper()
	// Ze has often closed its end by now. The pipe then refuses a deadline, and the
	// read below needs none: it answers at once.
	if err := far.SetReadDeadline(time.Now().Add(peerWaitBound)); !errors.Is(err, io.ErrClosedPipe) {
		require.NoError(t, err)
	}
	got, err := io.ReadAll(far)
	require.NoError(t, err)
	assert.Empty(t, got, "the connection closes with no message")
}

// peerWaitListener makes the peer dial, and answers the connections it opens.
func peerWaitListener(t *testing.T) (net.Listener, func(*PeerSettings, *Reactor, *scriptedReadiness)) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { closeConnQuietlyListener(listener) })
	addr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok)
	return listener, func(settings *PeerSettings, _ *Reactor, source *scriptedReadiness) {
		settings.Connection = ConnectionBoth
		settings.Port = uint16(addr.Port)
		source.answer(rpc.PeerReadyNeedsAS, false)
	}
}

// TestPeerWaitEveryOpenPath takes each path on which Ze answers a peer's OPEN.
//
// VALIDATES: AC-2: on a connection Ze dialed, one it accepted, one whose OPEN
// was already read, and one that replaced another, Ze reads the OPEN, sends
// nothing and shows filter-data-wait, then answers on that same connection once
// the filter has its data.
// PREVENTS: one path on which a peer runs before its filter can judge it.
func TestPeerWaitEveryOpenPath(t *testing.T) {
	open := delayOpenRemote(peerWaitFirstID)
	check := func(t *testing.T, w *peerWait, far net.Conn, old *Session) {
		t.Helper()
		session := w.awaitHeld(t, old, true)
		w.requireReason(t)
		delayOpenNoBytes(t, far)
		w.ready()
		w.requireAnswered(t, far, session)
	}
	t.Run("dialed", func(t *testing.T) {
		listener, dials := peerWaitListener(t)
		w := startPeerWait(t, dials)
		far, err := listener.Accept()
		require.NoError(t, err)
		t.Cleanup(func() { closeConnQuietly(far) })
		delayOpenWrite(t, far, open)
		check(t, w, far, nil)
	})
	t.Run("accepted", func(t *testing.T) {
		w := startPeerWait(t)
		far := w.connect(t)
		delayOpenWrite(t, far, open)
		check(t, w, far, nil)
	})
	t.Run("OPEN already read", func(t *testing.T) {
		w := newPeerWait(t)
		local, far := net.Pipe()
		t.Cleanup(func() { closeConnQuietly(far) })
		w.peer.mu.Lock()
		w.peer.storeInboundLocked(&bufferedIncoming{conn: local, open: open, wire: message.PackTo(open, nil)})
		w.peer.collisionHandoff = true
		w.peer.mu.Unlock()
		t.Cleanup(startAndStop(t, w.peer))
		check(t, w, far, nil)
	})
	t.Run("replaced another", func(t *testing.T) {
		w := startPeerWait(t)
		w.connect(t)
		first := w.awaitHeld(t, nil, false)
		far := w.connect(t)
		delayOpenWrite(t, far, open)
		check(t, w, far, first)
	})
}

// waitTemplated compiles a resolved chain into the library of policy.
type waitTemplated struct{ policy filterapi.Policy }

func (w waitTemplated) CompileResolved(resolved filterapi.Policy, _ filterapi.PeerFilterInfo) (filterapi.Policy, error) {
	return resolved.WithLibrary(w.policy.Library()), nil
}

// TestPeerWaitListenRange runs a listen-range peer whose filter is named by its
// AS number.
//
// VALIDATES: AC-3: the plugin is first asked once the OPEN gave the AS number,
// about the filter that number names, and the peer is answered when its data is
// stored.
// PREVENTS: a listen-range peer that never starts, or starts unfiltered.
func TestPeerWaitListenRange(t *testing.T) {
	w := startPeerWait(t, func(settings *PeerSettings, _ *Reactor, source *scriptedReadiness) {
		settings.IsDynamic, settings.PeerAS = true, 0
		settings.ImportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "lists:AS$remote_as"}}, routepolicy.FinalAccept).
			WithTemplated(waitTemplated{policy: compiledPolicy(t, routepolicy.Ref{Name: "lists:AS65001"})})
		source.peersWait = true
	})
	far := w.connect(t)
	w.awaitHeld(t, nil, false)
	assert.Empty(t, w.source.questions(), "the filter has no name yet")

	delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
	session := w.awaitHeld(t, nil, true)
	require.Eventually(t, func() bool { return len(w.source.questions()) > 0 }, peerWaitBound, time.Millisecond)
	question := w.source.questions()[0]
	assert.Equal(t, uint32(65001), question.RemoteAS)
	assert.Equal(t, []bgpserver.PeerFilter{{Plugin: "lists", Filter: "AS65001"}}, question.Filters)
	delayOpenNoBytes(t, far)
	w.ready()
	w.requireAnswered(t, far, session)
}

// TestPeerWaitBadOpenNotified sends an OPEN that no filter can make good.
//
// VALIDATES: AC-7: a wrong AS number, a zero identifier and a hold time of 1 or
// 2 get their NOTIFICATION while the data is still missing, with no OPEN of Ze's
// before it.
// PREVENTS: a misconfigured neighbor that waits instead of being told.
func TestPeerWaitBadOpenNotified(t *testing.T) {
	tests := map[string]struct {
		spoil   func(*message.Open)
		subcode uint8
	}{
		"wrong AS number": {func(o *message.Open) { o.MyAS = 65009 }, message.NotifyOpenBadPeerAS},
		"zero identifier": {func(o *message.Open) { o.BGPIdentifier = 0 }, message.NotifyOpenBadBGPID},
		"hold time 1":     {func(o *message.Open) { o.HoldTime = 1 }, message.NotifyOpenUnacceptableHoldTime},
		"hold time 2":     {func(o *message.Open) { o.HoldTime = 2 }, message.NotifyOpenUnacceptableHoldTime},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			w := startPeerWait(t)
			far := w.connect(t)
			w.awaitHeld(t, nil, false)
			open := delayOpenRemote(peerWaitFirstID)
			test.spoil(open)
			delayOpenWrite(t, far, open)
			// RFC 4271 Section 6.2
			got := delayOpenReadType(t, far, 3)
			assert.Equal(t, []byte{byte(message.NotifyOpenMessage), test.subcode}, got[message.HeaderLen:message.HeaderLen+2])
		})
	}
}

// TestPeerWaitExpiryIsAutomaticStop lets each bound of the wait pass.
//
// VALIDATES: AC-4: the wait ends after the open-wait time with no OPEN from the
// peer, and after half the hold time of its OPEN, at most 30 seconds, with one.
// The connection closes at that instant with no message, ConnectRetryCounter
// goes up by one and the FSM reaches Idle.
// PREVENTS: a neighbor that waits for ever, or that is told it did wrong.
func TestPeerWaitExpiryIsAutomaticStop(t *testing.T) {
	expire := func(t *testing.T, w *peerWait, far net.Conn, session *Session, bound time.Duration) {
		t.Helper()
		w.clock.Add(bound - time.Millisecond)
		delayOpenNoBytes(t, far)
		before := w.peer.connectRetryCounter.Load()
		// RFC 4271 Section 8.2.2
		w.requireSilentCloseAfter(t, far, time.Millisecond)
		assert.Equal(t, before+1, w.peer.connectRetryCounter.Load())
		assert.Equal(t, fsm.StateIdle, session.State())
	}
	t.Run("no OPEN", func(t *testing.T) {
		w := startPeerWait(t)
		far := w.connect(t)
		expire(t, w, far, w.awaitHeld(t, nil, false), 120*time.Second)
	})
	for hold, bound := range map[uint16]time.Duration{
		0: 30 * time.Second, 3: 1500 * time.Millisecond, 60: 30 * time.Second, 61: 30 * time.Second, 65535: 30 * time.Second,
	} {
		t.Run(fmt.Sprintf("hold time %d", hold), func(t *testing.T) {
			w := startPeerWait(t)
			far := w.connect(t)
			open := delayOpenRemote(peerWaitFirstID)
			open.HoldTime = hold
			delayOpenWrite(t, far, open)
			expire(t, w, far, w.awaitHeld(t, nil, true), bound)
		})
	}
}

// TestPeerWaitPeerLeavesDuringWait closes the neighbor's end of a held
// connection, before and after its OPEN.
//
// VALIDATES: the session and the goroutine that waits for the filters both end,
// at once before the OPEN and at the end of the bound after it.
// PREVENTS: a session or a goroutine left behind by each neighbor that gives up.
func TestPeerWaitPeerLeavesDuringWait(t *testing.T) {
	for _, opened := range []bool{false, true} {
		t.Run(fmt.Sprintf("opened=%t", opened), func(t *testing.T) {
			w := startPeerWait(t)
			far := w.connect(t)
			if opened {
				delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
			}
			session := w.awaitHeld(t, nil, opened)
			require.NoError(t, far.Close())
			if opened {
				w.clock.Add(filterHoldMax)
			}
			for name, ended := range map[string]chan struct{}{"session": session.done, "wait": session.filterHold.done} {
				select {
				case <-ended:
				case <-time.After(peerWaitBound):
					t.Fatalf("the %s did not end", name)
				}
			}
			delayOpenAwait(t, func() bool { return w.peer.currentSession() == nil })
		})
	}
}

// TestPeerWaitTeardown ends the wait from outside, before and after the peer's
// OPEN.
//
// VALIDATES: AC-10: a stop and a disable close the connection at once, and a
// commit that removes the filter answers the peer on the same connection.
// PREVENTS: a commit or a stop that waits for a list.
func TestPeerWaitTeardown(t *testing.T) {
	for _, opened := range []bool{false, true} {
		start := func(t *testing.T) (*peerWait, net.Conn, *Session) {
			t.Helper()
			w := startPeerWait(t)
			far := w.connect(t)
			if opened {
				delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
			}
			session := w.awaitHeld(t, nil, opened)
			return w, far, session
		}
		t.Run(fmt.Sprintf("stop/opened=%t", opened), func(t *testing.T) {
			w, far, _ := start(t)
			w.peer.Stop()
			ctx, cancel := context.WithTimeout(t.Context(), peerWaitBound)
			defer cancel()
			require.NoError(t, w.peer.Wait(ctx))
			requireSilentClose(t, far)
		})
		t.Run(fmt.Sprintf("disable/opened=%t", opened), func(t *testing.T) {
			w, far, session := start(t)
			disabled := make(chan error, 1)
			go func() { disabled <- w.peer.Disable("maintenance") }()
			// RFC 4486 Section 4
			got := delayOpenReadType(t, far, 3)
			assert.Equal(t, []byte{byte(message.NotifyCease), message.NotifyCeaseAdminShutdown}, got[message.HeaderLen:message.HeaderLen+2])
			require.NoError(t, <-disabled)
			delayOpenAwait(t, func() bool { return session.State() == fsm.StateIdle })
		})
		t.Run(fmt.Sprintf("commit/opened=%t", opened), func(t *testing.T) {
			w, far, session := start(t)
			next := *w.peer.Settings()
			next.ImportPolicy = compiledPolicy(t)
			mustApplyHotSwappableSettings(t, w.peer, &next, func(dst, src *PeerSettings) { dst.ImportPolicy = src.ImportPolicy })
			if opened {
				w.requireAnswered(t, far, session)
				return
			}
			delayOpenReadType(t, far, 1)
			delayOpenAwait(t, func() bool { return session.State() == fsm.StateOpenSent })
		})
	}
}

// TestPeerWaitStrictBFD ends the wait of a session whose BFD session is down.
//
// VALIDATES: the peer's OPEN gets an OPEN and no KEEPALIVE until BFD is up, as
// it does with delay-open.
// PREVENTS: the wait for a filter bypassing strict BFD.
func TestPeerWaitStrictBFD(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("127.0.0.1"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionPassive
	settings.DisableASN4 = true
	settings.BFD = &BFDSettings{Enabled: true, Strict: true, HoldTime: 5}
	settings.Capabilities = []capability.Capability{&capability.BFDStrictMode{}}
	s := NewSession(settings)
	fc := sim.NewFakeClock(time.Now())
	s.SetClock(fc)
	s.SetConnectRetryCounter(&fsm.ConnectRetryCounter{})
	s.setBFDStateReader(func() (api.State, time.Time, bool) { return api.StateDown, fc.Now(), true })
	stored := make(chan struct{})
	s.filterHolds = func(bool) bool { return true }
	s.filterAwait = func(ctx context.Context, _ uint32) bool {
		select {
		case <-stored:
			return true
		case <-ctx.Done():
			return false
		}
	}
	t.Cleanup(func() { s.closeConn(); s.stopSessionTimers() })
	require.NoError(t, s.Start())
	far, near := collisionProofTCPPair(t)
	transport := &bfdInitialTransport{Conn: near}
	require.NoError(t, s.Accept(transport))

	open, err := message.UnpackOpen(openBodyWithBFDStrict(9))
	require.NoError(t, err)
	require.NoError(t, s.processOpen(open))
	require.Empty(t, transport.wire, "the OPEN waits for the filter")

	close(stored)
	require.NoError(t, s.answerPendingOpen())
	delayOpenReadType(t, far, 1)
	require.Len(t, splitMessages(t, transport.wire), 1, "the KEEPALIVE waits for BFD")
	assert.Equal(t, fsm.SubStateActiveDelayOpenBfdUpPending, s.fsm.BfdSubState())

	require.NoError(t, s.handleBFDEvent(fsm.EventBfdUp))
	delayOpenReadType(t, far, 4)
	assert.Equal(t, fsm.StateOpenConfirm, s.State())
}

// TestPeerWaitSecondConnectionReplaces opens a second and a third connection
// while the one before is held.
//
// VALIDATES: AC-11: each newer connection that delivers an OPEN replaces the
// held one, which closes with no message, whether Ze dialed that one or it
// replaced another itself, and whether its own OPEN had arrived. The last one is
// answered once the data is stored.
// PREVENTS: a neighbor that restarts and finds its new connections refused until
// the old one times out.
func TestPeerWaitSecondConnectionReplaces(t *testing.T) {
	for _, opened := range []bool{false, true} {
		t.Run(fmt.Sprintf("first opened=%t", opened), func(t *testing.T) {
			listener, dials := peerWaitListener(t)
			w := startPeerWait(t, dials)
			held, err := listener.Accept()
			require.NoError(t, err)
			t.Cleanup(func() { closeConnQuietly(held) })
			if opened {
				delayOpenWrite(t, held, delayOpenRemote(peerWaitFirstID))
			}
			session := w.awaitHeld(t, nil, opened)
			// A peer that has its AS number configured waits before it dials,
			// so the first replacement comes in while the run loop is parked.
			w.source.answer(rpc.PeerReadyWait, false)

			for range 2 {
				newer := w.connect(t)
				delayOpenWrite(t, newer, delayOpenRemote(peerWaitFirstID))
				requireSilentClose(t, held)
				session = w.awaitHeld(t, session, true)
				// The reservation of the last replacement ends with its adoption.
				delayOpenAwait(t, func() bool {
					w.peer.mu.RLock()
					defer w.peer.mu.RUnlock()
					return !w.peer.collisionHandoff
				})
				held = newer
			}
			w.ready()
			w.requireAnswered(t, held, session)
		})
	}
}

// TestPeerWaitDelayOpenOutlastsWait makes the wait as long as it can be: the
// peer's OPEN arrives at the end of the first bound, the plugins take five
// minutes to check it, and the second bound then runs to its end.
//
// VALIDATES: Event 12 never comes and no OPEN is sent, whatever delay-open says.
// PREVENTS: the DelayOpen timer starting an unfiltered session (R-9).
func TestPeerWaitDelayOpenOutlastsWait(t *testing.T) {
	for _, delay := range []time.Duration{0, 5 * time.Second, 240 * time.Second} {
		t.Run(delay.String(), func(t *testing.T) {
			w := startPeerWait(t, func(settings *PeerSettings, _ *Reactor, _ *scriptedReadiness) { settings.DelayOpen = delay })
			far := w.connect(t)
			session := w.awaitHeld(t, nil, false)
			var fired atomic.Int32
			session.timers.OnDelayOpenTimerExpires(func() { fired.Add(1) })
			session.openMu.Lock()
			session.openValidator = func(string, *message.Open, *message.Open) error {
				w.clock.Add(5 * time.Minute)
				return nil
			}
			session.unlockOpen()

			w.clock.Add(openWaitTime() - time.Millisecond)
			delayOpenWrite(t, far, delayOpenRemote(peerWaitFirstID))
			w.awaitHeld(t, nil, true)
			w.clock.Add(filterHoldMax - time.Millisecond)
			delayOpenNoBytes(t, far)
			assert.True(t, session.holdsOpen())
			w.requireSilentCloseAfter(t, far, time.Millisecond)
			assert.Zero(t, fired.Load(), "the DelayOpen timer expired during the wait")
		})
	}
}

// TestPeerWaitReadyBeforeOpen stores the data while the neighbor is silent.
//
// VALIDATES: Ze sends its OPEN at once, or when the configured delay-open has
// passed since the connection was made, and enters OpenSent.
// PREVENTS: two sides that each wait for the other's OPEN, and a wait that
// shortens or restarts the configured delay.
func TestPeerWaitReadyBeforeOpen(t *testing.T) {
	tests := map[string]struct{ delay, waited, left time.Duration }{
		"no delay-open":              {},
		"delay-open passed":          {delay: 5 * time.Second, waited: 6 * time.Second},
		"delay-open has 3s to go":    {delay: 5 * time.Second, waited: 2 * time.Second, left: 3 * time.Second},
		"delay-open ends right then": {delay: 5 * time.Second, waited: 5 * time.Second},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			w := startPeerWait(t, func(settings *PeerSettings, _ *Reactor, _ *scriptedReadiness) { settings.DelayOpen = test.delay })
			far := w.connect(t)
			session := w.awaitHeld(t, nil, false)
			w.clock.Add(test.waited)
			w.ready()
			if test.left > 0 {
				delayOpenAwait(t, func() bool {
					session.openMu.Lock()
					defer session.unlockOpen()
					return !session.filterHoldActiveLocked()
				})
				w.clock.Add(test.left - time.Millisecond)
				delayOpenNoBytes(t, far)
				// The expiry writes the OPEN, which this end reads below.
				go w.clock.Add(time.Millisecond)
			}
			delayOpenReadType(t, far, 1)
			delayOpenAwait(t, func() bool { return session.State() == fsm.StateOpenSent })
		})
	}
}

// TestPeerWaitOfferChanged changes what a plugin offers while a connection
// waits.
//
// VALIDATES: the wait ends in a close with no message, and the OPEN of the next
// connection carries the new capability value.
// PREVENTS: a session that runs on a capability its plugin withdrew, and a
// NOTIFICATION that makes the neighbor report a fault of its own.
func TestPeerWaitOfferChanged(t *testing.T) {
	for _, opened := range []bool{false, true} {
		t.Run(fmt.Sprintf("opened=%t", opened), func(t *testing.T) {
			store := &pluginStore{}
			store.set(roleCapability(0))
			w := startPeerWait(t, func(_ *PeerSettings, r *Reactor, _ *scriptedReadiness) { r.pluginCapabilitySeam = store.get })
			far := w.connect(t)
			if opened {
				open := delayOpenRemote(peerWaitFirstID)
				open.OptionalParams = []byte{2, 3, 9, 1, 3} // Capabilities: code 9, value 3
				delayOpenWrite(t, far, open)
			}
			w.awaitHeld(t, nil, opened)
			store.set(roleCapability(3))
			w.ready()
			requireSilentClose(t, far)

			next := w.connect(t)
			assert.Contains(t, string(delayOpenReadType(t, next, 1)), string([]byte{9, 1, 3}))
		})
	}
}

// TestPeerWaitHoldsOnlyWhoWaits asks which connections hold their OPEN.
//
// VALIDATES: a peer with no external filter holds none, a dial right after a
// ready answer holds none, and it does once a commit changed the configuration.
// A connection the neighbor opened always holds until its own question is
// answered.
// PREVENTS: a delay for a peer that uses no such filter, and a dial that runs on
// an answer about an older chain.
func TestPeerWaitHoldsOnlyWhoWaits(t *testing.T) {
	w := newPeerWait(t)
	w.peer.ctx = t.Context()
	assert.True(t, w.peer.holdsForFilterData(true), "nothing was asked yet")

	w.source.answer(rpc.PeerReadyStart, false)
	mayStart, _ := w.peer.awaitFilterData()
	require.True(t, mayStart)
	assert.False(t, w.peer.holdsForFilterData(true), "a dial after a ready answer")
	assert.True(t, w.peer.holdsForFilterData(false), "a connection the neighbor opened")

	next := *w.peer.Settings()
	next.ImportPolicy = compiledPolicy(t, routepolicy.Ref{Name: "lists:other"})
	mustApplyHotSwappableSettings(t, w.peer, &next, func(dst, src *PeerSettings) { dst.ImportPolicy = src.ImportPolicy })
	assert.True(t, w.peer.holdsForFilterData(true), "a dial after a commit")

	next.ImportPolicy = compiledPolicy(t)
	mustApplyHotSwappableSettings(t, w.peer, &next, func(dst, src *PeerSettings) { dst.ImportPolicy = src.ImportPolicy })
	assert.False(t, w.peer.holdsForFilterData(false), "a peer with no filter")
}

// TestPeerWaitGoneConnectionRestartsWait ends a cycle that began only for a
// connection that is no longer there.
//
// VALIDATES: the cycle ends with ErrTeardown, which owes no backoff, and Ze does
// not dial.
// PREVENTS: a dial by a peer whose filter still has no data.
func TestPeerWaitGoneConnectionRestartsWait(t *testing.T) {
	peer, _, dialed := waitingPeer(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	peer.ctx = ctx
	peer.inboundOnly = true
	err := peer.runOnce()
	require.True(t, errors.Is(err, ErrTeardown), "got %v", err)
	assert.Zero(t, dialed())
}
