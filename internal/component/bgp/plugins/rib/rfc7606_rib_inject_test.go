// Design: docs/architecture/plugin/rib-storage-design.md — BMP wire route injection
// RFC: standards/rfc/short/rfc7606.md — treat-as-withdraw, attribute discard and duplicate attributes on an injected UPDATE

package rib

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// TestInjectTreatAsWithdrawRemovesStoredRoute verifies that an injected UPDATE
// RFC 7606 treats as withdraw removes the stored route of each prefix it names,
// and leaves the routes of prefixes it does not name.
//
// VALIDATES: a BMP-injected UPDATE re-announcing 10.0.0.0/24 with an undefined
// ORIGIN value (RFC 7606 Section 7.1, treat-as-withdraw) removes the route an
// earlier injected UPDATE stored for 10.0.0.0/24, while 10.1.0.0/24, stored by
// the same earlier UPDATE and absent from the malformed one, stays.
// PREVENTS: handleInjectWireRoute returning on treat-as-withdraw without
// withdrawing, which left the earlier route stored and stale.
//
// RFC requirement: RFC7606-2-1 negative — an injected IPv4 UPDATE handled as
// treat-as-withdraw removes the stored route of the prefix it names.
func TestInjectTreatAsWithdrawRemovesStoredRoute(t *testing.T) {
	r := newTestRIBManager(t)
	const peerKey = "router1:peer1"

	announce := []byte{
		0x00, 0x00, // Withdrawn Routes Length 0
		0x00, 0x0e, // Total Path Attribute Length 14
		0x40, 0x01, 0x01, 0x00, // ORIGIN: flags 0x40, type 1, length 1, IGP
		0x40, 0x02, 0x00, // AS_PATH: flags 0x40, type 2, length 0
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01, // NEXT_HOP: 10.0.0.1
		0x18, 0x0a, 0x00, 0x00, // NLRI 10.0.0.0/24
		0x18, 0x0a, 0x01, 0x00, // NLRI 10.1.0.0/24
	}
	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, announce))
	peerRIB := r.ribInPool[bmpProtocolID][peerKey]
	require.NotNil(t, peerRIB)
	require.Equal(t, 2, peerRIB.Len(), "the valid UPDATE stores both prefixes")

	malformed := []byte{
		0x00, 0x00, // Withdrawn Routes Length 0
		0x00, 0x0e, // Total Path Attribute Length 14
		0x40, 0x01, 0x01, 0x03, // ORIGIN: value 3 is undefined (RFC 7606 Section 7.1)
		0x40, 0x02, 0x00, // AS_PATH: flags 0x40, type 2, length 0
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01, // NEXT_HOP: 10.0.0.1
		0x18, 0x0a, 0x00, 0x00, // NLRI 10.0.0.0/24
	}
	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, malformed))

	_, named := peerRIB.Lookup(family.IPv4Unicast, []byte{0x18, 0x0a, 0x00, 0x00})
	assert.False(t, named, "treat-as-withdraw removes the stored 10.0.0.0/24")
	_, other := peerRIB.Lookup(family.IPv4Unicast, []byte{0x18, 0x0a, 0x01, 0x00})
	assert.True(t, other, "10.1.0.0/24, absent from the malformed UPDATE, stays")
	assert.Equal(t, 1, peerRIB.Len())
}

