// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for the local address
// Related: peer_local_address.go -- awaitLocalAddress, addressLostSinceWake
// Related: session_connection.go -- endUnconnected, which ends a session without a connection
// Related: reactor_address_watch.go -- wakeAddressWaits
// Related: peer_address_wait_test.go -- the peer that has no address when it starts

package reactor

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// awaitListening answers the session of a passive peer that waits for its first
// connection, once it is another one than old.
func awaitListening(t *testing.T, peer *Peer, old *Session) *Session {
	t.Helper()
	var session *Session
	require.Eventually(t, func() bool {
		session = peer.currentSession()
		if session == nil || session == old {
			return false
		}
		return session.State() == fsm.StateActive
	}, peerWaitBound, time.Millisecond, "the peer listens")
	return session
}

// acceptFor gives the peer a TCP connection the way a listener does, and answers
// the neighbor's end.
func acceptFor(t *testing.T, peer *Peer) net.Conn {
	t.Helper()
	far, near := collisionProofTCPPair(t)
	require.True(t, (&Reactor{clock: clock.RealClock{}}).acceptOrReject(near, peer, nil))
	return far
}

// TestIdlePeerLosesAddress takes the local address away from a peer in each
// state without a connection that the gate before a start does not cover.
//
// VALIDATES: spec-bgp-local-address-lifecycle: a wake makes the peer ask. While
// the address is there nothing changes: the backoff goes on, and the session
// that listens stays the same. When it is gone the peer reads address-wait, and
// the next wake after its return starts the peer with no backoff.
// PREVENTS: a peer that dials from an address this router lost, one that shows
// passive-wait for hours with no listener open, and one that a wake makes dial
// before its backoff ended.
//
// MUTATION: remove the addressWake case of awaitRetry, and "retry wait" never
// asks. Return retryAddressLost there whatever the answer, and it dials again.
// Remove the addressLost check of Session.Run, and "listening" keeps its
// session. Remove the question after awaitFilterData in Peer.run, and "filter
// data" gets a session.
func TestIdlePeerLosesAddress(t *testing.T) {
	t.Run("retry wait", func(t *testing.T) {
		const reconnectMin = 4 * time.Second
		script := scriptLocalAddress(t, network.AddressPresent, nil)
		peer, source, _ := waitingPeer(t)
		source.answer(rpc.PeerReadyStart, false)
		peer.settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
		var dials atomic.Int32
		peer.SetDialer(reasonDialer(func(context.Context) (net.Conn, error) {
			dials.Add(1)
			return nil, syscall.ECONNREFUSED
		}))
		peer.setReconnectDelay(reconnectMin, time.Hour)
		clk := newBackoffClock()
		peer.SetClock(clk)
		t.Cleanup(startAndStop(t, peer))
		requireBackoffBase(t, clk.awaitWait(t), reconnectMin, "the first failed dial")

		asked := script.questions()
		peer.wakeAddress()
		require.Eventually(t, func() bool { return script.questions() == asked+1 },
			peerWaitBound, time.Millisecond, "a wake makes the peer ask")
		clk.requireNoWait(t, "a peer that has its address goes on with the same wait")

		script.answer(network.AddressAbsent)
		peer.wakeAddress()
		require.Equal(t, localAddressAskInterval, clk.awaitWait(t), "the next wait is the one for the address")
		requireAddressWait(t, peer)
		require.Equal(t, int32(1), dials.Load(), "neither wake makes the peer dial")

		script.answer(network.AddressPresent)
		peer.wakeAddress()
		requireBackoffBase(t, clk.awaitWait(t), reconnectMin, "the first failed dial after the wait")
		require.Equal(t, int32(2), dials.Load())
		assert.False(t, awaitsAddress(peer))
	})

	t.Run("listening", func(t *testing.T) {
		script := scriptLocalAddress(t, network.AddressPresent, nil)
		w := startPeerWait(t, addressed)
		first := awaitListening(t, w.peer, nil)

		asked := script.questions()
		w.peer.wakeAddress()
		require.Eventually(t, func() bool { return script.questions() == asked+1 },
			peerWaitBound, time.Millisecond, "a wake makes the session ask")
		require.Same(t, first, awaitListening(t, w.peer, nil), "a session on its address goes on")

		script.answer(network.AddressAbsent)
		w.peer.wakeAddress()
		requireAddressWait(t, w.peer)
		require.Nil(t, w.peer.currentSession())
		reason := first.closeReason.Load()
		require.NotNil(t, reason)
		require.ErrorIs(t, *reason, ErrTeardown, "the end of the session is no failure that owes a backoff")

		script.answer(network.AddressPresent)
		w.peer.wakeAddress()
		awaitListening(t, w.peer, first)
		require.False(t, awaitsAddress(w.peer))
		delayOpenReadType(t, acceptFor(t, w.peer), 1)
	})

	t.Run("filter data", func(t *testing.T) {
		script := scriptLocalAddress(t, network.AddressPresent, nil)
		w := startPeerWait(t, func(settings *PeerSettings, _ *Reactor, _ *scriptedReadiness) {
			settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
		})
		w.requireReason(t)

		script.answer(network.AddressAbsent)
		w.ready()
		requireAddressWait(t, w.peer)
		require.Nil(t, w.peer.currentSession(), "a peer without its address must not start")

		script.answer(network.AddressPresent)
		w.peer.wakeAddress()
		awaitListening(t, w.peer, nil)
	})
}

