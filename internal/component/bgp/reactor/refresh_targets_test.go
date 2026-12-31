// Design: docs/architecture/core-design.md -- Design decisions, 2026-12-18: the reactor lock is released before a peer write
// Related: refresh_targets.go -- chooseRefreshTargets, the selection these tests hold to its lock and its sessions
// Related: session_write.go -- sendRouteRefresh, which refuses a session that left Established
// Related: send_refresh_bound_test.go -- newSendRefreshBoundFixture
package reactor

import (
	"bufio"
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// stalledConn is the socket of a peer that stopped reading. A write reports
// itself on entered and then waits for letGo. Safe for concurrent use.
type stalledConn struct {
	recordingConn
	entered   chan struct{}
	release   chan struct{}
	enterOnce sync.Once
	goOnce    sync.Once
}

func (c *stalledConn) Write(b []byte) (int, error) {
	c.enterOnce.Do(func() { close(c.entered) })
	<-c.release
	return c.recordingConn.Write(b)
}

// letGo is the peer reading again.
func (c *stalledConn) letGo() {
	c.goOnce.Do(func() { close(c.release) })
}

// newStalledRefreshPeer is newSendRefreshBoundFixture with a peer that does not
// read, that negotiated Enhanced Route Refresh, and whose session calls the
// reactor back for each message it sent, as every session a Peer makes does.
func newStalledRefreshPeer(t *testing.T) (*reactorAPIAdapter, *Peer, *stalledConn, *selector.Selector) {
	t.Helper()
	api, peer, _, sel := newSendRefreshBoundFixture(t)
	peer.negotiated.Load().EnhancedRouteRefresh = true

	conn := &stalledConn{entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(conn.letGo)
	session := peer.currentSession()
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, message.MaxMsgLen)
	session.mu.Unlock()
	session.onMessageReceived = session.sourceMessageCallback(api.r.messageReceiverForPeer(peer))
	return api, peer, conn, sel
}

// sendBoundRefresh is the operator's refresh of the one session the fixture has.
func sendBoundRefresh(t *testing.T, api *reactorAPIAdapter, peer *Peer, sel *selector.Selector) error {
	t.Helper()
	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, testSendRefreshSessionID)
	if err != nil {
		return err
	}
	return api.SendRefreshBound(t.Context(), sel, uint16(family.IPv4Unicast.AFI), uint8(family.IPv4Unicast.SAFI), sender)
}

// sendUnboundRefresh sends one unbound ROUTE-REFRESH of subtype for IPv4
// unicast, as the operator.
func sendUnboundRefresh(api *reactorAPIAdapter, sel *selector.Selector, subtype message.RouteRefreshSubtype) error {
	return api.sendRouteRefresh(sel, uint16(family.IPv4Unicast.AFI), uint8(family.IPv4Unicast.SAFI), subtype, plugin.OperatorSender())
}

// awaitRefreshResult returns what a refresh answered, and fails the test when it
// has not answered within signalBound.
func awaitRefreshResult(t *testing.T, answered <-chan error, failure string) error {
	t.Helper()
	select {
	case err := <-answered:
		return err
	case <-time.After(signalBound):
		t.Fatal(failure)
		return nil
	}
}

// VALIDATES: each command that writes a ROUTE-REFRESH leaves r.mu free while its
// write waits on a peer that does not read: a writer of r.mu takes the lock
// before the peer reads anything. The write then completes.
// PREVENTS: one slow peer stalling a config reload, every session that comes up
// or goes down, and behind that first writer every reader of r.mu.
func TestRefreshSendersLeaveTheReactorLockBeforeTheSocket(t *testing.T) {
	for name, tc := range map[string]struct {
		subtype message.RouteRefreshSubtype
		send    func(*testing.T, *reactorAPIAdapter, *Peer, *selector.Selector) error
	}{
		"bound refresh": {message.RouteRefreshNormal, sendBoundRefresh},
		"unbound refresh": {message.RouteRefreshNormal, func(_ *testing.T, api *reactorAPIAdapter, _ *Peer, sel *selector.Selector) error {
			return sendUnboundRefresh(api, sel, message.RouteRefreshNormal)
		}},
		"beginning of refresh": {message.RouteRefreshBoRR, func(_ *testing.T, api *reactorAPIAdapter, _ *Peer, sel *selector.Selector) error {
			return sendUnboundRefresh(api, sel, message.RouteRefreshBoRR)
		}},
		"soft clear": {message.RouteRefreshNormal, func(_ *testing.T, api *reactorAPIAdapter, _ *Peer, sel *selector.Selector) error {
			_, err := api.SoftClearPeer(sel, plugin.OperatorSender())
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			api, peer, conn, sel := newStalledRefreshPeer(t)
			answered := make(chan error, 1)
			go func() { answered <- tc.send(t, api, peer, sel) }()
			awaitSignal(t, conn.entered, "the command never wrote to the peer")

			locked := make(chan struct{})
			go func() {
				api.r.mu.Lock()
				close(locked)
				api.r.mu.Unlock()
			}()
			awaitSignal(t, locked, "a writer of r.mu waits for a peer that does not read: the command holds the lock across its write")
			require.Empty(t, conn.written(), "the write was still pending when the writer took the lock")

			conn.letGo()
			require.NoError(t, awaitRefreshResult(t, answered, "the command never returned after the peer read"))
			require.Equal(t, refreshMarkerWire(tc.subtype), conn.written())
		})
	}
}

