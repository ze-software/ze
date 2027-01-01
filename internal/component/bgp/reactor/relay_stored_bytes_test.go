package reactor

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRelayPlacesAddedNextHop rebuilds an IPv4 unicast route whose stored
// attributes lack NEXT_HOP, and compares the whole attribute section.
//
// VALIDATES: writeRelayPayload puts the added NEXT_HOP where the source's
// MP_REACH_NLRI stood, and with none before the first attribute of a higher type
// code, skipping an MP_UNREACH_NLRI (RFC 4271 Section 5).
// PREVENTS: a replayed route whose attribute order differs from the order its
// source sent and its live forward kept.
func TestRelayPlacesAddedNextHop(t *testing.T) {
	origin := []byte{0x40, 0x01, 0x01, 0x00}
	asPath := []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfb, 0xf1}
	added := []byte{0x40, 0x03, 0x04, 0x01, 0x01, 0x01, 0x01}
	med := []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x0a}
	community := []byte{0xc0, 0x08, 0x04, 0xfb, 0xf1, 0x00, 0x01}
	// ipv4/unicast, next hop 1.1.1.1, 10.0.0.0/24
	reach := []byte{0x80, 0x0e, 0x0d, 0x00, 0x01, 0x01, 0x04, 0x01, 0x01, 0x01, 0x01, 0x00, 0x18, 0x0a, 0x00, 0x00}
	// ipv6/unicast, 2001:db8::/32
	unreach := []byte{0x80, 0x0f, 0x08, 0x00, 0x02, 0x01, 0x20, 0x20, 0x01, 0x0d, 0xb8}

	cases := []struct {
		name   string
		stored [][]byte
		want   [][]byte
	}{
		{"before MED", [][]byte{origin, asPath, med, community}, [][]byte{origin, asPath, added, med, community}},
		{"last", [][]byte{origin, asPath}, [][]byte{origin, asPath, added}},
		{"leading MP_UNREACH is no insertion point", [][]byte{unreach, origin, asPath, med}, [][]byte{origin, asPath, added, med}},
		{"first of two higher codes out of order", [][]byte{origin, asPath, community, med}, [][]byte{origin, asPath, added, community, med}},
		{"takes the place of MP_REACH", [][]byte{origin, asPath, med, reach, community}, [][]byte{origin, asPath, med, added, community}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attrs := bytes.Join(tc.stored, nil)
			nextHop := []byte{1, 1, 1, 1}
			nlriBytes := []byte{24, 10, 0, 0}
			spans, ok := scanAttrBlock(nil, attrs)
			require.True(t, ok)
			need := relayNeedsNextHopAttr(spans, family.IPv4Unicast)
			require.True(t, need, "the stored block lacks NEXT_HOP")
			size, ok := relayPayloadLen(spans, nextHop, nlriBytes, family.IPv4Unicast, need)
			require.True(t, ok)
			// A caller that writes after its own octets keeps them.
			lead := []byte{0xaa, 0xbb, 0xcc}
			buf := append(bytes.Clone(lead), make([]byte, size)...)
			written := writeRelayPayload(buf, len(lead), spans, attrs, nextHop, nlriBytes, family.IPv4Unicast, need)
			require.Equal(t, size, written)
			require.Equal(t, lead, buf[:len(lead)])
			body := buf[len(lead):]

			attrLen := int(binary.BigEndian.Uint16(body[2:4]))
			require.Equal(t, bytes.Join(tc.want, nil), body[4:4+attrLen])
			require.Equal(t, nlriBytes, body[4+attrLen:])
		})
	}
}

// TestRelayLeavesStoredBytesUnchanged relays a route whose rebuild rewrites
// NEXT_HOP and moves attributes, and then reads the caller's slices again.
//
// VALIDATES: the relay works on a copy of Attr, NextHop and NLRI, as the lifetime
// contract of rpc.StoredRoute requires.
// PREVENTS: a relay over the DirectBridge that writes into the store or the
// selected capture its caller lends it, which other routes share.
func TestRelayLeavesStoredBytesUnchanged(t *testing.T) {
	api, _, _, _, done := relayFixture(t)
	route := rpc.StoredRoute{
		SourcePeer: "10.0.0.1",
		Family:     "ipv4/unicast",
		Attr: []byte{
			0x80, 0x0f, 0x08, 0x00, 0x02, 0x01, 0x20, 0x20, 0x01, 0x0d, 0xb8, // MP_UNREACH_NLRI 2001:db8::/32, stripped
			0x40, 0x01, 0x01, 0x00, // ORIGIN IGP
			0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9, // AS_PATH 65001
			0x40, 0x03, 0x04, 0x09, 0x09, 0x09, 0x09, // NEXT_HOP 9.9.9.9, rewritten to the route's own
		},
		NextHop: []byte{1, 1, 1, 1},
		NLRI:    []byte{24, 10, 0, 0},
	}
	attr, nextHop, nlriBytes := bytes.Clone(route.Attr), bytes.Clone(route.NextHop), bytes.Clone(route.NLRI)

	require.NoError(t, api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"), []rpc.StoredRoute{route}, plugin.OperatorSender()))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("relayed route never reached the forward pool")
	}

	require.Equal(t, attr, route.Attr)
	require.Equal(t, nextHop, route.NextHop)
	require.Equal(t, nlriBytes, route.NLRI)
}
