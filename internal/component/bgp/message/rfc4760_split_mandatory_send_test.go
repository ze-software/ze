// RFC: standards/rfc/short/rfc4760.md -- the attributes an MP_REACH_NLRI UPDATE must carry (Section 3)
// Related: update_split.go -- splitUpdateWithMP, which writes them into each piece

package message

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// Value octets of the attributes the split UPDATE states. None is a value Ze
// sends when a route states none.
var (
	splitOrigin    = []byte{byte(attribute.OriginIncomplete)}
	splitASPath    = []byte{2, 2, 0, 0, 0xfb, 0xf4, 0, 0, 0xfb, 0xf5} // AS_SEQUENCE 64500 64501
	splitLocalPref = []byte{0, 0, 0, 250}
)

// splitIPv6Announcement gives Splitter.Split one UPDATE that announces 1000 IPv6
// prefixes, which is too large for a 4096-octet message. It returns a copy of the
// path attributes of each piece. Before that it checks that there is more than one
// piece, that each fits the limit and holds its routes in one MP_REACH_NLRI alone,
// and that the pieces together carry every prefix once, in order.
func splitIPv6Announcement(t *testing.T) [][]byte {
	t.Helper()
	var prefixes []byte
	for i := range 1000 {
		prefixes = append(prefixes, 64, 0x20, 0x01, 0x0d, 0xb8, byte(i>>8), byte(i), 0, 0)
	}
	attrs := []attribute.Attribute{
		attribute.NewMPReachNLRI(attribute.AFIIPv6, attribute.SAFIUnicast,
			[]netip.Addr{netip.MustParseAddr("2001:db8::1")}, prefixes),
		attribute.OriginIncomplete,
		&attribute.ASPath{Segments: []attribute.ASPathSegment{
			{Type: attribute.ASSequence, ASNs: []uint32{64500, 64501}},
		}},
		attribute.LocalPref(250),
	}
	block := make([]byte, attribute.AttributesSize(attrs))
	attribute.WriteAttributesOrdered(attrs, block, 0)
	require.Greater(t, HeaderLen+4+len(block), MaxMsgLen, "the UPDATE needs no split")

	var pieces [][]byte
	var carried []byte
	err := NewSplitter().Split(&Update{PathAttributes: block}, MaxMsgLen,
		func(family.Family) bool { return false },
		func(piece *Update) error {
			require.Empty(t, piece.WithdrawnRoutes)
			require.Empty(t, piece.NLRI)
			require.LessOrEqual(t, HeaderLen+4+len(piece.PathAttributes), MaxMsgLen,
				"piece %d is too large", len(pieces))

			value := soleFamilyAttr(t, piece.PathAttributes, attribute.AttrMPReachNLRI, "MP_REACH_NLRI")
			mpReach, err := attribute.ParseMPReachNLRI(value)
			require.NoError(t, err)
			require.Equal(t, attribute.AFIIPv6, mpReach.AFI)
			require.Equal(t, attribute.SAFIUnicast, mpReach.SAFI)
			require.NotEmpty(t, mpReach.NLRI, "piece %d announces nothing", len(pieces))

			carried = append(carried, mpReach.NLRI...)
			// The splitter writes the next piece over this one.
			pieces = append(pieces, bytes.Clone(piece.PathAttributes))
			return nil
		})
	require.NoError(t, err)
	require.Greater(t, len(pieces), 1, "the UPDATE was not split")
	require.Equal(t, prefixes, carried, "the pieces do not carry every prefix once")
	return pieces
}

// TestRFC4760SplitPiecesCarryOriginAndASPath proves that Splitter.Split writes the
// ORIGIN and the AS_PATH of an oversized MP_REACH_NLRI UPDATE into every piece.
//
// VALIDATES: one UPDATE of 1000 IPv6 prefixes, with ORIGIN INCOMPLETE and an AS path,
// split for a 4096-octet message. Each piece holds both attributes once, and their
// values are compared.
// PREVENTS: a splitter that leaves either attribute out of a piece, which is an
// MP_REACH_NLRI UPDATE of its own on the wire.
//
// RFC requirement: RFC4760-3-3 positive -- Splitter.Split makes more than one UPDATE of an
// MP_REACH_NLRI UPDATE of 1000 IPv6 prefixes that is larger than 4096 octets, and each
// piece is an MP_REACH_NLRI UPDATE carrying once the ORIGIN (INCOMPLETE) and the AS_PATH
// (64500 64501) the UPDATE had before the split.
func TestRFC4760SplitPiecesCarryOriginAndASPath(t *testing.T) {
	for i, piece := range splitIPv6Announcement(t) {
		origin := soleFamilyAttr(t, piece, attribute.AttrOrigin, "ORIGIN")
		require.Equal(t, splitOrigin, origin, "ORIGIN value in piece %d", i)
		asPath := soleFamilyAttr(t, piece, attribute.AttrASPath, "AS_PATH")
		require.Equal(t, splitASPath, asPath, "AS_PATH value in piece %d", i)
	}
}

// TestRFC4760SplitPiecesCarryLocalPref proves that Splitter.Split writes the LOCAL_PREF
// of an oversized MP_REACH_NLRI UPDATE into every piece.
//
// VALIDATES: one UPDATE of 1000 IPv6 prefixes, with LOCAL_PREF 250, split for a
// 4096-octet message. Each piece holds LOCAL_PREF once, and its value is compared.
// PREVENTS: a splitter that leaves LOCAL_PREF out of a piece, so an UPDATE that was
// right for an internal peer is wrong once it is split.
//
// RFC requirement: RFC4760-3-4 positive -- Splitter.Split makes more than one UPDATE of an
// MP_REACH_NLRI UPDATE of 1000 IPv6 prefixes that is larger than 4096 octets and has
// LOCAL_PREF 250, and each piece is an MP_REACH_NLRI UPDATE carrying LOCAL_PREF 250 once.
// The splitter keeps what the UPDATE had; whether it has LOCAL_PREF is decided before.
func TestRFC4760SplitPiecesCarryLocalPref(t *testing.T) {
	for i, piece := range splitIPv6Announcement(t) {
		localPref := soleFamilyAttr(t, piece, attribute.AttrLocalPref, "LOCAL_PREF")
		require.Equal(t, splitLocalPref, localPref, "LOCAL_PREF value in piece %d", i)
	}
}