// VALIDATES: a bound refresh returns and is counted when a writer of r.mu
// arrives while its write is pending. The write's sent callback reads r.mu on
// the sender's own goroutine (notifyOneMessage), behind that writer.
// PREVENTS: a sender that holds r.mu for reading waiting for itself: its second
// read queues behind the writer, and the writer behind its first. Nothing ends
// that wait, and every later user of r.mu joins it.
func TestBoundRefreshSurvivesQueuedReactorWriter(t *testing.T) {
	api, peer, conn, sel := newStalledRefreshPeer(t)
	answered := make(chan error, 1)
	go func() { answered <- sendBoundRefresh(t, api, peer, sel) }()
	awaitSignal(t, conn.entered, "the refresh never wrote to the peer")

	// The writer keeps the lock until it is told to leave, so r.mu refuses a
	// reader from here on, whether the writer holds it or is queued for it.
	leave := make(chan struct{})
	go func() {
		api.r.mu.Lock()
		<-leave
		api.r.mu.Unlock()
	}()
	requireWriterQueued(t, api.r)
	conn.letGo()
	close(leave)

	require.NoError(t, awaitRefreshResult(t, answered, "the bound refresh waits for itself on r.mu"))
	require.Equal(t, refreshMarkerWire(message.RouteRefreshNormal), conn.written())
	require.Equal(t, uint32(1), peer.counters.refreshSent.Load())
}

// hookedConn records what it is sent and runs onWrite after its first write.
type hookedConn struct {
	recordingConn
	once    sync.Once
	onWrite func()
}

func (c *hookedConn) Write(b []byte) (int, error) {
	n, err := c.recordingConn.Write(b)
	c.once.Do(c.onWrite)
	return n, err
}

// refreshPair is two Established peers on one reactor, so a command that
// matches both writes to one of them while the other is chosen and unwritten.
type refreshPair struct {
	api   *reactorAPIAdapter
	peers [2]*Peer
	conns [2]*hookedConn
}

// newRefreshPair builds the pair. between runs once for each peer whose socket
// took its first write, and is given the index of the other peer.
func newRefreshPair(t *testing.T, between func(pair *refreshPair, other int)) *refreshPair {
	t.Helper()
	pair := &refreshPair{api: &reactorAPIAdapter{r: &Reactor{peers: make(map[netip.AddrPort]*Peer)}}}
	for i, address := range []string{"192.0.2.2", "192.0.2.3"} {
		peer, _ := newEstablishedRecordingPeer(t, address, family.IPv4Unicast)
		negotiated := peer.negotiated.Load()
		negotiated.RouteRefresh = true
		negotiated.EnhancedRouteRefresh = true
		conn := &hookedConn{onWrite: func() { between(pair, 1-i) }}
		session := peer.currentSession()
		session.mu.Lock()
		session.conn = conn
		session.bufWriter = bufio.NewWriterSize(conn, message.MaxMsgLen)
		session.mu.Unlock()
		pair.peers[i], pair.conns[i] = peer, conn
		pair.api.r.peers[peer.Settings().PeerKey()] = peer
	}
	return pair
}

// unboundRefreshCommands are the commands that name peers and no session.
func unboundRefreshCommands() map[string]func(*reactorAPIAdapter) error {
	return map[string]func(*reactorAPIAdapter) error{
		"refresh": func(api *reactorAPIAdapter) error {
			return sendUnboundRefresh(api, selector.All(), message.RouteRefreshNormal)
		},
		"beginning of refresh": func(api *reactorAPIAdapter) error {
			return sendUnboundRefresh(api, selector.All(), message.RouteRefreshBoRR)
		},
		"soft clear": func(api *reactorAPIAdapter) error {
			_, err := api.SoftClearPeer(selector.All(), plugin.OperatorSender())
			return err
		},
	}
}

