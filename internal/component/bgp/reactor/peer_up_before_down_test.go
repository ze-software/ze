// Design: docs/architecture/behavior/peer-lifecycle.md -- a held session hears its up before its down
// Related: peer_up_delivery.go -- peerUpDelivery.claim, Peer.settlePeerUp
// Related: update_delay.go -- runHeldInitialUpdates, runHeldPeerUpDelivery
// Related: peer_removal.go -- removalLocked, completeRemovals

package reactor

import (
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// upDownEvent is one thing a process heard of a session. connection names the
// session, and is zero for an UPDATE.
type upDownEvent struct {
	what       string
	connection uint64
}

// upDownRecorder records what a process hears, in order. When block is not nil, the
// handler of an up stays in it until block is closed, and records "up-began" first.
type upDownRecorder struct {
	mu     sync.Mutex
	events []upDownEvent
	block  chan struct{}
}

func (o *upDownRecorder) add(what string, connection uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, upDownEvent{what: what, connection: connection})
}

func (o *upDownRecorder) heard() []upDownEvent {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.events)
}

func (o *upDownRecorder) OnPeerEstablished(peer *Peer) {
	info := establishedPeerInfo(peer)
	if info.State != plugin.PeerStateEstablished {
		o.add("up-with-wrong-state", info.ConnectionID)
	}
	if o.block != nil {
		o.add("up-began", info.ConnectionID)
		<-o.block
	}
	o.add("up", info.ConnectionID)
}

func (o *upDownRecorder) OnPeerClosed(_ *Peer, closed sessionClose) {
	o.add("down", closed.connectionID)
}

// heldUpDownSession is one Established session that a startup hold keeps, beside a
// neighbor that never comes up, so only the bound ends the hold.
type heldUpDownSession struct {
	peer     *Peer
	session  *Session
	clock    *sim.FakeClock
	recorder *upDownRecorder
	leave    *sessionLeave
}

const heldUpDownBound = 30 * time.Second

func newHeldUpDownSession(t *testing.T, block chan struct{}) *heldUpDownSession {
	t.Helper()
	r := &Reactor{}
	h := &heldUpDownSession{
		clock:    updateDelayClock(),
		recorder: &upDownRecorder{block: block},
		leave:    &sessionLeave{signal: make(chan struct{}), selected: true},
	}
	h.peer = updateDelayGRPeer(r, 1)
	h.session = h.peer.currentSession()
	// The leave half of the callback that Peer.runOnce installs before the first event.
	h.session.fsm.SetCallback(func(from, to fsm.State, event fsm.Event) {
		if from == fsm.StateEstablished {
			h.peer.leaveSession(h.session, h.leave, from, to, event)
		}
	})
	for _, event := range []fsm.Event{fsm.EventManualStart, fsm.EventTCPConnectionConfirmed, fsm.EventBGPOpen, fsm.EventKeepaliveMsg} {
		require.NoError(t, h.session.fsm.Event(event))
	}
	require.Equal(t, fsm.StateEstablished, h.session.fsm.State())
	r.addPeerObserver(h.recorder)
	require.True(t, r.updateDelay.arm(t.Context(), h.clock,
		UpdateDelay{MaxDelay: heldUpDownBound}, []*Peer{h.peer, updateDelayGRPeer(r, 1)}))
	h.peer.startEstablishedSession(h.session)
	require.True(t, updateDelayHolding(r), "setup: the hold keeps the session")
	require.Empty(t, h.recorder.heard(), "setup: the hold keeps the up back")
	return h
}

// end ends the session the way Peer.runOnce does once Session.Run returned, with one
// UPDATE still buffered for the delivery worker.
func (h *heldUpDownSession) end() {
	delivered := make(chan struct{})
	buffered := make(chan deliveryItem, 1)
	buffered <- deliveryItem{}
	go func() {
		defer close(delivered)
		for range buffered {
			h.recorder.add("update", 0)
		}
	}()
	close(h.session.done)
	h.peer.sessionDown(h.session, &receivePublication{done: delivered}, buffered, delivered, h.leave)
}

func (h *heldUpDownSession) phase() sessionUpPhase {
	h.peer.mu.RLock()
	defer h.peer.mu.RUnlock()
	return h.peer.upPhaseLocked(h.session)
}

