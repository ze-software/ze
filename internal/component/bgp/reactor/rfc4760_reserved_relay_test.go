// Design: docs/architecture/wire/attributes.md -- the Reserved octet of a relayed MP_REACH_NLRI
// RFC: standards/rfc/short/rfc4760.md -- Section 3, the Reserved octet
// Overview: session_egress_normalize.go -- clearMPReachReserved

package reactor

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// reservedReachAttr is an IPv6 unicast MP_REACH_NLRI announcing 2001:db8:1::/48
// via nextHop with the given Reserved octet.
func reservedReachAttr(nextHop netip.Addr, reserved byte) []byte {
	hop := nextHop.As16()
	value := append([]byte{0, 2, 1, 16}, hop[:]...)
	value = append(value, reserved, 48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01)
	return mpAttr(byte(attribute.AttrMPReachNLRI), value)
}

// reservedReachBody is ORIGIN, AS_PATH, then the MP_REACH_NLRI of
// reservedReachAttr, and MED 7 after it. The legacy NLRI field is empty.
func reservedReachBody(nextHop netip.Addr, reserved byte) []byte {
	attrs := []byte{
		0x40, 1, 1, 0,
		0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9,
	}
	attrs = append(attrs, reservedReachAttr(nextHop, reserved)...)
	attrs = append(attrs, 0x80, 4, 4, 0, 0, 0, 7)
	return egressBody(attrs, nil)
}

// reservedReachBodyMPFirst is reservedReachBody with Reserved 0 and its
// MP_REACH_NLRI ahead of the other attributes, which keep their order.
//
// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if
// present) SHALL be encoded as the very first path attribute in an UPDATE
// message."
func reservedReachBodyMPFirst(nextHop netip.Addr) []byte {
	attrs := reservedReachAttr(nextHop, 0)
	attrs = append(attrs,
		0x40, 1, 1, 0,
		0x40, 2, 6, 2, 1, 0, 0, 0xFD, 0xE9,
		0x80, 4, 4, 0, 0, 0, 7)
	return egressBody(attrs, nil)
}

// TestRFC4760RelayClearsReserved sends a received MP_REACH_NLRI whose Reserved
// octet is 1 through each session writer, with no other edit.
//
// RFC 4760 Section 3: "A 1 octet field that MUST be set to 0, and SHOULD be
// ignored upon receipt."
//
// VALIDATES: the octet leaves as 0 and every other octet keeps its value. The
// filter-override writer also moves the attribute to the front.
// egressWrite checks that the source bytes still hold what they held.
// PREVENTS: a relay repeating the octet a peer set, and the clearing reaching the
// received bytes, which every destination shares.
// RFC requirement: RFC4760-3-1 negative -- an MP_REACH_NLRI received with Reserved 1 is sent with Reserved 0 by the raw, parsed, filter-override and relay session writers; every other octet keeps its value, and only the filter-override writer moves the attribute, to the front of the path attributes.
func TestRFC4760RelayClearsReserved(t *testing.T) {
	nextHop := netip.MustParseAddr("2001:db8::1")
	in := reservedReachBody(nextHop, 1)
	for _, rail := range egressRails {
		t.Run(rail, func(t *testing.T) {
			want := reservedReachBody(nextHop, 0)
			if rail == "override" {
				// RFC 7606 Section 5.1
				want = reservedReachBodyMPFirst(nextHop)
			}
			require.Equal(t, want, egressWrite(t, rail, in, family.IPv6Unicast))
		})
	}
}

// TestRFC4760RelayClearsReservedAfterNextHopRewrite relays the same attribute
// after an export next-hop rewrite, which rebuilds the value from the received one.
//
// VALIDATES: the rewritten attribute leaves first, with the new next hop and
// Reserved 0, and the received body still holds Reserved 1 and its own next hop.
// PREVENTS: the rewrite copying the peer's octet onto the wire.
// RFC requirement: RFC4760-3-1 positive -- an MP_REACH_NLRI relayed with a rewritten next hop is sent with Reserved 0, the received attribute having held 1.
func TestRFC4760RelayClearsReservedAfterNextHopRewrite(t *testing.T) {
	received := reservedReachBody(netip.MustParseAddr("2001:db8::1"), 1)
	source := bytes.Clone(received)
	newHop := netip.MustParseAddr("2001:db8::99")
	hop := newHop.As16()

	var mods filterapi.ModAccumulator
	mods.Op(byte(attribute.AttrMPReachNLRI), filterapi.AttrModSet, hop[:])
	handlers := map[uint8]filterapi.AttrModHandler{
		byte(attribute.AttrMPReachNLRI): mpReachNextHopHandler(),
	}
	rewritten, _, failure := buildModifiedPayload(received, &mods, handlers, nil, nil)
	require.Equal(t, modifyFailureNone, failure)
	require.NotNil(t, rewritten, "the next-hop rewrite produced no body")

	// RFC 7606 Section 5.1
	require.Equal(t, reservedReachBodyMPFirst(newHop), egressWrite(t, "relay", rewritten, family.IPv6Unicast))
	require.Equal(t, source, received, "the received bytes were edited")
}

// TestClearMPReachReservedBounds runs the step on values whose next-hop length
// puts the Reserved octet at, or past, the end of the value.
//
// VALIDATES: the octet is found from the Length of Next Hop octet, 0 and 32
// included, and a value that does not hold it is left as it is.
// PREVENTS: a panic or a write past the attribute on a malformed length.
func TestClearMPReachReservedBounds(t *testing.T) {
	long := append([]byte{0, 2, 1, 32}, bytes.Repeat([]byte{0xAA}, 32)...)
	for _, tc := range []struct {
		name     string
		in, want []byte
	}{
		{"empty", []byte{}, []byte{}},
		{"no next-hop length", []byte{0, 2, 1}, []byte{0, 2, 1}},
		{"next hop fills the value", []byte{0, 1, 1, 4, 9, 9, 9, 9}, []byte{0, 1, 1, 4, 9, 9, 9, 9}},
		{"next hop overruns", []byte{0, 1, 1, 255, 9, 9, 9, 9, 9}, []byte{0, 1, 1, 255, 9, 9, 9, 9, 9}},
		{"zero-length next hop", []byte{0, 1, 133, 0, 7, 9}, []byte{0, 1, 133, 0, 0, 9}},
		{"Reserved is the last octet", []byte{0, 1, 1, 4, 9, 9, 9, 9, 7}, []byte{0, 1, 1, 4, 9, 9, 9, 9, 0}},
		{"32-octet next hop", append(bytes.Clone(long), 7, 9), append(bytes.Clone(long), 0, 9)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearMPReachReserved(tc.in)
			require.Equal(t, tc.want, tc.in)
		})
	}
}

// TestClearMPReachReservedAllocatesNothing measures the egress walk over the
// relayed body.
//
// VALIDATES: the walk that clears the octet allocates nothing.
// PREVENTS: a per-UPDATE allocation on the write path.
func TestClearMPReachReservedAllocatesNothing(t *testing.T) {
	body := reservedReachBody(netip.MustParseAddr("2001:db8::1"), 1)
	allocs := testing.AllocsPerRun(50, func() {
		normalizeTransmittedUpdate(body, nil)
	})
	require.Zero(t, allocs)
}