// VALIDATES: when a chosen peer moves to its next session before the command
// writes to it, the next session receives nothing.
// PREVENTS: a ROUTE-REFRESH reaching a session that did not negotiate it or is
// still exchanging OPENs, which r.mu no longer rules out.
func TestRefreshCommandsNeverWriteToTheNextSession(t *testing.T) {
	for name, send := range unboundRefreshCommands() {
		t.Run(name, func(t *testing.T) {
			var nextConn *recordingConn
			pair := newRefreshPair(t, func(pair *refreshPair, other int) {
				if nextConn != nil {
					return // the second peer's own first write
				}
				peer := pair.peers[other]
				next, conn := newSendRefreshBoundSession(t, peer, testSendRefreshSessionID+1)
				nextConn = conn
				peer.mu.Lock()
				peer.session = next
				peer.mu.Unlock()
				peer.establishedSession.Store(next)
			})

			// The peer left the chosen session, so what the command answers
			// depends on how far that session had ended. The wire is the claim.
			if err := send(pair.api); err != nil {
				require.ErrorIs(t, err, ErrNotConnected)
			}
			require.NotNil(t, nextConn, "no peer was written to, so no session was replaced")
			require.Empty(t, nextConn.written(), "the next session received the refresh chosen for the one before it")
		})
	}
}

// VALIDATES: when a chosen peer is gone before the command writes to it, the
// command answers ErrNotConnected and the other peer is refreshed.
// PREVENTS: a removed peer turning into a silent success, or stopping the
// refresh of the peers that are still there.
func TestRefreshCommandsReportAPeerThatLeft(t *testing.T) {
	for name, send := range unboundRefreshCommands() {
		t.Run(name, func(t *testing.T) {
			left := -1
			pair := newRefreshPair(t, func(pair *refreshPair, other int) {
				left = other
				peer := pair.peers[other]
				session := peer.currentSession()
				session.closeConn()
				peer.mu.Lock()
				peer.session = nil
				peer.mu.Unlock()
			})

			require.ErrorIs(t, send(pair.api), ErrNotConnected)
			require.NotEqual(t, -1, left, "no peer was written to")
			require.Empty(t, pair.conns[left].written())
			require.NotEmpty(t, pair.conns[1-left].written())
		})
	}
}

// openNextConnection does to session what a neighbor does that closes its
// connection and connects again while the peer still holds the session: Event
// 18 and the close, then the accept. It returns the new socket, on which Ze has
// sent its OPEN and waits for the neighbor's.
func openNextConnection(t *testing.T, session *Session) *recordingConn {
	t.Helper()
	session.handleConnectionClose()
	require.Equal(t, fsm.StateIdle, session.State())
	next := &recordingConn{}
	require.NoError(t, session.Accept(next), "the session takes the neighbor's next connection")
	t.Cleanup(session.stopSessionTimers)
	return next
}

// requireOnlyOpen fails unless conn was sent one OPEN and nothing else.
func requireOnlyOpen(t *testing.T, conn *recordingConn) {
	t.Helper()
	messages := splitWireMessages(t, conn.written())
	require.Len(t, messages, 1, "the next connection received more than Ze's OPEN")
	require.Equal(t, byte(msgtype.TypeOPEN), messages[0][message.HeaderLen-1])
}

// VALIDATES: when the neighbor of a chosen peer closes its connection and opens
// the next one on the same session before the command writes to it, that
// connection carries Ze's OPEN alone, the command answers ErrNotConnected, no
// refresh is counted for the peer, and the other peer is refreshed.
// PREVENTS: a ROUTE-REFRESH behind the OPEN of a connection still exchanging
// OPENs, which its neighbor ends (RFC 6608 Section 4), reported as a success.
func TestRefreshCommandsNeverWriteToTheNextConnection(t *testing.T) {
	for name, send := range unboundRefreshCommands() {
		t.Run(name, func(t *testing.T) {
			moved := -1
			var next *recordingConn
			pair := newRefreshPair(t, func(pair *refreshPair, other int) {
				moved = other
				next = openNextConnection(t, pair.peers[other].currentSession())
			})

			require.ErrorIs(t, send(pair.api), ErrNotConnected)
			require.NotNil(t, next, "no peer was written to, so no connection was replaced")
			requireOnlyOpen(t, next)
			require.Zero(t, pair.peers[moved].counters.refreshSent.Load())
			require.Empty(t, pair.conns[moved].written())
			require.NotEmpty(t, pair.conns[1-moved].written())
		})
	}
}

