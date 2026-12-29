// Design: docs/architecture/update-building.md -- a refresh the reactor answers, asked for before the End-of-RIB.
// RFC: standards/rfc/short/rfc7313.md -- Section 4, no BoRR before the End-of-RIB
// RFC: standards/rfc/short/rfc2918.md -- Section 4, the answer to a ROUTE-REFRESH
// Related: refresh_postponed.go -- answerPostponedRefreshes
package reactor

import (
	"bufio"
	"context"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refreshBeforeEORPeer is a `rib from disable` peer with one configured route, on
// a session where Ze advertised graceful restart and has sent no End-of-RIB.
// enhanced says that both sides advertised enhanced route refresh.
func refreshBeforeEORPeer(t *testing.T, enhanced bool) (*Reactor, *Peer, *recordingConn) {
	t.Helper()
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)
	peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.42", enhanced, acceptAll)
	peer.settings.StaticRoutes = []StaticRoute{{
		Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
	}}
	offer := func(as uint32, extra ...capability.Capability) []capability.Capability {
		caps := []capability.Capability{
			&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
			&capability.ASN4{ASN: as},
			&capability.RouteRefresh{},
		}
		if enhanced {
			caps = append(caps, &capability.EnhancedRouteRefresh{})
		}
		return append(caps, extra...)
	}
	peer.session.negotiateWith(offer(65000, &capability.GracefulRestart{RestartTime: 120}), offer(65001))
	require.True(t, peer.session.localGR)
	peer.negotiated.Store(NewNegotiatedCapabilities(peer.session.negotiated))
	peer.setEncodingContexts(peer.session.negotiated)
	peer.session.initialSyncEOROwed.Store(false)

	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	r.peers[peer.settings.PeerKey()] = peer
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))
	return r, peer, conn
}

// TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB asks the reactor for a refresh
// before Ze sent its End-of-RIB, on a peer that bgp-rib does not feed.
//
// VALIDATES: nothing leaves before the End-of-RIB; after it the peer's worker
// sends one BoRR, the route and one EoRR, however often the peer and the operator
// asked, and also when a script sends the End-of-RIB because of the refresh event
// it was given; `clear bgp rib out` names the postponed family and counts no
// failure; the next connection is owed nothing; a peer without enhanced route
// refresh gets its route at once.
// PREVENTS: a request that gets no answer, because the BoRR was refused and
// nothing asked again.
// Break: return the refusal without postponeEngineRefreshHeld in
// sendEngineRefreshMarker, or drop wakePostponedRefresh from completeEOR.
//
// RFC requirement: RFC7313-4-6 positive -- on a `rib from disable` peer the BoRR is sent once the End-of-RIB is.
// RFC requirement: RFC7313-4-6 negative -- on a `rib from disable` peer no BoRR, route or EoRR leaves before the End-of-RIB.
// RFC requirement: RFC2918-4-3 positive -- a normal ROUTE-REFRESH that arrives before the End-of-RIB is answered with the configured route after it.
func TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB(t *testing.T) {
	whole := []string{"eor", "borr", "route", "eorr"}
	work := func(t *testing.T, peer *Peer) {
		t.Helper()
		ctx, stop := context.WithCancel(t.Context())
		peer.wg.Add(1)
		go peer.readvertiseWorker(ctx)
		t.Cleanup(func() {
			stop()
			peer.wg.Wait()
		})
	}
	answered := func(t *testing.T, conn *recordingConn) {
		t.Helper()
		require.Eventually(t, func() bool {
			return slices.Contains(refreshWireLabels(t, conn.written()), "eorr")
		}, 5*time.Second, time.Millisecond)
		require.Equal(t, whole, refreshWireLabels(t, conn.written()))
	}

	t.Run("peer and operator ask", func(t *testing.T) {
		r, peer, conn := refreshBeforeEORPeer(t, true)
		work(t, peer)
		receiveRefresh(t, peer.session)
		receiveRefresh(t, peer.session)

		resent, refused, peers, err := r.ResendRIBFromDisabledPeers(t.Context(), "*")
		var waits *ribevents.PostponedRefreshError
		require.ErrorAs(t, err, &waits)
		require.NoError(t, waits.Failure)
		require.Equal(t, []ribevents.PostponedRefresh{ribevents.NewPostponedRefresh(
			peer.settings.Address, family.IPv4Unicast, ribevents.RefreshPostponedForEndOfRIB)}, waits.Postponed)
		require.Equal(t, []int{0, 0, 1}, []int{resent, refused, peers})
		require.Empty(t, conn.written(), "nothing leaves before the End-of-RIB")

		require.NoError(t, peer.session.SendUpdate(message.BuildEOR(family.IPv4Unicast)))
		answered(t, conn)
		peer.answerPostponedRefreshes(t.Context())
		require.Equal(t, whole, refreshWireLabels(t, conn.written()), "three requests are one answer")
	})

	t.Run("a script sends the End-of-RIB on the refresh event", func(t *testing.T) {
		_, peer, conn := refreshBeforeEORPeer(t, true)
		work(t, peer)
		events := 0
		peer.session.onMessageReceived = func(_ *Session, _ netip.Addr, kind msgtype.MessageType, _ []byte,
			_ *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection,
			_ BufHandle, _ map[string]any, _ string, _ uint64,
		) bool {
			if kind == msgtype.TypeROUTEREFRESH && direction == rpc.DirectionReceived {
				events++
			}
			return false
		}
		receiveRefresh(t, peer.session)
		require.Equal(t, 1, events, "the event reaches the script while the answer waits")
		require.Empty(t, conn.written())

		require.NoError(t, peer.session.SendUpdate(message.BuildEOR(family.IPv4Unicast)))
		answered(t, conn)
	})

	t.Run("the connection ends first", func(t *testing.T) {
		_, peer, conn := refreshBeforeEORPeer(t, true)
		receiveRefresh(t, peer.session)
		peer.session.writeMu.Lock()
		peer.session.wireWriter = &observedBGPWriter{session: peer.session, writer: conn}
		peer.session.bufWriter = bufio.NewWriter(peer.session.wireWriter)
		peer.session.writeMu.Unlock()

		require.NoError(t, peer.session.SendUpdate(message.BuildEOR(family.IPv4Unicast)))
		require.Empty(t, peer.postponedRefreshWake)
		peer.answerPostponedRefreshes(t.Context())
		require.Equal(t, []string{"eor"}, refreshWireLabels(t, conn.written()))
	})

	t.Run("no enhanced route refresh", func(t *testing.T) {
		_, peer, conn := refreshBeforeEORPeer(t, false)
		receiveRefresh(t, peer.session)
		require.Equal(t, []string{"route"}, refreshWireLabels(t, conn.written()))
	})
}