// TestInjectTreatAsWithdrawRemovesStoredMPRoute verifies the same for a route
// carried in MP_REACH_NLRI: treat-as-withdraw removes it as if MP_UNREACH_NLRI
// had named it.
//
// VALIDATES: an injected UPDATE re-announcing 2001:db8::/32 in MP_REACH_NLRI with
// an undefined ORIGIN value removes the route an earlier injected UPDATE stored
// for 2001:db8::/32.
// PREVENTS: the MP path of an injected treat-as-withdraw leaving the route stored.
//
// RFC requirement: RFC7606-2-1 negative — an injected IPv6 MP_REACH_NLRI UPDATE
// handled as treat-as-withdraw removes the stored route of the prefix it names.
func TestInjectTreatAsWithdrawRemovesStoredMPRoute(t *testing.T) {
	r := newTestRIBManager(t)
	const peerKey = "router1:peer1"

	announce := []byte{
		0x00, 0x00, // Withdrawn Routes Length 0
		0x00, 0x24, // Total Path Attribute Length 36
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x00, // AS_PATH: empty
		0x80, 0x0e, 0x1a, // MP_REACH_NLRI: flags 0x80, type 14, length 26
		0x00, 0x02, 0x01, // AFI 2 (IPv6), SAFI 1 (unicast)
		0x10,                                           // Next Hop length 16
		0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00, 0x00, 0x00, // Next Hop 2001:db8::1
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01,
		0x00,                         // Reserved
		0x20, 0x20, 0x01, 0x0d, 0xb8, // NLRI 2001:db8::/32
	}
	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, announce))
	peerRIB := r.ribInPool[bmpProtocolID][peerKey]
	require.NotNil(t, peerRIB)
	_, stored := peerRIB.Lookup(family.IPv6Unicast, []byte{0x20, 0x20, 0x01, 0x0d, 0xb8})
	require.True(t, stored, "the valid UPDATE stores 2001:db8::/32")

	malformed := []byte{
		0x00, 0x00, // Withdrawn Routes Length 0
		0x00, 0x24, // Total Path Attribute Length 36
		0x40, 0x01, 0x01, 0x03, // ORIGIN: value 3 is undefined (RFC 7606 Section 7.1)
		0x40, 0x02, 0x00, // AS_PATH: empty
		0x80, 0x0e, 0x1a, // MP_REACH_NLRI: flags 0x80, type 14, length 26
		0x00, 0x02, 0x01, // AFI 2 (IPv6), SAFI 1 (unicast)
		0x10,                                           // Next Hop length 16
		0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00, 0x00, 0x00, // Next Hop 2001:db8::1
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01,
		0x00,                         // Reserved
		0x20, 0x20, 0x01, 0x0d, 0xb8, // NLRI 2001:db8::/32
	}
	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, malformed))

	_, stored = peerRIB.Lookup(family.IPv6Unicast, []byte{0x20, 0x20, 0x01, 0x0d, 0xb8})
	assert.False(t, stored, "treat-as-withdraw removes the stored 2001:db8::/32")
	assert.Equal(t, 0, peerRIB.Len())
}

// TestInjectAttributeDiscardStoresRouteWithoutAttribute verifies that an injected
// UPDATE whose RFC 7606 verdict is attribute discard is stored without the
// malformed attribute, which an ATTR_TOMBSTONE marker replaces, and that the
// caller's buffer is left as it arrived.
//
// VALIDATES: a BMP-injected UPDATE for 10.0.0.0/24 carrying a 6-octet AGGREGATOR
// (RFC 7606 Section 7.7: 8 octets once four-octet AS numbers apply, attribute
// discard) stores 10.0.0.0/24 with no AGGREGATOR and with the marker
// c0 fc 06 07 02 00 00 00 00 (code 7, reason 2 invalid length), and the
// caller's UPDATE bytes are unchanged after the call.
// PREVENTS: handleInjectWireRoute storing the malformed AGGREGATOR as received, and
// ApplyAttrDiscard's in-place rewrite reaching the BMP receiver's buffer.
//
// RFC requirement: RFC7606-2-2 negative — an injected UPDATE's malformed AGGREGATOR
// is not stored with the route; an ATTR_TOMBSTONE marker stands in its place.
func TestInjectAttributeDiscardStoresRouteWithoutAttribute(t *testing.T) {
	r := newTestRIBManager(t)
	const peerKey = "router1:peer1"

	update := []byte{
		0x00, 0x00, // Withdrawn Routes Length 0
		0x00, 0x17, // Total Path Attribute Length 23
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x00, // AS_PATH: empty
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01, // NEXT_HOP: 10.0.0.1
		0xc0, 0x07, 0x06, // AGGREGATOR: flags 0xc0, type 7, length 6 (8 expected)
		0xfd, 0xe8, 0x0a, 0x00, 0x00, 0x01, // AS 65000 (two octets), 10.0.0.1
		0x18, 0x0a, 0x00, 0x00, // NLRI 10.0.0.0/24
	}
	received := bytes.Clone(update)
	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, update))
	assert.Equal(t, received, update, "the caller's buffer is unchanged")

	peerRIB := r.ribInPool[bmpProtocolID][peerKey]
	require.NotNil(t, peerRIB)
	entry, stored := peerRIB.Lookup(family.IPv4Unicast, []byte{0x18, 0x0a, 0x00, 0x00})
	require.True(t, stored, "the UPDATE continues to be processed: 10.0.0.0/24 is stored")

	present := map[attribute.AttributeCode]bool{}
	require.NoError(t, entry.EachAttribute(func(code attribute.AttributeCode, _ byte, _ []byte) { present[code] = true }))
	assert.False(t, present[attribute.AttrAggregator], "the malformed AGGREGATOR is not stored")
	assert.True(t, present[attribute.AttrOrigin], "the valid attributes are stored")
	wire, err := entry.ToWireBytes()
	require.NoError(t, err)
	assert.True(t, bytes.Contains(wire, []byte{0xc0, 0xfc, 0x06, 0x07, 0x02, 0x00, 0x00, 0x00, 0x00}),
		"the stored attributes carry the ATTR_TOMBSTONE for code 7: %x", wire)
	assert.False(t, bytes.Contains(wire, []byte{0xfd, 0xe8, 0x0a, 0x00, 0x00, 0x01}),
		"the AGGREGATOR value is gone from the stored attributes: %x", wire)
}