// TestHeldSessionThatEndsHearsItsUpBeforeItsDown ends a session while the startup
// hold keeps its up back, after the plugins got an UPDATE of it.
//
// VALIDATES: the plugins hear the UPDATE, then one up and then one down, both with
// the identity of that session. The release of the hold tells them nothing more, and
// a reload reads the session as closing all along.
// PREVENTS: a down that bgp-rib ignores, because it learns a session from its up
// alone. The routes of the neighbor then stay, are elected at the end of the
// deferral, and nothing removes the ones that the neighbor does not send again.
// MUTATION: drop the settlePeerUp call in Peer.sessionDown (peer_session_end.go).
// The down then comes with no up.
// MUTATION: have peerUpDelivery.claim answer true always (peer_up_delivery.go). The
// late delivery of the hold then tells a second up, after the down.
// MUTATION: drop the sessionUpClosing guard of Peer.markSessionUp. The phase then
// ends as delivered.
func TestHeldSessionThatEndsHearsItsUpBeforeItsDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHeldUpDownSession(t, nil)
		h.end()
		want := []upDownEvent{
			{what: "update"},
			{what: "up", connection: h.session.connectionID},
			{what: "down", connection: h.session.connectionID},
		}
		require.Equal(t, want, h.recorder.heard())
		require.Equal(t, sessionUpClosing, h.phase())

		h.session.endInitialSync()
		h.clock.Add(heldUpDownBound)
		// A release that took the session before it ended, and whose goroutine runs
		// only now.
		runHeldPeerUpDelivery(h.peer, h.session, h.session.peerUpDelivery.Load())
		synctest.Wait()
		require.Equal(t, want, h.recorder.heard(), "the end of the session refuses a delivery that had not started")
		require.Equal(t, sessionUpClosing, h.phase())
	})
}

// TestSessionEndWaitsForTheUpBeingDelivered ends a session while the release of the
// hold is telling a plugin that it is up.
//
// VALIDATES: the down waits until the handler of the up returned, so the order is up,
// then down. The bubble says when every goroutine waits, so no time decides it.
// PREVENTS: a down that overtakes the up. bgp-rib then holds a dead session as up,
// and the next session of the neighbor gets no peer-up replay.
// MUTATION: drop the wait for delivery.settled in Peer.settlePeerUp
// (peer_up_delivery.go). The down is then heard while the up is still delivered.
func TestSessionEndWaitsForTheUpBeingDelivered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		block := make(chan struct{})
		h := newHeldUpDownSession(t, block)
		h.clock.Add(heldUpDownBound)
		synctest.Wait()
		began := upDownEvent{what: "up-began", connection: h.session.connectionID}
		require.Equal(t, []upDownEvent{began}, h.recorder.heard(), "setup: the release delivers the up")

		ended := make(chan struct{})
		go func() {
			defer close(ended)
			h.end()
		}()
		synctest.Wait()
		require.Equal(t, []upDownEvent{began, {what: "update"}}, h.recorder.heard(),
			"no down while the up is being delivered")

		close(block)
		<-ended
		require.Equal(t, []upDownEvent{
			began,
			{what: "update"},
			{what: "up", connection: h.session.connectionID},
			{what: "down", connection: h.session.connectionID},
		}, h.recorder.heard())
		require.Equal(t, sessionUpClosing, h.phase(), "a late up does not reopen a closing session")
		h.session.endInitialSync()
	})
}

// peerRemovedRecorder puts the down of a removal into what the process heard.
type peerRemovedRecorder struct{ heard *upDownRecorder }

func (o peerRemovedRecorder) CapturePeerStateChange(peer *plugin.PeerInfo, _ rpc.SessionState, reason string) func() {
	connection := peer.ConnectionID
	return func() { o.heard.add(reason, connection) }
}

// remove removes the peer as every removal path does, with no Cease: the session ends
// only when the test ends it, which is the order that a slow run loop gives.
func (h *heldUpDownSession) remove() {
	r := h.peer.reactor
	r.removalEvents = peerRemovedRecorder{heard: h.recorder}
	r.mu.Lock()
	removal := r.removalLocked(h.peer, peerStop{})
	r.mu.Unlock()
	r.completeRemovals(removal)
}

// TestKeptUpOfARemovedPeerIsNeverDelivered ends a session whose up the startup hold
// keeps back, after its peer was removed.
//
// VALIDATES: the plugins hear no up of that session, neither from its end nor from the
// release of the hold. The down of the removal comes first.
// PREVENTS: an up after the down of the removal. The delivery graph then loses the peer,
// the down of the session reaches nobody, and bgp-rib holds the removed neighbor as up
// until ze restarts.
// MUTATION: drop the removed guard of Peer.deliverPeerUp (peer_up_delivery.go).
func TestKeptUpOfARemovedPeerIsNeverDelivered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHeldUpDownSession(t, nil)
		h.remove()
		removed := upDownEvent{what: rpc.ReasonPeerRemoved, connection: h.session.connectionID}
		require.Equal(t, []upDownEvent{removed}, h.recorder.heard())

		h.end()
		want := []upDownEvent{removed, {what: "update"}, {what: "down", connection: h.session.connectionID}}
		require.Equal(t, want, h.recorder.heard(), "the end of the session delivers no up")

		h.releaseLate()
		require.Equal(t, want, h.recorder.heard(), "the release of the hold delivers no up")
	})
}

