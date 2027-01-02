// Design: docs/architecture/wire/capabilities.md -- a family is sent only once negotiated
// RFC: standards/rfc/short/rfc4659.md -- RFC4659-3.4-1, labeled IPv6 VPN NLRI only between capable PEs
// Related: session_ownership.go -- adjOutWrite.section, the family check of the final writer
// Related: rfc4659_vpnv6_negotiated_send_test.go -- the configured-route and receive halves

package reactor

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// TestRFC4659RelayedVPNv6RouteFollowsNegotiation receives one labeled IPv6 VPN
// route from an external peer and relays it, in one fan-out, to a destination
// that negotiated AFI 2 / SAFI 128 and to one that negotiated IPv4 unicast alone.
// An IPv4 route follows on the same two connections.
//
// VALIDATES: RFC 4659 Section 3.4: "In order for two PEs to exchange labeled IPv6
// VPN NLRIs, they MUST use BGP Capabilities Negotiation to ensure that they both
// are capable of properly processing such NLRIs." Both forwarding rails are
// driven to the socket: the route server's fast path and the cached forward.
// PREVENTS: a relayed route reaching a peer that never offered the family, which
// a test of the configured-route path cannot see. Neither rail checks the family
// itself, so the check of the final writer is the only one.
//
// RFC requirement: RFC4659-3.4-1 positive -- on each forwarding rail, a received labeled IPv6
// VPN route goes to the destination that negotiated AFI 2 / SAFI 128 in one UPDATE, with its
// MP_REACH_NLRI value as received.
// RFC requirement: RFC4659-3.4-1 negative -- in the same fan-out, the destination that
// negotiated only IPv4 unicast is sent the IPv4 route that follows and nothing else: no UPDATE
// on its connection names AFI 2 / SAFI 128.
func TestRFC4659RelayedVPNv6RouteFollowsNegotiation(t *testing.T) {
	mpReach, err := hex.DecodeString("800e2f" + rfc4659VPNv6MPReach)
	require.NoError(t, err)
	common := append(makeAttr(0x40, byte(attribute.AttrOrigin), []byte{0}),
		makeAttr(0x40, byte(attribute.AttrASPath), asSequence4(65001))...)
	vpnv6 := makeUpdateBody(nil, append(append([]byte{}, mpReach...), common...), nil)
	ipv4NLRI := []byte{24, 203, 0, 113}
	ipv4 := makeUpdateBody(nil, append(append([]byte{}, common...),
		makeAttr(0x40, byte(attribute.AttrNextHop), []byte{192, 0, 2, 254})...), ipv4NLRI)

	for _, rail := range []struct {
		name    string
		forward func(*fanOutFixture, *testing.T, []byte) error
	}{
		{"route server fast path", (*fanOutFixture).forwardFast},
		{"cached forward", (*fanOutFixture).forwardCached},
	} {
		t.Run(rail.name, func(t *testing.T) {
			both := []family.Family{family.IPv4Unicast, rfc4659VPNv6Family}
			f := newFanOutFixture(t,
				fanOutPeer{peerAS: 65001, families: both},
				fanOutPeer{peerAS: 65002, families: both},
				fanOutPeer{peerAS: 65003, families: []family.Family{family.IPv4Unicast}})

			require.NoError(t, rail.forward(f, t, vpnv6))
			require.NoError(t, rail.forward(f, t, ipv4))

			sent := rfc4659UpdatesNamingVPNv6(t, f.conn.written())
			require.Len(t, sent, 1, "the capable destination is sent the VPN route once")
			assert.Contains(t, sent[0], "800e2f"+rfc4659VPNv6MPReach, "the VPN route leaves as received")

			assert.Empty(t, rfc4659UpdatesNamingVPNv6(t, f.secondConn.written()),
				"nothing labeled IPv6 VPN goes to a destination that did not negotiate AFI 2 / SAFI 128")
			frames := bgpFrames(t, f.secondConn.written())
			require.Len(t, frames, 1, "the IPv4 route is the one message this destination is sent")
			body := frames[0][19:]
			assert.Equal(t, ipv4NLRI, body[len(body)-len(ipv4NLRI):], "the later IPv4 route arrived on this connection")
		})
	}
}
