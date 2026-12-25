// Design: docs/architecture/api/process-protocol.md -- bound ROUTE-REFRESH operator and process provenance.
// Related: reactor_api_forward.go -- SendRefreshBound and sendRouteRefreshContext.
package reactor

import (
	"bufio"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
)

func newSendRefreshBoundSession(t *testing.T, peer *Peer, sessionID uint64) (*Session, *recordingConn) {
	t.Helper()
	session := NewSession(peer.settings)
	session.negotiated = forwardFixtureNegotiation(peer)
	session.negotiated.RouteRefresh = true
	session.initialReplay.Store(sessionID)
	require.NoError(t, session.fsm.Event(fsm.EventManualStart))
	require.NoError(t, session.fsm.Event(fsm.EventTCPConnectionConfirmed))
	require.NoError(t, session.fsm.Event(fsm.EventBGPOpen))
	require.NoError(t, session.fsm.Event(fsm.EventKeepaliveMsg))
	require.Equal(t, fsm.StateEstablished, session.fsm.State())

	conn := &recordingConn{}
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, message.MaxMsgLen)
	session.mu.Unlock()
	return session, conn
}

const testSendRefreshSessionID uint64 = 41

func newSendRefreshBoundFixture(t *testing.T) (*reactorAPIAdapter, *Peer, *recordingConn, *selector.Selector) {
	t.Helper()
	r := &Reactor{peers: make(map[netip.AddrPort]*Peer)}
	settings := &PeerSettings{
		Connection: ConnectionBoth,
		Address:    netip.MustParseAddr("192.0.2.2"),
		LocalAS:    65000,
		PeerAS:     65001,
		RouterID:   0x01020302,
	}
	peer := NewPeer(settings)
	peer.state.Store(int32(PeerStateEstablished))
	peer.negotiated.Store(&NegotiatedCapabilities{
		families:     map[family.Family]bool{family.IPv4Unicast: true},
		RouteRefresh: true,
	})
	session, conn := newSendRefreshBoundSession(t, peer, testSendRefreshSessionID)
	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()
	peer.establishedSession.Store(session)
	peer.SetReactor(r)
	r.peers[peer.Settings().PeerKey()] = peer

	return &reactorAPIAdapter{r: r}, peer, conn, selector.Addr(settings.Address)
}

// VALIDATES: A destination-bound operator sender with no plugin
// OriginProducerFromContext sends a normal ROUTE-REFRESH wire frame to the
// captured session and increments the peer refresh counter.
// PREVENTS: Operator `request bgp reset ... soft in` failing with
// "origin producer lacks its authenticated process incarnation".
func TestSendRefreshBoundOperatorSendsToCapturedSession(t *testing.T) {
	api, peer, conn, sel := newSendRefreshBoundFixture(t)

	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, testSendRefreshSessionID)
	require.NoError(t, err)

	err = api.SendRefreshBound(t.Context(), sel, uint16(family.IPv4Unicast.AFI), uint8(family.IPv4Unicast.SAFI), sender)
	require.NoError(t, err)

	want := message.PackTo(&message.RouteRefresh{
		AFI:     family.IPv4Unicast.AFI,
		SAFI:    family.IPv4Unicast.SAFI,
		Subtype: message.RouteRefreshNormal,
	}, nil)
	require.Equal(t, want, conn.written())
	require.Equal(t, uint32(1), peer.counters.refreshSent.Load())
}

// VALIDATES: A destination-bound operator sender fails closed with
// errAdjOutSession and writes nothing when the peer's captured session has
// been replaced by a successor session.
// PREVENTS: An operator bound refresh leaking onto a successor BGP session.
func TestSendRefreshBoundOperatorRefusesChangedSession(t *testing.T) {
	api, peer, origConn, sel := newSendRefreshBoundFixture(t)

	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, testSendRefreshSessionID)
	require.NoError(t, err)

	successor, successorConn := newSendRefreshBoundSession(t, peer, testSendRefreshSessionID+1)
	peer.mu.Lock()
	peer.session = successor
	peer.mu.Unlock()
	peer.establishedSession.Store(successor)

	err = api.SendRefreshBound(t.Context(), sel, uint16(family.IPv4Unicast.AFI), uint8(family.IPv4Unicast.SAFI), sender)
	require.ErrorIs(t, err, errAdjOutSession)
	require.Empty(t, origConn.written())
	require.Empty(t, successorConn.written())
	require.Zero(t, peer.counters.refreshSent.Load())
}

// VALIDATES: A destination-bound plugin process sender without
// OriginProducerFromContext still fails closed with the missing process
// incarnation error even when the peer grants refresh send permission.
// PREVENTS: Operator bypass weakening plugin process provenance enforcement.
func TestSendRefreshBoundProcessRequiresOriginProducer(t *testing.T) {
	const procName = "bgp-rib"
	api, peer, conn, sel := newSendRefreshBoundFixture(t)

	addTestPeerBusGrant(peer.settings, testPeerEndpointGrant{
		Name: procName,
		Send: []string{"refresh"},
	})
	publishTestBusGraph(t, api.r)
	peer.refreshForwardFacts()

	sender, err := plugin.SenderOf(keytest.Default(procName)).WithDestination(peer.sourceOwner, testSendRefreshSessionID)
	require.NoError(t, err)

	err = api.SendRefreshBound(t.Context(), sel, uint16(family.IPv4Unicast.AFI), uint8(family.IPv4Unicast.SAFI), sender)
	require.ErrorContains(t, err, "origin producer lacks its authenticated process incarnation")
	require.Empty(t, conn.written())
	require.Zero(t, peer.counters.refreshSent.Load())
}

// VALIDATES: An unbound operator sender (owner == 0 and session == 0) fails
// closed with errAdjOutSession on SendRefreshBound and writes nothing.
// PREVENTS: Unbound operator requests bypassing destination capture on the
// bound refresh rail.
func TestSendRefreshBoundUnboundOperatorFailsClosed(t *testing.T) {
	api, peer, conn, sel := newSendRefreshBoundFixture(t)

	err := api.SendRefreshBound(t.Context(), sel, uint16(family.IPv4Unicast.AFI), uint8(family.IPv4Unicast.SAFI), plugin.OperatorSender())
	require.ErrorIs(t, err, errAdjOutSession)
	require.Empty(t, conn.written())
	require.Zero(t, peer.counters.refreshSent.Load())
}
