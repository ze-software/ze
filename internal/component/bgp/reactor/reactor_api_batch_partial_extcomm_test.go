// Design: docs/architecture/bgp/on-demand-origination.md -- FlowSpec redirect-to-next-hop detection on Partial=1 extended communities.
// Related: reactor_api_batch.go -- batchRedirectsToNextHop.

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
)

// TestBatchRedirectsToNextHopUnwrapsPartialExtCommunities verifies that
// batchRedirectsToNextHop recognizes a FlowSpec redirect-to-nexthop extended
// community both on Partial=1 (flags 0xE0) wire blocks and via attribute.Builder.
func TestBatchRedirectsToNextHopUnwrapsPartialExtCommunities(t *testing.T) {
	// draft-simpson-idr-flowspec-redirect-02 redirect-to-nexthop: 0x0800000000000000
	wire := []byte{
		byte(attribute.FlagOptional | attribute.FlagTransitive | attribute.FlagPartial),
		byte(attribute.AttrExtCommunity),
		8,
		0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	}
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	aw := attribute.NewAttributesWire(wire, ctxID)
	parsed, err := aw.All()
	require.NoError(t, err)
	require.Len(t, parsed, 1)
	require.NotZero(t, parsed[0].Flags()&attribute.FlagPartial)

	nh := netip.MustParseAddr("192.0.2.1")
	assert.True(t, batchRedirectsToNextHop(&bgptypes.NLRIBatch{Wire: aw}, nh))

	b := attribute.NewBuilder()
	b.AddExtendedCommunity(attribute.ExtendedCommunity{0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00})
	assert.True(t, batchRedirectsToNextHop(&bgptypes.NLRIBatch{Attrs: b}, nh))
}
