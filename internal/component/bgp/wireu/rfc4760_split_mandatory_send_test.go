// RFC: standards/rfc/short/rfc4760.md -- the attributes an MP_REACH_NLRI UPDATE must carry (Section 3)
// Related: split.go -- SplitWireUpdate, which writes them into each piece

package wireu

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// splitBodyMax is the largest UPDATE body of a peer without extended messages.
const splitBodyMax = message.MaxMsgLen - message.HeaderLen

// Value octets of the attributes the split UPDATE states. None is a value Ze
// sends when a route states none.
var (
	splitOrigin    = []byte{byte(attribute.OriginIncomplete)}
	splitASPath    = []byte{2, 2, 0, 0, 0xfb, 0xf4, 0, 0, 0xfb, 0xf5} // AS_SEQUENCE 64500 64501
	splitLocalPref = []byte{0, 0, 0, 250}
)

// solePieceAttr returns the value of an attribute that block must hold exactly once.
func solePieceAttr(t *testing.T, block []byte, code attribute.AttributeCode, name string) []byte {
	t.Helper()
	var value []byte
	count := 0
	attrs := attribute.NewAttrIterator(block)
	for {
		typeCode, _, current, ok := attrs.Next()
		if !ok {
			break
		}
		if typeCode == code {
			value = current
			count++
		}
	}
	require.Equal(t, len(block), attrs.Offset(), "the attributes do not walk to their end")
	require.NotZero(t, count, "%s is missing", name)
	require.Equal(t, 1, count, "%s appears more than once", name)
	return value
}

// splitRelayedIPv6Announcement gives SplitWireUpdate one received UPDATE that
// announces 1000 IPv6 prefixes, which is too large for a peer without extended
// messages. It returns the path attributes of each piece. Before that it checks that
// there is more than one piece, that each fits the limit and holds its routes in one
// MP_REACH_NLRI alone, and that the pieces together carry every prefix once, in order.
func splitRelayedIPv6Announcement(t *testing.T) [][]byte {
	t.Helper()
	var prefixes []byte
	for i := range 1000 {
		prefixes = append(prefixes, 64, 0x20, 0x01, 0x0d, 0xb8, byte(i>>8), byte(i), 0, 0)
	}
	// MP_REACH_NLRI stands between the other attributes, which a sender may do, so
	// the splitter has to keep what comes before it and what comes after it.
	body := buildTestUpdatePayload(nil, concatAttrs(
		append([]byte{0x40, 0x01, byte(len(splitOrigin))}, splitOrigin...),
		buildMPReachIPv6(prefixes),
		append([]byte{0x40, 0x02, byte(len(splitASPath))}, splitASPath...),
		append([]byte{0x40, 0x05, byte(len(splitLocalPref))}, splitLocalPref...),
	), nil)
	require.Greater(t, len(body), splitBodyMax, "the UPDATE needs no split")

	updates, err := SplitWireUpdate(NewWireUpdate(body, 0), splitBodyMax, noAddPathCtx)
	require.NoError(t, err)
	require.Greater(t, len(updates), 1, "the UPDATE was not split")

	var carried []byte
	pieces := make([][]byte, 0, len(updates))
	for i, update := range updates {
		require.LessOrEqual(t, len(update.Payload()), splitBodyMax, "piece %d is too large", i)
		withdrawn, err := update.Withdrawn()
		require.NoError(t, err)
		require.Empty(t, withdrawn)
		nlri, err := update.NLRI()
		require.NoError(t, err)
		require.Empty(t, nlri)
		attrs, err := update.Attrs()
		require.NoError(t, err)
		require.NotNil(t, attrs, "piece %d has no attributes", i)

		value := solePieceAttr(t, attrs.Packed(), attribute.AttrMPReachNLRI, "MP_REACH_NLRI")
		mpReach, err := attribute.ParseMPReachNLRI(value)
		require.NoError(t, err)
		require.Equal(t, attribute.AFIIPv6, mpReach.AFI)
		require.Equal(t, attribute.SAFIUnicast, mpReach.SAFI)
		require.NotEmpty(t, mpReach.NLRI, "piece %d announces nothing", i)

		carried = append(carried, mpReach.NLRI...)
		pieces = append(pieces, attrs.Packed())
	}
	require.Equal(t, prefixes, carried, "the pieces do not carry every prefix once")
	return pieces
}

// TestRFC4760RelaySplitPiecesCarryOriginAndASPath proves that SplitWireUpdate writes the
// ORIGIN and the AS_PATH of an oversized MP_REACH_NLRI UPDATE into every piece.
//
// VALIDATES: one received UPDATE of 1000 IPv6 prefixes, with ORIGIN INCOMPLETE and an AS
// path, split for a peer without extended messages. Each piece holds both attributes
// once, and their values are compared.
// PREVENTS: a relay that leaves either attribute out of a piece, which is an
// MP_REACH_NLRI UPDATE of its own on the wire.
//
// RFC requirement: RFC4760-3-3 positive -- SplitWireUpdate makes more than one UPDATE of a
// received MP_REACH_NLRI UPDATE of 1000 IPv6 prefixes whose body is larger than 4077
// octets, and each piece is an MP_REACH_NLRI UPDATE carrying once the ORIGIN (INCOMPLETE)
// and the AS_PATH (64500 64501) the UPDATE had before the split.
func TestRFC4760RelaySplitPiecesCarryOriginAndASPath(t *testing.T) {
	for i, piece := range splitRelayedIPv6Announcement(t) {
		origin := solePieceAttr(t, piece, attribute.AttrOrigin, "ORIGIN")
		require.Equal(t, splitOrigin, origin, "ORIGIN value in piece %d", i)
		asPath := solePieceAttr(t, piece, attribute.AttrASPath, "AS_PATH")
		require.Equal(t, splitASPath, asPath, "AS_PATH value in piece %d", i)
	}
}

// TestRFC4760RelaySplitPiecesCarryLocalPref proves that SplitWireUpdate writes the
// LOCAL_PREF of an oversized MP_REACH_NLRI UPDATE into every piece.
//
// VALIDATES: one received UPDATE of 1000 IPv6 prefixes, with LOCAL_PREF 250, split for a
// peer without extended messages. Each piece holds LOCAL_PREF once, and its value is
// compared.
// PREVENTS: a relay that leaves LOCAL_PREF out of a piece, so an UPDATE that was right
// for an internal peer is wrong once it is split.
//
// RFC requirement: RFC4760-3-4 positive -- SplitWireUpdate makes more than one UPDATE of a
// received MP_REACH_NLRI UPDATE of 1000 IPv6 prefixes whose body is larger than 4077 octets
// and has LOCAL_PREF 250, and each piece is an MP_REACH_NLRI UPDATE carrying LOCAL_PREF 250
// once. The splitter keeps what the UPDATE had; whether it has LOCAL_PREF is decided before.
func TestRFC4760RelaySplitPiecesCarryLocalPref(t *testing.T) {
	for i, piece := range splitRelayedIPv6Announcement(t) {
		localPref := solePieceAttr(t, piece, attribute.AttrLocalPref, "LOCAL_PREF")
		require.Equal(t, splitLocalPref, localPref, "LOCAL_PREF value in piece %d", i)
	}
}