// VALIDATES: the two senders that are handed a session, the drain of a queued
// marker and the request for the peer's own routes, answer ErrNotConnected and
// send nothing when that session holds the neighbor's next connection.
// PREVENTS: either of them writing to a connection still exchanging OPENs.
func TestRefreshOfASessionNeverWritesToItsNextConnection(t *testing.T) {
	for name, send := range map[string]func(*Peer, *Session) error{
		"queued marker": func(peer *Peer, session *Session) error {
			return peer.sendQueuedRefreshMarker(refreshMarkerWire(message.RouteRefreshEoRR), session)
		},
		"request for the peer's routes": func(peer *Peer, session *Session) error {
			return peer.requestRouteRefreshAll(session)
		},
	} {
		t.Run(name, func(t *testing.T) {
			peer, _ := newEstablishedRecordingPeer(t, "192.0.2.2", family.IPv4Unicast)
			peer.negotiated.Load().RouteRefresh = true
			session := peer.currentSession()
			next := openNextConnection(t, session)

			require.ErrorIs(t, send(peer, session), ErrNotConnected)
			requireOnlyOpen(t, next)
			require.Zero(t, peer.counters.refreshSent.Load())
		})
	}
}

// VALIDATES: a queued BoRR on a session that supports Graceful Restart is
// refused, and sends nothing, before the family's End-of-RIB reached the wire.
// The EoRR is not held to that order.
// PREVENTS: sendRouteRefresh, which the drain writes through, leaving out the
// RFC 7313 Section 4 gate that SendRawMessage holds.
func TestQueuedBeginningOfRefreshWaitsForTheEndOfRIB(t *testing.T) {
	peer, conn := newEstablishedRecordingPeer(t, "192.0.2.2", family.IPv4Unicast)
	session := peer.currentSession()
	session.localGR = true

	require.ErrorIs(t, peer.sendQueuedRefreshMarker(refreshMarkerWire(message.RouteRefreshBoRR), session), errBoRRBeforeEOR)
	require.Empty(t, conn.written())

	require.NoError(t, peer.sendQueuedRefreshMarker(refreshMarkerWire(message.RouteRefreshEoRR), session))
	require.Equal(t, refreshMarkerWire(message.RouteRefreshEoRR), conn.written())
}

// VALIDATES: a request owed for refused routes is dropped in silence when the
// session holds the neighbor's next connection: the peer announces its whole
// table on the session that follows.
// PREVENTS: a warning that tells the operator to tear down a session that has
// just ended.
func TestOwedRefreshOfAnEndedConnectionIsNotReported(t *testing.T) {
	logs := captureReactorLog(t)
	rig := newOffLinkRig(t, 65002, offLinkTable)
	rig.peer.negotiated.Store(&NegotiatedCapabilities{RouteRefresh: true})
	requireOffLinkWithdrawal(t, rig.receive(t, offLinkUpdate(65002, offLinkNH))[0])
	rig.attach(onLinkTable)
	require.NoError(t, rig.client.Close())
	rig.session.handleConnectionClose()
	require.True(t, rig.session.owesOffLinkRefresh(), "nothing is owed, so nothing would be sent")

	// Installed directly: an accept reads the host's own address table, which
	// could make the refused next hop unusable again.
	next := &recordingConn{}
	rig.session.mu.Lock()
	rig.session.conn = next
	rig.session.bufWriter = bufio.NewWriterSize(next, message.MaxMsgLen)
	rig.session.mu.Unlock()

	rig.peer.sendOwedRouteRefresh(rig.session, false)

	require.False(t, rig.session.owesOffLinkRefresh(), "the request was attempted")
	require.Empty(t, next.written())
	require.NotContains(t, logs.String(), "could not ask the peer")
}