// TestKeptUpIsDeliveredWhenTheReactorStops ends a session whose up the startup hold
// keeps back, after its reactor began to stop.
//
// VALIDATES: the peer is still in the delivery graph, so the plugins hear its up once,
// and then its down.
// PREVENTS: a bgp-rib that outlives the reactor and keeps the routes of that session,
// because it ignores a down without an up.
// MUTATION: read stopping in place of removed in Peer.deliverPeerUp (peer_up_delivery.go).
func TestKeptUpIsDeliveredWhenTheReactorStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHeldUpDownSession(t, nil)
		h.peer.stopping.Store(true) // As Reactor.stop marks it.
		h.end()
		want := []upDownEvent{
			{what: "update"},
			{what: "up", connection: h.session.connectionID},
			{what: "down", connection: h.session.connectionID},
		}
		require.Equal(t, want, h.recorder.heard())

		h.releaseLate()
		require.Equal(t, want, h.recorder.heard(), "the release of the hold delivers no second up")
	})
}

// releaseLate ends the hold after the session ended, and runs the delivery that the
// release owes.
func (h *heldUpDownSession) releaseLate() {
	h.session.endInitialSync()
	h.clock.Add(heldUpDownBound)
	runHeldPeerUpDelivery(h.peer, h.session, h.session.peerUpDelivery.Load())
	synctest.Wait()
}

// TestReleaseAfterARemovalDeliversNoUp lets the hold end after the peer was removed
// and before its session ended.
//
// VALIDATES: the release delivers no up, so the down of the removal stays the last word.
// PREVENTS: the same neighbor held as up, when the bound passes in that window.
// MUTATION: check removed in Peer.settlePeerUp in place of Peer.deliverPeerUp
// (peer_up_delivery.go).
func TestReleaseAfterARemovalDeliversNoUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHeldUpDownSession(t, nil)
		h.remove()
		h.clock.Add(heldUpDownBound)
		synctest.Wait()
		require.False(t, updateDelayHolding(h.peer.reactor), "setup: the bound ended the hold")
		require.Equal(t, []upDownEvent{{what: rpc.ReasonPeerRemoved, connection: h.session.connectionID}}, h.recorder.heard())
		h.end()
		h.session.endInitialSync()
	})
}

// TestRemovalWaitsForTheUpBeingDelivered removes a peer while a plugin is told that its
// session is up: by the release of the hold, or by the end of the session.
//
// VALIDATES: the down of the removal waits until the handler of the up returned.
// PREVENTS: a down of the removal that overtakes the up of the same session.
// MUTATION: drop the awaitClaimedPeerUp call in Reactor.completeRemovals
// (peer_removal.go).
// MUTATION: wait for returned in place of settled in Session.awaitClaimedPeerUp
// (peer_up_delivery.go). The case "end of the session" is then red, because the hold
// closed returned when it gave the up away.
func TestRemovalWaitsForTheUpBeingDelivered(t *testing.T) {
	for _, tc := range []struct {
		name    string
		deliver func(h *heldUpDownSession)
		ends    bool // deliver ends the session.
	}{
		{"release of the hold", func(h *heldUpDownSession) { h.clock.Add(heldUpDownBound) }, false},
		{"end of the session", (*heldUpDownSession).end, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				block := make(chan struct{})
				h := newHeldUpDownSession(t, block)
				delivered := make(chan struct{})
				go func() {
					defer close(delivered)
					tc.deliver(h)
				}()
				synctest.Wait()
				before := h.recorder.heard()
				began := upDownEvent{what: "up-began", connection: h.session.connectionID}
				require.Equal(t, began, before[len(before)-1], "setup: the up is being delivered")

				removed := make(chan struct{})
				go func() {
					defer close(removed)
					h.remove()
				}()
				synctest.Wait()
				require.Equal(t, before, h.recorder.heard(), "no down while the up is being delivered")

				close(block)
				<-removed
				<-delivered
				if !tc.ends {
					h.end()
				}
				h.session.endInitialSync()
				heard := h.recorder.heard()
				up := slices.Index(heard, upDownEvent{what: "up", connection: h.session.connectionID})
				down := slices.Index(heard, upDownEvent{what: rpc.ReasonPeerRemoved, connection: h.session.connectionID})
				require.GreaterOrEqual(t, up, 0, "an up that began is finished")
				require.Greater(t, down, up, "the down of the removal comes after the up")
			})
		})
	}
}
