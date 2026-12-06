// Related: commit.go — CommitService.Commit, packAttributesWithASPath
// Related: internal/core/bgp/attribute/wire.go — AttributesWire.parseSpan
//
// VALIDATES: received known optional-transitive attributes carrying Partial=1
//            survive AttributesWire.All -> CommitService.Commit -> Update.WriteTo
//            with Partial=1 intact on the transmitted BGP UPDATE wire bytes,
//            while complete (Partial=0) controls stay Partial=0 (RFC 4271 §5).
// PREVENTS: typed Flags() re-encoding clearing Partial=1 on relayed UPDATEs.

package rib

import (
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TestCommitRelaysKnownOptionalTransitivePartialBitOnWire drives a received
// path-attribute section carrying all recognized optional-transitive attributes
// through AttributesWire.All -> CommitService.Commit -> message.Update.WriteTo
// and verifies the exact flags octet on the transmitted wire UPDATE bytes.
//
// VALIDATES: AGGREGATOR (7), COMMUNITIES (8), EXTENDED_COMMUNITIES (16),
// TUNNEL_ENCAP (23), IPV6_EXTENDED_COMMUNITIES (25), LARGE_COMMUNITIES (32),
// and PREFIX_SID (40) arrive with 0xE0 and leave on the transmitted BGP UPDATE
// wire bytes with 0xE0 (and stay 0xC0 when received complete).
// PREVENTS: CommitService re-encoding wiping the Partial bit back to 0xC0.
func TestCommitRelaysKnownOptionalTransitivePartialBitOnWire(t *testing.T) {
	t.Parallel()

	ctx := testContext(65000, 65001, true)
	attrSpec := []struct {
		name  string
		code  attribute.AttributeCode
		value []byte
	}{
		{"aggregator", attribute.AttrAggregator, []byte{0x00, 0x00, 0xfd, 0xe8, 192, 0, 2, 1}},
		{"communities", attribute.AttrCommunity, []byte{0xfd, 0xe8, 0x00, 0x64}},
		{"extended-communities", attribute.AttrExtCommunity, []byte{0x00, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01}},
		{"tunnel-encap", attribute.AttrTunnelEncap, []byte{0x00, 0x08, 0x00, 0x04, 0x01, 0x02, 0x03, 0x04}},
		{"ipv6-extended-communities", attribute.AttrIPv6ExtCommunity, []byte{
			0x00, 0x02,
			0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
			0x00, 0x64,
		}},
		{"large-communities", attribute.AttrLargeCommunity, []byte{0, 0, 0xfd, 0xe8, 0, 0, 0, 1, 0, 0, 0, 2}},
		{"prefix-sid", attribute.AttrPrefixSID, []byte{0x01, 0x00, 0x07, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x0a}},
	}

	for _, polarity := range []struct {
		name  string
		flags byte
	}{
		{"partial", 0xe0},
		{"complete", 0xc0},
	} {
		t.Run(polarity.name, func(t *testing.T) {
			t.Parallel()

			raw := []byte{
				0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
			}
			for _, a := range attrSpec {
				raw = append(raw, polarity.flags, byte(a.code), byte(len(a.value)))
				raw = append(raw, a.value...)
			}

			attrs := receivedAttributes(t, raw, ctx)
			sender := &mockUpdateSender{}
			cs := NewCommitService(sender, ctx, true)
			route := NewRouteWithASPath(
				newIPv4NLRI("198.51.100.0/24"),
				netip.MustParseAddr("192.0.2.254"),
				attrs,
				&attribute.ASPath{Segments: []attribute.ASPathSegment{{Type: attribute.ASSequence, ASNs: []uint32{65002}}}},
			)

			_, err := cs.Commit([]*Route{route}, CommitOptions{})
			require.NoError(t, err)
			require.Len(t, sender.updates, 1, "one transmitted UPDATE expected")

			// Serialize the full BGP UPDATE frame to wire bytes and parse it back.
			wireBuf := make([]byte, message.MaxMsgLen)
			n := sender.updates[0].WriteTo(wireBuf, 0, nil)
			require.Greater(t, n, message.HeaderLen)
			frame := wireBuf[:n]
			frameHex := hex.EncodeToString(frame)

			unpacked, err := message.UnpackUpdate(frame[message.HeaderLen:])
			require.NoError(t, err)
			gotFlags := flagsOnTheWire(t, unpacked.PathAttributes)

			for _, a := range attrSpec {
				require.Contains(t, gotFlags, byte(a.code), "%s missing from wire UPDATE %s", a.name, frameHex)
				assert.Equal(t, polarity.flags, gotFlags[byte(a.code)],
					"%s wire flags mismatch in transmitted UPDATE hex %s", a.name, frameHex)
				expectedHeaderHex := hex.EncodeToString([]byte{polarity.flags, byte(a.code), byte(len(a.value))})
				assert.Contains(t, frameHex, expectedHeaderHex+hex.EncodeToString(a.value),
					"%s exact wire header+value must appear in UPDATE hex", a.name)
			}
		})
	}
}
