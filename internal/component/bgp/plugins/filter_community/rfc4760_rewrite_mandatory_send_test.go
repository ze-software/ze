// RFC: standards/rfc/short/rfc4760.md -- Section 3, what an UPDATE with MP_REACH_NLRI carries beside it
// Related: filter.go -- ingressStripCommunities and ingressTagCommunities
// Related: ../../reactor/rfc4760_rewrite_mandatory_send_test.go -- the other functions that write a body again

package filter_community

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TestRFC4760CommunityFilterKeepsOriginAndASPath gives a received body to the import
// filter that removes its only community and adds another one. The filter writes the
// body again for each of the two.
//
// RFC 4760 Section 3: "An UPDATE message that carries the MP_REACH_NLRI MUST also
// carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP
// exchanges)."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the body has MP_REACH_NLRI,
// ORIGIN INCOMPLETE and AS_PATH 65001, each once, and the new community alone.
// PREVENTS: an import filter that removes what stands beside the community.
//
// RFC requirement: RFC4760-3-3 positive -- a received UPDATE body with an IPv6 route in MP_REACH_NLRI, ORIGIN INCOMPLETE and AS_PATH 65001 still holds the three, each once and with those values of ORIGIN and AS_PATH, after the import filter of bgp-filter-community removed its only standard community and added another one. The filter is called with a body; no session sends it.
func TestRFC4760CommunityFilterKeepsOriginAndASPath(t *testing.T) {
	attrs := []byte{
		// MP_REACH_NLRI: IPv6 unicast, next hop 2001:db8:1::1, prefix 2001:db8:7::/64.
		0x80, 14, 30, 0, 2, 1, 16,
		0x20, 0x01, 0x0d, 0xb8, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
		0, 64, 0x20, 0x01, 0x0d, 0xb8, 0, 7, 0, 0,
		0xc0, 8, 4, 0, 1, 0, 1, // COMMUNITIES 1:1
		0x40, 1, 1, 2, // ORIGIN INCOMPLETE
		0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9, // AS_PATH 65001
	}
	received := append([]byte{0, 0, 0, byte(len(attrs))}, attrs...)
	defs := communityDefs{
		"inside": newCommunityDef(communityTypeStandard, []byte{0, 1, 0, 1}),
		"seen":   newCommunityDef(communityTypeStandard, []byte{0, 2, 0, 2}),
	}
	kept := applyIngressFilter(received, defs, filterConfig{
		ingressStrip: []string{"inside"}, ingressTag: []string{"seen"},
	}, 0, 0, 0)
	require.NotNil(t, kept, "ran: the body is written again")
	require.Equal(t, len(kept)-4, int(binary.BigEndian.Uint16(kept[2:])), "the block fills the body")

	once := map[attribute.AttributeCode][]byte{}
	iter := attribute.NewAttrIterator(kept[4:])
	for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
		require.NotContains(t, once, code, "an attribute is there once")
		once[code] = value
	}
	require.Zero(t, iter.Remaining(), "the block is whole")
	require.Equal(t, []byte{0, 2, 0, 2}, once[attribute.AttrCommunity], "ran: one community left, and the other came")
	require.Contains(t, once, attribute.AttrMPReachNLRI, "the route is in MP_REACH_NLRI")
	assert.Equal(t, []byte{2, 1, 0, 0, 0xfd, 0xe9}, once[attribute.AttrASPath], "AS_PATH as received")
	assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, once[attribute.AttrOrigin], "ORIGIN as received")
}
