// Design: docs/architecture/bgp/egress-attribute-rules.md -- the final-wire AS zero check
// Related: session_rfc7607.go -- transmittedASZeroAttribute

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// TestASZeroCheckReadsTheEncodersWidth announces a route on a session that has
// neither a negotiation nor a send context.
//
// VALIDATES: the AS zero check reads the AS_PATH at the width the route encoder
// wrote it in (Peer.asn4), so a path that holds AS 65000 leaves as an announcement,
// and one that holds AS zero is still found.
// PREVENTS: the high half of a four-octet AS number read as AS zero, which withheld
// the route with no error to the caller.
// Break: start asn4 at false in transmittedASZeroAttribute.
func TestASZeroCheckReadsTheEncodersWidth(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.runInitialSyncNow()
	conn.reset()
	require.Nil(t, peer.session.negotiated, "setup: nothing is negotiated")
	require.True(t, peer.asn4(), "setup: the encoder writes four octets")

	batch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.0/24"), 0, false)},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.1")),
	}
	api := newSendPermissionReactor(t, peer)
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))

	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, updatePrefixes(t, bodies[0], false))
	require.Empty(t, updatePrefixes(t, bodies[0], true), "no withdrawal")
	path, found := bodyPathAttr(t, bodies[0], 2)
	require.True(t, found)
	require.Equal(t, []byte{2, 1, 0, 0, 0xFD, 0xE8}, path, "one AS_SEQUENCE that holds AS 65000 in four octets")

	zero := makeUpdateBody(nil, []byte{0x40, 2, 6, 2, 1, 0, 0, 0, 0}, []byte{24, 192, 0, 2})
	code, found := peer.session.transmittedASZeroAttribute(zero)
	require.True(t, found, "AS zero in four octets")
	require.Equal(t, uint8(2), code)
}
