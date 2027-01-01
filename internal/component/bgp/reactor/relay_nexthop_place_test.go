package reactor

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// An IPv4 unicast route that its source announced in MP_REACH_NLRI, between two
// attributes of lower type codes. Without the MP_REACH_NLRI, a NEXT_HOP in
// ascending order would stand before the first of the two.
var (
	placeOrigin     = []byte{0x40, 0x01, 0x01, 0x00}
	placeASPath     = []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9}
	placeAtomic     = []byte{0x40, 0x06, 0x00}
	placeReach      = []byte{0x80, 0x0e, 0x0d, 0x00, 0x01, 0x01, 0x04, 0x01, 0x01, 0x01, 0x01, 0x00, 0x18, 0x0a, 0x00, 0x00}
	placeAggregator = []byte{0xc0, 0x07, 0x08, 0x00, 0x00, 0xfd, 0xe9, 0x0a, 0x00, 0x00, 0x01}
	placeNextHop    = []byte{0x40, 0x03, 0x04, 0x01, 0x01, 0x01, 0x01}
)

func placeStoredAttributes() []byte {
	return bytes.Join([][]byte{placeOrigin, placeASPath, placeAtomic, placeReach, placeAggregator}, nil)
}

// relayBodyAttributes returns the path attribute section of an UPDATE body that
// withdraws nothing.
func relayBodyAttributes(t *testing.T, body []byte) []byte {
	t.Helper()
	require.GreaterOrEqual(t, len(body), 4)
	require.Zero(t, binary.BigEndian.Uint16(body))
	end := 4 + int(binary.BigEndian.Uint16(body[2:]))
	require.LessOrEqual(t, end, len(body))
	return body[4:end]
}

// TestStoredRouteRelayKeepsNextHopPlace relays the route to an established
// neighbor through RelayStoredRoute, which moves the attributes together before it
// writes the UPDATE.
//
// VALIDATES: the NEXT_HOP that the relay adds stands where the source's
// MP_REACH_NLRI stood, in the UPDATE that leaves for the neighbor.
// PREVENTS: the place being looked for after the MP_REACH_NLRI was removed.
func TestStoredRouteRelayKeepsNextHopPlace(t *testing.T) {
	api, _, dispatched, mu, done := relayFixture(t)
	body := relayDispatchedBodyFor(t, api, dispatched, mu, done, rpc.StoredRoute{
		SourcePeer: "10.0.0.1",
		Family:     "ipv4/unicast",
		Attr:       placeStoredAttributes(),
		NextHop:    []byte{1, 1, 1, 1},
		NLRI:       []byte{24, 10, 0, 0},
	})

	// The neighbor's own rules can change the values, so the codes are compared.
	spans, ok := scanAttrBlock(nil, relayBodyAttributes(t, body))
	require.True(t, ok)
	codes := make([]attribute.AttributeCode, 0, len(spans))
	for _, span := range spans {
		codes = append(codes, span.code)
	}
	require.Equal(t, []attribute.AttributeCode{
		attribute.AttrOrigin, attribute.AttrASPath, attribute.AttrAtomicAggregate,
		attribute.AttrNextHop, attribute.AttrAggregator,
	}, codes)
}

// TestStaleForwardSourceKeepsNextHopPlace rebuilds the received UPDATE of the same
// route for a long-lived stale re-advertisement, which moves the attributes
// together too.
//
// VALIDATES: every octet of the rebuilt attribute section, the added NEXT_HOP in
// the place of the MP_REACH_NLRI.
// PREVENTS: a stale re-advertisement whose source differs from the one the first
// send was made from.
func TestStaleForwardSourceKeepsNextHopPlace(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	batch := bgptypes.NLRIBatch{
		Family: family.IPv4Unicast,
		NLRIs:  []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.0.0.0/24"), 0, false)},
		PrePolicy: wireu.PrePolicyInput{
			Rail:               wireu.PrePolicyRailForward,
			ASN4:               true,
			AttributesDistinct: true,
			Attributes:         placeStoredAttributes(),
			MPNextHop:          []byte{0, 1, 1, 4, 1, 1, 1, 1},
		},
	}
	body, _, err := buildStaleForwardSourcePayload(&batch, &relaySource{ctxID: ctxID})
	require.NoError(t, err)
	want := bytes.Join([][]byte{placeOrigin, placeASPath, placeAtomic, placeNextHop, placeAggregator}, nil)
	require.Equal(t, want, relayBodyAttributes(t, body))
	require.Equal(t, []byte{24, 10, 0, 0}, body[4+len(want):])
}
