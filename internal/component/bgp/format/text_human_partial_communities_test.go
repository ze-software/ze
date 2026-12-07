// Design: docs/architecture/api/text-format.md -- Partial=1 communities render as named short forms in text events.
// RFC: standards/rfc/short/rfc4271.md -- Section 5 optional transitive Partial bit preservation.
// Related: text_human.go -- appendAttributeText, appendFilterResultText.

package format

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpfilter "github.com/ze-software/ze/internal/component/bgp/filter"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestAppendAttributeTextUnwrapsPartialCommunities proves that optional
// transitive COMMUNITY, LARGE_COMMUNITY, and EXTENDED_COMMUNITY attributes
// carrying Partial=1 (flags 0xE0) parsed by AttributesWire.All() are unwrapped
// in appendAttributeText and rendered as s-com, l-com, and x-com rather than
// silently dropped.
func TestAppendAttributeTextUnwrapsPartialCommunities(t *testing.T) {
	// Build wire attribute block containing:
	// - ORIGIN (well-known transitive, flags 0x40, code 1, len 1, IGP=0)
	// - COMMUNITY (optional transitive Partial=1, flags 0xE0, code 8, len 4, 65001:100)
	// - EXTENDED_COMMUNITY (optional transitive Partial=1, flags 0xE0, code 16, len 8, 0x0002FDE900000064)
	// - LARGE_COMMUNITY (optional transitive Partial=1, flags 0xE0, code 32, len 12, 65001:200:300)
	var wire []byte
	// ORIGIN = IGP, followed by COMMUNITY = 65001:100 header with Partial=1 (0xE0).
	wire = append(wire,
		0x40, byte(attribute.AttrOrigin), 1, 0,
		byte(attribute.FlagOptional|attribute.FlagTransitive|attribute.FlagPartial), byte(attribute.AttrCommunity), 4,
	)
	wire = binary.BigEndian.AppendUint16(wire, 65001)
	wire = binary.BigEndian.AppendUint16(wire, 100)
	// EXTENDED_COMMUNITY = 0002fde900000064 with Partial=1 (0xE0), followed by
	// LARGE_COMMUNITY = 65001:200:300 header with Partial=1 (0xE0).
	wire = append(wire,
		byte(attribute.FlagOptional|attribute.FlagTransitive|attribute.FlagPartial), byte(attribute.AttrExtCommunity), 8,
		0x00, 0x02, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64,
		byte(attribute.FlagOptional|attribute.FlagTransitive|attribute.FlagPartial), byte(attribute.AttrLargeCommunity), 12,
	)
	wire = binary.BigEndian.AppendUint32(wire, 65001)
	wire = binary.BigEndian.AppendUint32(wire, 200)
	wire = binary.BigEndian.AppendUint32(wire, 300)

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	parsed, err := attribute.NewAttributesWire(wire, ctxID).All()
	require.NoError(t, err)
	attrs := make(map[attribute.AttributeCode]attribute.Attribute, len(parsed))
	for _, a := range parsed {
		attrs[a.Code()] = a
	}
	require.Contains(t, attrs, attribute.AttrCommunity)
	require.Contains(t, attrs, attribute.AttrExtCommunity)
	require.Contains(t, attrs, attribute.AttrLargeCommunity)
	assert.True(t, attrs[attribute.AttrCommunity].Flags()&attribute.FlagPartial != 0, "COMMUNITY must carry Partial=1")
	assert.True(t, attrs[attribute.AttrExtCommunity].Flags()&attribute.FlagPartial != 0, "EXTENDED_COMMUNITY must carry Partial=1")
	assert.True(t, attrs[attribute.AttrLargeCommunity].Flags()&attribute.FlagPartial != 0, "LARGE_COMMUNITY must carry Partial=1")

	peer := &plugin.PeerInfo{
		Address: netip.MustParseAddr("10.0.0.1"),
		PeerAS:  rpc.RemoteASOf(65001),
	}
	res := bgpfilter.FilterResult{
		Attributes: attrs,
		MPReach: []wireu.MPReachWire{{
			0, 2, 1, 16,
			0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
			0,
			0x20, 0x20, 0x01, 0x0d, 0xb8,
		}},
	}
	line := string(appendFilterResultText(nil, peer, res, 1, 0, 0, rpc.DirectionReceived, nil))
	assert.Contains(t, line, "s-com 65001:100")
	assert.Contains(t, line, "x-com 0002fde900000064")
	assert.Contains(t, line, "l-com 65001:200:300")
}
