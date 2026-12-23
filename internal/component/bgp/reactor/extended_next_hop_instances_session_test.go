// Design: docs/architecture/wire/capabilities.md -- Extended Next Hop instances read from a peer's OPEN
// Related: reactor_a_rfc8950_explicit_nexthop_test.go -- the announce rail for one negotiated pair

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// extNHInstancesPeer establishes a session on which Ze advertises IPv4 unicast
// and VPN-IPv4 over an IPv6 next hop, and the peer's OPEN carries both
// Multiprotocol capabilities followed by extNH. The recording holds nothing yet.
func extNHInstancesPeer(t *testing.T, extNH ...[]byte) (*reactorAPIAdapter, *recordingConn) {
	t.Helper()
	session, conn, sent := newCapabilityOpenSession(t, []capability.Capability{
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast},
		&capability.Multiprotocol{AFI: capability.AFIIPv4, SAFI: capability.SAFIVPN},
		&capability.ExtendedNextHop{Families: []capability.ExtendedNextHopFamily{
			{NLRIAFI: capability.AFIIPv4, NLRISAFI: capability.SAFIUnicast, NextHopAFI: capability.AFIIPv6},
			{NLRIAFI: capability.AFIIPv4, NLRISAFI: capability.SAFIVPN, NextHopAFI: capability.AFIIPv6},
		}},
	}, nil)
	params := append([][]byte{{1, 4, 0, 1, 0, 1, 1, 4, 0, 1, 0, 128}}, extNH...)
	require.NoError(t, session.handleOpen(openBodyWithParameters(params...)))
	requireOnlyKeepalive(t, conn.written()[sent:])
	require.NoError(t, session.handleKeepalive())
	require.Equal(t, fsm.StateEstablished, session.State())

	peer := NewPeer(session.settings)
	peer.mu.Lock()
	peer.session = session
	peer.mu.Unlock()
	peer.state.Store(int32(PeerStateEstablished))
	peer.negotiated.Store(NewNegotiatedCapabilities(session.Negotiated()))
	peer.setEncodingContexts(session.Negotiated())
	t.Cleanup(peer.clearEncodingContexts)
	conn.reset()

	return &reactorAPIAdapter{r: &Reactor{
		attrModHandlers: attrModHandlersWithDefaults(),
		config:          &Config{LocalAS: session.settings.LocalAS},
		peers:           map[netip.AddrPort]*Peer{session.settings.PeerKey(): peer},
	}}, conn
}

// extNHInstancesAnnounce announces one route of fam behind 2001:db8::1.
func extNHInstancesAnnounce(t *testing.T, adapter *reactorAPIAdapter, fam family.Family) error {
	t.Helper()
	var route nlri.NLRI = nlri.NewINET(fam, netip.MustParsePrefix("203.0.113.0/24"), 0, false)
	if fam.SAFI == family.SAFIVPN {
		// Label 16 with the bottom-of-stack bit, RD 65000:7, 198.51.100.0/24.
		wire, err := nlri.NewWireNLRI(fam, mustHex(t, "700001010000fde800000007c63364"), false)
		require.NoError(t, err)
		route = wire
	}
	return adapter.AnnounceNLRIBatch(t.Context(), selector.All(), bgptypes.NLRIBatch{
		Family:  fam,
		NLRIs:   []nlri.NLRI{route},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8::1")),
	}, plugin.OperatorSender())
}

// TestPeerExtendedNextHopInstancesSendBothFamilies takes a peer's OPEN that holds
// one Extended Next Hop instance for IPv4 unicast and one for VPN-IPv4, in both
// orders, then announces a route of each family behind an IPv6 next hop.
//
// VALIDATES: both routes reach the wire in MP_REACH_NLRI, each with its family
// and the IPv6 next hop.
// PREVENTS: the routes of every family but the last instance's withheld from a
// peer that sends one instance for each family.
// MUTATION: keeping only the last instance in Negotiate makes one of the two
// announcements answer ErrNextHopIncompatible.
func TestPeerExtendedNextHopInstancesSendBothFamilies(t *testing.T) {
	unicast := []byte{5, 6, 0, 1, 0, 1, 0, 2}
	vpn := []byte{5, 6, 0, 1, 0, 128, 0, 2}
	nextHop := netip.MustParseAddr("2001:db8::1").AsSlice()
	for name, instances := range map[string][][]byte{
		"unicast-first": {unicast, vpn},
		"vpn-first":     {vpn, unicast},
	} {
		t.Run(name, func(t *testing.T) {
			adapter, conn := extNHInstancesPeer(t, instances...)
			for _, fam := range []family.Family{family.IPv4Unicast, {AFI: family.AFIIPv4, SAFI: family.SAFIVPN}} {
				conn.reset()
				require.NoError(t, extNHInstancesAnnounce(t, adapter, fam), "%s", fam)
				messages := splitMessages(t, conn.written())
				require.Len(t, messages, 1, "%s", fam)

				mpReach := rfc8950UpdateMPReach(t, messages[0])
				parsed, err := attribute.ParseMPReachNLRI(mpReach)
				require.NoError(t, err)
				require.Equal(t, attribute.AFI(fam.AFI), parsed.AFI)
				require.Equal(t, attribute.SAFI(fam.SAFI), parsed.SAFI)
				// A VPN next hop has an 8-octet RD of zero in front of the address.
				field := mpReach[4 : 4+int(mpReach[3])]
				require.Equal(t, nextHop, field[len(field)-len(nextHop):])
			}
		})
	}
}

// TestPeerExtendedNextHopWideSAFIKeepsTheSession takes a peer's OPEN whose
// Extended Next Hop lists SAFI 257 beside VPN-IPv4, then announces a route of
// each family.
//
// VALIDATES: the session is established, the VPN-IPv4 route is sent, and the IPv4
// unicast route is refused with nothing written.
// PREVENTS: SAFI 257 read as SAFI 1, and a session reset over a tuple Ze has no
// family for.
// MUTATION: converting the 16-bit SAFI to 8 bits sends the IPv4 unicast route.
func TestPeerExtendedNextHopWideSAFIKeepsTheSession(t *testing.T) {
	adapter, conn := extNHInstancesPeer(t, []byte{5, 12, 0, 1, 1, 1, 0, 2, 0, 1, 0, 128, 0, 2})

	require.ErrorIs(t, extNHInstancesAnnounce(t, adapter, family.IPv4Unicast), ErrNextHopIncompatible)
	require.Empty(t, conn.written())

	require.NoError(t, extNHInstancesAnnounce(t, adapter, family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}))
	require.Len(t, splitMessages(t, conn.written()), 1)
}