// TestInjectDuplicateAttributeKeepsFirst verifies that an injected UPDATE naming
// an attribute twice is stored with the first occurrence only.
//
// VALIDATES: a BMP-injected UPDATE for 10.0.0.0/24 carrying MULTI_EXIT_DISC 100
// then MULTI_EXIT_DISC 200 (RFC 7606 Section 3.g: every occurrence after the
// first is discarded) stores 10.0.0.0/24 with 80 04 04 00 00 00 64 and without
// the second value, and the caller's UPDATE bytes are unchanged after the call.
// PREVENTS: the duplicate reaching storage, whose parser refuses a repeated code
// and so stored no route at all for the UPDATE.
//
// RFC requirement: RFC7606-3.g-2 negative — the second MULTI_EXIT_DISC of an injected
// UPDATE is not stored, and the route is stored with the first.
func TestInjectDuplicateAttributeKeepsFirst(t *testing.T) {
	r := newTestRIBManager(t)
	const peerKey = "router1:peer1"

	update := []byte{
		0x00, 0x00, // Withdrawn Routes Length 0
		0x00, 0x1c, // Total Path Attribute Length 28
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x00, // AS_PATH: empty
		0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01, // NEXT_HOP: 10.0.0.1
		0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x64, // MULTI_EXIT_DISC: 100
		0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0xc8, // MULTI_EXIT_DISC again: 200
		0x18, 0x0a, 0x00, 0x00, // NLRI 10.0.0.0/24
	}
	received := bytes.Clone(update)
	require.NoError(t, r.handleInjectWireRoute("bmp", peerKey, update))
	assert.Equal(t, received, update, "the caller's buffer is unchanged")

	peerRIB := r.ribInPool[bmpProtocolID][peerKey]
	require.NotNil(t, peerRIB)
	entry, stored := peerRIB.Lookup(family.IPv4Unicast, []byte{0x18, 0x0a, 0x00, 0x00})
	require.True(t, stored, "the UPDATE continues to be processed: 10.0.0.0/24 is stored")

	wire, err := entry.ToWireBytes()
	require.NoError(t, err)
	assert.True(t, bytes.Contains(wire, []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x64}),
		"the first MULTI_EXIT_DISC is stored: %x", wire)
	assert.False(t, bytes.Contains(wire, []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0xc8}),
		"the second MULTI_EXIT_DISC is not stored: %x", wire)
}