// TestPeerAsksTheKernel asks about two addresses with no script in place.
//
// VALIDATES: spec-bgp-local-address-lifecycle: the question of a peer goes to the
// kernel. The loopback address lets the peer start, and an address of the
// documentation range (RFC 5737), which no host has, does not.
// PREVENTS: a wait that is built and tested, and that no peer of a router enters.
//
// MUTATION: make askLocalAddress answer AddressPresent always.
func TestPeerAsksTheKernel(t *testing.T) {
	for local, want := range map[string]bool{testWaitAddress: true, "192.0.2.1": false} {
		settings := NewPeerSettings(mustParseAddr("192.0.2.2"), 65000, 65001, 0x01010101)
		settings.LocalAddress = netip.MustParseAddr(local)
		asked, allows := NewPeer(settings).localAddressAllowsStart()
		assert.Equal(t, settings.LocalAddress, asked)
		assert.Equal(t, want, allows, local)
	}
}

// TestConnectionMeetsLostAddress puts a connection on either side of the end of
// a listening session.
//
// VALIDATES: spec-bgp-local-address-lifecycle: a connection that is up first
// keeps its session, and the loss of the address changes nothing about it. One
// that comes after the end is not taken by the ended session: it stays open, and
// the peer refuses it with a Cease, Connection Rejected.
// PREVENTS: a session closed under a neighbor that has just connected, and a
// connection that nobody answers.
//
// MUTATION: remove the conn check of endUnconnected, and "connection first"
// loses its session. Remove the Store of endUnconnected and the seal of
// beginTeardown, and "loss first" has its connection taken.
func TestConnectionMeetsLostAddress(t *testing.T) {
	t.Run("connection first", func(t *testing.T) {
		script := scriptLocalAddress(t, network.AddressPresent, nil)
		w := startPeerWait(t, addressed)
		session := awaitListening(t, w.peer, nil)
		far := acceptFor(t, w.peer)
		delayOpenReadType(t, far, 1)

		script.answer(network.AddressAbsent)
		w.peer.wakeAddress()
		require.False(t, session.endUnconnected())
		require.False(t, session.tearingDown.Load())
		require.Same(t, session, w.peer.currentSession())
		require.Equal(t, fsm.StateOpenSent, session.State())
		assert.False(t, awaitsAddress(w.peer))
	})

	t.Run("loss first", func(t *testing.T) {
		script := scriptLocalAddress(t, network.AddressPresent, nil)
		w := startPeerWait(t, addressed)
		session := awaitListening(t, w.peer, nil)
		script.answer(network.AddressAbsent)
		w.peer.wakeAddress()
		requireAddressWait(t, w.peer)

		far, near := collisionProofTCPPair(t)
		require.ErrorIs(t, session.Accept(near), ErrSessionTearingDown)
		require.True(t, (&Reactor{clock: clock.RealClock{}}).acceptOrReject(near, w.peer, nil))
		requireConnectionRejected(t, far)
	})
}

// TestConnectionRacesLostAddress lets a connection arrive at the moment the
// address goes away, many times.
//
// VALIDATES: spec-bgp-local-address-lifecycle: whatever the order, the neighbor
// reads one answer: the OPEN of the session that took it, or a Cease, Connection
// Rejected.
// PREVENTS: a connection that is lost between the session that ends and the wait
// that follows it.
//
// MUTATION: close the session outside the s.mu hold that checks s.conn in
// endUnconnected, and a connection can close with neither answer.
func TestConnectionRacesLostAddress(t *testing.T) {
	script := scriptLocalAddress(t, network.AddressPresent, nil)
	for range 50 {
		script.answer(network.AddressPresent)
		w := newPeerWait(t, addressed)
		stop := startAndStop(t, w.peer)
		awaitListening(t, w.peer, nil)

		var lost sync.WaitGroup
		lost.Go(func() {
			script.answer(network.AddressAbsent)
			w.peer.wakeAddress()
		})
		far := acceptFor(t, w.peer)
		lost.Wait()

		require.NoError(t, far.SetReadDeadline(time.Now().Add(peerWaitBound)))
		header := make([]byte, message.HeaderLen)
		_, err := io.ReadFull(far, header)
		require.NoError(t, err, "the neighbor gets an answer")
		switch header[18] {
		case 1:
			require.NotNil(t, w.peer.currentSession(), "the session that sent the OPEN goes on")
		case 3:
			code := make([]byte, 2)
			_, err = io.ReadFull(far, code)
			require.NoError(t, err)
			require.Equal(t, []byte{byte(message.NotifyCease), message.NotifyCeaseConnectionRejected}, code)
			requireAddressWait(t, w.peer)
		default:
			t.Fatalf("the neighbor read a message of type %d", header[18])
		}
		stop()
	}
}