// VALIDATES: a plugin's BoRR or EoRR bound to a captured session is sent on the
// connection that session is Established on, and is refused with
// errAdjOutSession, sending nothing, once the session holds the neighbor's next
// connection. The session identity and its replay token are then unchanged.
// PREVENTS: a marker that waited for the write path following Ze's OPEN on a
// connection still exchanging OPENs.
func TestBoundMarkerNeverFollowsTheNextConnection(t *testing.T) {
	for name, subtype := range map[string]message.RouteRefreshSubtype{
		"beginning of refresh": message.RouteRefreshBoRR,
		"end of refresh":       message.RouteRefreshEoRR,
	} {
		t.Run(name, func(t *testing.T) {
			fixture, input := selectedRefreshFixture(t)
			peer := fixture.peer
			session := peer.currentSession()
			peer.establishedSession.Store(session)
			send := func(subtype message.RouteRefreshSubtype) error {
				marker := &message.RouteRefresh{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast, Subtype: subtype}
				_, err := session.sendBoundMarker(t.Context(), marker, input.DestinationSession, fixture.owner, peer)
				return err
			}
			// The same token and owner are good until the connection changes.
			require.NoError(t, send(message.RouteRefreshEoRR))
			require.Equal(t, refreshMarkerWire(message.RouteRefreshEoRR), fixture.conn.written())

			next := openNextConnection(t, session)

			require.ErrorIs(t, send(subtype), errAdjOutSession)
			requireOnlyOpen(t, next)
			require.Same(t, session, peer.establishedSession.Load())
			require.Equal(t, input.DestinationSession, session.initialReplay.Load())
		})
	}
}

// VALIDATES: the catch-up of a newly attached process reports nothing when the
// session holds the neighbor's next connection: the peer announces its whole
// table on the session that follows.
// PREVENTS: a missed-event warning for routes the process is about to receive.
func TestCatchUpOfAnEndedConnectionIsNotReported(t *testing.T) {
	logs := rfc5882WarnSink(t)
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	next := openNextConnection(t, peer.currentSession())
	setSessionFacts(peer, true, true)

	peer.catchUpBoundProcesses(testBusNone(), []string{"bgp-rib"},
		&effectivePeerBusDiff{afterRecv: map[string][]string{"bgp-rib": {"update-received"}}})

	requireOnlyOpen(t, next)
	require.NotContains(t, logs.String(), "route refresh not sent")
}

// hookedContext runs hook when a writer first waits for the write path under
// it, on that writer's goroutine and before it holds the path.
type hookedContext struct {
	context.Context
	once sync.Once
	hook func()
}

func (c *hookedContext) Done() <-chan struct{} {
	c.once.Do(c.hook)
	return c.Context.Done()
}

// VALIDATES: a bound refresh whose peer moved on between the choice and the
// write answers an error, counts nothing, and sends nothing to what followed:
// the peer's next session, or the next connection of the chosen one.
// PREVENTS: the bound form relying on r.mu, which it no longer holds, to keep
// the chosen session in place until the write.
func TestBoundRefreshRefusesASessionThatEndedAfterTheChoice(t *testing.T) {
	for name, tc := range map[string]struct {
		move func(*testing.T, *Peer) *recordingConn
		sent func(*testing.T, *recordingConn)
		want error
	}{
		"next session": {
			move: func(t *testing.T, peer *Peer) *recordingConn {
				t.Helper()
				next, conn := newSendRefreshBoundSession(t, peer, testSendRefreshSessionID+1)
				peer.mu.Lock()
				peer.session = next
				peer.mu.Unlock()
				peer.establishedSession.Store(next)
				return conn
			},
			sent: func(t *testing.T, conn *recordingConn) {
				t.Helper()
				require.Empty(t, conn.written())
			},
			want: errAdjOutSession,
		},
		"next connection": {
			move: func(t *testing.T, peer *Peer) *recordingConn {
				t.Helper()
				return openNextConnection(t, peer.currentSession())
			},
			sent: requireOnlyOpen,
			want: ErrInvalidState,
		},
	} {
		t.Run(name, func(t *testing.T) {
			api, peer, chosen, sel := newSendRefreshBoundFixture(t)
			sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, testSendRefreshSessionID)
			require.NoError(t, err)
			var next *recordingConn
			ctx := &hookedContext{Context: t.Context(), hook: func() { next = tc.move(t, peer) }}

			err = api.SendRefreshBound(ctx, sel, uint16(family.IPv4Unicast.AFI), uint8(family.IPv4Unicast.SAFI), sender)

			require.NotNil(t, next, "the refresh never reached the write")
			require.ErrorIs(t, err, tc.want)
			tc.sent(t, next)
			require.Empty(t, chosen.written())
			require.Zero(t, peer.counters.refreshSent.Load())
		})
	}
}
