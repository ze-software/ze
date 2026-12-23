// Design: docs/architecture/wire/messages.md -- ROUTE-REFRESH, whose capability and whose families decide
// RFC: standards/rfc/short/rfc2918.md -- Section 4, answering and sending a ROUTE-REFRESH
// Related: session_handlers.go -- handleRouteRefresh, the answer to a received request
// Related: reactor_api_forward.go -- sendRouteRefreshContext, the requests ze sends
// Related: refresh_targets.go -- refreshFamilyRefused
package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
)

// newOneSidedRefreshPeer is an Established `rib from disable` peer with one
// static route, on a session where the Route Refresh capability was advertised
// by ze when local is set and by the peer when remote is.
func newOneSidedRefreshPeer(t *testing.T, local, remote bool) (*Peer, *recordingConn, netip.Prefix) {
	t.Helper()
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)
	peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.40", false, acceptAll)
	prefix := netip.MustParsePrefix("203.0.113.0/24")
	peer.settings.StaticRoutes = []StaticRoute{
		{Prefix: prefix, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
	}

	offer := func(as uint32, routeRefresh bool) []capability.Capability {
		caps := []capability.Capability{
			&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
			&capability.ASN4{ASN: as},
		}
		if routeRefresh {
			caps = append(caps, &capability.RouteRefresh{})
		}
		return caps
	}
	peer.session.negotiateWith(offer(65000, local), offer(65001, remote))
	peer.negotiated.Store(NewNegotiatedCapabilities(peer.session.negotiated))
	peer.setEncodingContexts(peer.session.negotiated)

	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	r.peers[peer.settings.PeerKey()] = peer
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))
	return peer, conn, prefix
}

// receiveRefresh gives the session a ROUTE-REFRESH for IPv4 unicast as its read
// loop does.
func receiveRefresh(t *testing.T, session *Session) {
	t.Helper()
	body := []byte{0, 1, 0, 1}
	header := &message.Header{Length: uint16(message.HeaderLen + len(body)), Type: msgtype.TypeROUTEREFRESH}
	err, _ := session.processMessage(header, body, BufHandle{})
	require.NoError(t, err)
}

// RFC 2918 Section 4 conditions the answer on what the speaker that receives the
// request advertised, and the peer's own capability only on what it can receive.
//
// VALIDATES: a ROUTE-REFRESH from a peer that did not advertise the Route Refresh
// capability is answered with the peer's routes when ze advertised it.
// PREVENTS: a test of the capability as both sides negotiated it, which leaves
// such a request without an answer.
//
// RFC requirement: RFC2918-4-3 positive -- a peer that did not advertise the Route Refresh capability asks for ipv4/unicast, which ze advertised together with that capability, and receives its Adj-RIB-Out again.
func TestRFC2918RefreshIsAnsweredOnWhatZeAdvertised(t *testing.T) {
	peer, conn, prefix := newOneSidedRefreshPeer(t, true, false)

	receiveRefresh(t, peer.session)

	var announced []netip.Prefix
	for _, body := range updateBodies(t, conn.written()) {
		announced = append(announced, updatePrefixes(t, body, false)...)
	}
	require.Equal(t, []netip.Prefix{prefix}, announced)
}

// VALIDATES: a ROUTE-REFRESH is ignored when ze did not advertise the Route
// Refresh capability, although the peer did.
// PREVENTS: the answer moving from "both sides" to "either side".
func TestRefreshIsIgnoredWhenZeDidNotAdvertiseIt(t *testing.T) {
	peer, conn, _ := newOneSidedRefreshPeer(t, false, true)

	receiveRefresh(t, peer.session)

	require.Empty(t, conn.written())
}

// refreshSenders are the three commands that name peers and a family.
func refreshSenders() map[string]func(*reactorAPIAdapter, *selector.Selector, uint16, uint8, plugin.Sender) error {
	return map[string]func(*reactorAPIAdapter, *selector.Selector, uint16, uint8, plugin.Sender) error{
		"refresh": (*reactorAPIAdapter).SendRefresh,
		"borr":    (*reactorAPIAdapter).SendBoRR,
		"eorr":    (*reactorAPIAdapter).SendEoRR,
	}
}

// VALIDATES: refresh, borr and eorr write to the peers whose session carries the
// family and to no other, and succeed when at least one does. When none does, they
// write nothing and answer an operator error that names the family.
// PREVENTS: a request for a family the peer never advertised, reported as sent.
//
// RFC requirement: RFC2918-4-5 positive -- a refresh of ipv6/unicast for every peer reaches the peer that advertised ipv6/unicast.
// RFC requirement: RFC2918-4-5 negative -- the same refresh is not sent to the peer that advertised ipv4/unicast alone, and a refresh no matched peer advertised the family of is refused with nothing sent.
func TestRFC2918RefreshNamesOnlyAFamilyThePeerAdvertised(t *testing.T) {
	afi, safi := uint16(family.AFIIPv6), uint8(family.SAFIUnicast)
	for name, send := range refreshSenders() {
		t.Run(name, func(t *testing.T) {
			pair := newRefreshPair(t, func(*refreshPair, int) {})
			with, without := pair.conns[0], pair.conns[1]

			err := send(pair.api, selector.All(), afi, safi, plugin.OperatorSender())
			require.ErrorIs(t, err, ErrFamilyNotNegotiated)
			refusal := requireOperatorError(t, err)
			require.Equal(t, "no route refresh was sent: none of the sessions with the 2 peers it could go to carries ipv6/unicast", refusal.Problem())
			require.Equal(t, "ze show bgp peer | recursive", refusal.Fix())

			one := selector.Addr(pair.peers[1].settings.Address)
			err = send(pair.api, one, afi, safi, plugin.OperatorSender())
			require.ErrorIs(t, err, ErrFamilyNotNegotiated)
			refusal = requireOperatorError(t, err)
			require.Equal(t, "no route refresh was sent: the session with peer 192.0.2.3 does not carry ipv6/unicast", refusal.Problem())
			require.Equal(t, "ze show bgp peer | limit ip 192.0.2.3 | recursive", refusal.Fix())
			require.Empty(t, with.written())
			require.Empty(t, without.written())

			pair.peers[0].negotiated.Load().families[family.IPv6Unicast] = true
			require.NoError(t, send(pair.api, selector.All(), afi, safi, plugin.OperatorSender()))
			assertRouteRefreshOnWire(t, with.written(), family.AFIIPv6, family.SAFIUnicast)
			require.Empty(t, without.written())
			require.Zero(t, pair.peers[1].counters.refreshSent.Load())
		})
	}
}

// requireOperatorError answers the operator error err holds.
func requireOperatorError(t *testing.T, err error) *opererr.Error {
	t.Helper()
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	return refusal
}

// VALIDATES: a refresh bound to one captured session is refused, with nothing
// sent, for a family that session does not carry.
// PREVENTS: the bound form, which `request bgp reset` uses, leaving the test out.
func TestBoundRefreshRefusesAFamilyTheSessionDoesNotCarry(t *testing.T) {
	api, peer, conn, sel := newSendRefreshBoundFixture(t)
	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, testSendRefreshSessionID)
	require.NoError(t, err)

	err = api.SendRefreshBound(t.Context(), sel, uint16(family.AFIIPv6), uint8(family.SAFIUnicast), sender)

	require.ErrorIs(t, err, ErrFamilyNotNegotiated)
	require.Empty(t, conn.written())
	require.Zero(t, peer.counters.refreshSent.Load())
}
