// VALIDATES: every known optional-transitive attribute preserves a received
//            Partial bit (0x20) through AttributesWire.parseSpan, Flags(),
//            AttributesSizeWithContext, WriteAttrTo, WriteAttrToWithContext,
//            and AttributesWire.PackFor, while complete (Partial=0) attributes
//            remain complete and well-known / optional non-transitive attributes
//            keep Partial=0 (RFC 4271 Sections 4.3 and 5).
// PREVENTS: derived Flags() methods erasing a peer-set Partial bit on re-encode.

package attribute

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
)

// TestOptionalTransitiveFlagsPreservePartial verifies all nine recognized
// optional-transitive attribute types preserve Partial=1 and keep Partial=0
// across parseSpan, Flags(), WriteAttrTo, WriteAttrToWithContext, and PackFor.
//
// VALIDATES: AGGREGATOR (7), COMMUNITIES (8), EXTENDED_COMMUNITIES (16),
// AS4_PATH (17), AS4_AGGREGATOR (18), TUNNEL_ENCAP (23),
// IPV6_EXTENDED_COMMUNITIES (25), LARGE_COMMUNITIES (32), and PREFIX_SID (40)
// retain Partial=1 when received with 0xE0 and keep 0xC0 when received complete.
// PREVENTS: re-encoding erasing an upstream AS's Partial bit (RFC 4271 §5).
func TestOptionalTransitiveFlagsPreservePartial(t *testing.T) {
	t.Parallel()

	srcCtxID := setupTestContext(true)
	dstCtxID := setupTestContext(false)
	require.NotEqual(t, srcCtxID, dstCtxID, "distinct contexts force PackFor re-encode")

	srcCtx := bgpctx.Registry.Get(srcCtxID)
	dstCtx := bgpctx.Registry.Get(dstCtxID)

	attrs := []struct {
		name  string
		code  AttributeCode
		value []byte
	}{
		{"aggregator", AttrAggregator, []byte{0x00, 0x00, 0xfd, 0xe8, 192, 0, 2, 1}},
		{"communities", AttrCommunity, []byte{0xfd, 0xe8, 0x00, 0x64}},
		{"extended-communities", AttrExtCommunity, []byte{0x00, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01}},
		{"as4-path", AttrAS4Path, []byte{0x02, 0x01, 0x00, 0x01, 0x00, 0x00}},
		{"as4-aggregator", AttrAS4Aggregator, []byte{0x00, 0x01, 0x00, 0x00, 192, 0, 2, 2}},
		{"tunnel-encap", AttrTunnelEncap, []byte{0x00, 0x08, 0x00, 0x04, 0x01, 0x02, 0x03, 0x04}},
		{"ipv6-extended-communities", AttrIPv6ExtCommunity, []byte{
			0x00, 0x02,
			0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
			0x00, 0x64,
		}},
		{"large-communities", AttrLargeCommunity, []byte{0, 0, 0xfd, 0xe8, 0, 0, 0, 1, 0, 0, 0, 2}},
		{"prefix-sid", AttrPrefixSID, []byte{0x01, 0x00, 0x07, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x0a}},
	}

	for _, polarity := range []struct {
		name  string
		flags AttributeFlags
	}{
		{"partial", FlagOptional | FlagTransitive | FlagPartial},
		{"complete", FlagOptional | FlagTransitive},
	} {
		t.Run(polarity.name, func(t *testing.T) {
			t.Parallel()

			for _, tc := range attrs {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()

					packed := packAttr(polarity.flags, tc.code, tc.value)
					aw := NewAttributesWire(packed, srcCtxID)

					parsed, err := aw.Get(tc.code)
					require.NoError(t, err)
					require.NotNil(t, parsed)
					assert.Equal(t, polarity.flags, parsed.Flags(), "Flags() on parsed %s", tc.name)

					// Verify WriteAttrTo preserves the exact flags octet on wire bytes.
					wireBuf := make([]byte, AttrWireLen(parsed))
					n := WriteAttrTo(parsed, wireBuf, 0)
					require.Equal(t, len(wireBuf), n)
					assert.Equal(t, byte(polarity.flags), wireBuf[0], "WriteAttrTo wire flags for %s", tc.name)

					// Verify AttributesSizeWithContext + WriteAttrToWithContext agree and preserve flags.
					ctxSize := AttributesSizeWithContext([]Attribute{parsed}, dstCtx)
					ctxBuf := make([]byte, ctxSize)
					ctxN := WriteAttrToWithContext(parsed, ctxBuf, 0, srcCtx, dstCtx)
					require.Equal(t, ctxSize, ctxN)
					assert.Equal(t, byte(polarity.flags), ctxBuf[0], "WriteAttrToWithContext wire flags for %s", tc.name)

					// Verify AttributesWire.PackFor across contexts preserves the flags octet.
					repacked, err := aw.PackFor(dstCtxID)
					require.NoError(t, err)
					require.NotEmpty(t, repacked)
					_, gotFlags, _, found := AttrFind(repacked, tc.code)
					require.True(t, found, "attribute %s must survive PackFor", tc.name)
					assert.Equal(t, polarity.flags, gotFlags,
						"PackFor wire hex=%s must preserve flags=%02x for %s",
						hex.EncodeToString(repacked), byte(polarity.flags), tc.name)
				})
			}
		})
	}
}