// wakeSeenByListener opens the sockets of a reactor, and records whether peer
// had a wake pending when each opened.
type wakeSeenByListener struct {
	peer  *Peer
	mu    sync.Mutex
	woken []bool
}

func (f *wakeSeenByListener) Listen(ctx context.Context, transport, address string) (net.Listener, error) {
	f.mu.Lock()
	f.woken = append(f.woken, len(f.peer.addressWake) != 0)
	f.mu.Unlock()
	return network.RealListenerFactory{}.Listen(ctx, transport, address)
}

// TestAddressWatchWakesIdlePeers applies a change of the address table to a
// reactor with an idle peer and one whose session is Established.
//
// VALIDATES: spec-bgp-local-address-lifecycle: each read wakes the idle peer,
// after the listener on the new address is open. The Established peer gets no
// wake. A read that fails wakes nobody.
// PREVENTS: a peer that waits 10 seconds for an address that is already there, a
// passive peer that starts before its listener, and a loss of the address that
// reaches a running session.
//
// MUTATION: remove the call of wakeAddressWaits from apply, and the idle peer has
// no wake. Move it before the loop over current, and the listener sees the wake.
// Remove the check of the state, and the Established peer has one.
func TestAddressWatchWakesIdlePeers(t *testing.T) {
	table := &fakeAddressTable{}
	table.install(t)
	r := newIfaceTestReactor(t)
	addPeer := func(address string) *Peer {
		settings := NewPeerSettings(netip.MustParseAddr(address), 65000, 65001, 0x01010101)
		settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
		peer := NewPeer(settings)
		r.mu.Lock()
		r.peers[settings.PeerKey()] = peer
		r.mu.Unlock()
		return peer
	}
	idle, established := addPeer("192.0.2.2"), addPeer("192.0.2.3")
	established.state.Store(int32(PeerStateEstablished))
	factory := &wakeSeenByListener{peer: idle}
	r.SetListenerFactory(factory)

	worker := &addressSync{r: r}
	worker.apply()
	require.Len(t, idle.addressWake, 1, "the first read wakes too")
	<-idle.addressWake

	table.set([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")})
	worker.apply()
	require.True(t, listening(r, netip.MustParseAddr(testWaitAddress)))
	require.Equal(t, []bool{false}, factory.woken, "the listener opens before the wake")
	require.Len(t, idle.addressWake, 1)
	<-idle.addressWake

	readAddressTable = func() ([]netip.Prefix, error) { return nil, errors.New("netlink is out of buffers") }
	worker.apply()
	require.Empty(t, idle.addressWake, "a failed read says nothing about an address")
	require.Empty(t, established.addressWake, "an Established session is left alone")
}

// TestAddressAbsentRefusalSaysWhy refuses the connection of a peer that waits for
// its local address.
//
// VALIDATES: spec-bgp-local-address-lifecycle: the operator reads one warning
// that says the address is absent, and show errors gets no event.
// PREVENTS: a line that says the peer is held down, which sends the operator to
// look for a disable nobody typed.
//
// MUTATION: pass inboundRefusedShutdown in refuseUnaddressedInbound.
func TestAddressAbsentRefusalSaysWhy(t *testing.T) {
	_, peer, log, _ := refusalTestPeer(t)
	conn := newReplacementTestConn(t, replacementTestPeer+":50000")
	require.Equal(t, inboundKept, peer.setInboundConnection(conn))

	peer.refuseUnaddressedInbound()

	require.True(t, conn.closed.Load())
	lines := refusalLines(log)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], "no interface of this router has the local address configured for this peer")
	require.Empty(t, report.Errors(0))
}

// TestHeldRefusalCarriesTheTTLOfThePeer refuses a TCP connection of a held peer
// with GTSM. TestRefusalCarriesTheTTLOfThePeer explains the method.
//
// VALIDATES: refuseHeldInbound applies the settings of the peer before it writes.
// PREVENTS: a neighbor with GTSM dropping the Cease, because it carries the
// default TTL.
//
// MUTATION: remove the tuneRefusedConnection call from refuseHeldInbound, or move
// it after rejectInboundConnection.
func TestHeldRefusalCarriesTheTTLOfThePeer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Ze sets the TTL of a socket on Linux only (internal/core/network/ttl_other.go)")
	}
	const gtsm = 255
	r, _ := refusedTestReactor(t)
	peer := addRefusedTestPeer(r, refusedTestPeer, func(settings *PeerSettings) {
		settings.OutTTL = gtsm
	})
	neighbor, accepted := collisionProofTCPPair(t)
	tcp, isTCP := accepted.(*net.TCPConn)
	require.True(t, isTCP)
	socket, err := tcp.File()
	require.NoError(t, err)
	t.Cleanup(func() { _ = socket.Close() }) // The test closes it first.
	require.NotEqual(t, gtsm, socketTTL(t, socket), "precondition: the socket already has the TTL")

	require.Equal(t, inboundKept, peer.setInboundConnection(accepted))
	peer.refuseUnaddressedInbound()

	require.Equal(t, gtsm, socketTTL(t, socket))
	// The neighbor reads the end of the connection once both descriptors closed.
	require.NoError(t, socket.Close())
	requireConnectionRejected(t, neighbor)
}