// TestPartialUnwrapAndNonTransitiveExclusion verifies Unwrap yields the
// concrete community slice for Partial=1 community attributes and that
// well-known / optional non-transitive attributes never inherit Partial=1.
//
// VALIDATES: Unwrap exposes Communities/ExtendedCommunities/LargeCommunities/
// IPv6ExtendedCommunities from Partial=1 wire parses; ORIGIN (0x60) and MED
// (0xA0) stay Partial=0 per RFC 4271 §4.3.
// PREVENTS: Partial wrapping breaking type assertions or leaking Partial onto
// non-optional-transitive attributes.
func TestPartialUnwrapAndNonTransitiveExclusion(t *testing.T) {
	t.Parallel()

	ctxID := setupTestContext(true)
	packed := packAttrs(
		packAttr(FlagTransitive|FlagPartial, AttrOrigin, []byte{0x00}),
		packAttr(FlagOptional|FlagPartial, AttrMED, []byte{0x00, 0x00, 0x00, 0x0a}),
		packAttr(FlagOptional|FlagTransitive|FlagPartial, AttrCommunity, []byte{0xfd, 0xe8, 0x00, 0x64}),
		packAttr(FlagOptional|FlagTransitive|FlagPartial, AttrExtCommunity, []byte{0x00, 0x02, 0xfd, 0xe8, 0, 0, 0, 1}),
		packAttr(FlagOptional|FlagTransitive|FlagPartial, AttrIPv6ExtCommunity, []byte{
			0x00, 0x02, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0x00, 0x64,
		}),
		packAttr(FlagOptional|FlagTransitive|FlagPartial, AttrLargeCommunity, []byte{0, 0, 0xfd, 0xe8, 0, 0, 0, 1, 0, 0, 0, 2}),
	)

	aw := NewAttributesWire(packed, ctxID)

	origin, err := aw.Get(AttrOrigin)
	require.NoError(t, err)
	assert.Equal(t, FlagTransitive, origin.Flags(), "well-known ORIGIN must clear Partial")

	med, err := aw.Get(AttrMED)
	require.NoError(t, err)
	assert.Equal(t, FlagOptional, med.Flags(), "optional non-transitive MED must clear Partial")

	comm, err := aw.Get(AttrCommunity)
	require.NoError(t, err)
	assert.True(t, comm.Flags().IsPartial())
	_, ok := Unwrap(comm).(Communities)
	assert.True(t, ok, "Unwrap(Partial Communities) must yield Communities")

	ext, err := aw.Get(AttrExtCommunity)
	require.NoError(t, err)
	assert.True(t, ext.Flags().IsPartial())
	_, ok = Unwrap(ext).(ExtendedCommunities)
	assert.True(t, ok, "Unwrap(Partial ExtendedCommunities) must yield ExtendedCommunities")

	ext6, err := aw.Get(AttrIPv6ExtCommunity)
	require.NoError(t, err)
	assert.True(t, ext6.Flags().IsPartial())
	_, ok = Unwrap(ext6).(IPv6ExtendedCommunities)
	assert.True(t, ok, "Unwrap(Partial IPv6ExtendedCommunities) must yield IPv6ExtendedCommunities")

	large, err := aw.Get(AttrLargeCommunity)
	require.NoError(t, err)
	assert.True(t, large.Flags().IsPartial())
	_, ok = Unwrap(large).(LargeCommunities)
	assert.True(t, ok, "Unwrap(Partial LargeCommunities) must yield LargeCommunities")
}
