// Design: docs/architecture/pool-architecture.md — Adj-RIB-Out compact storage tests

package rib

import (
	"encoding/binary"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
)

func TestPackEventAttrs_AllFields(t *testing.T) {
	med := uint32(100)
	lp := uint32(200)
	event := &Event{
		Origin:              "igp",
		ASPath:              []uint32{65001, 65002},
		MED:                 &med,
		LocalPreference:     &lp,
		Communities:         []string{"65000:100"},
		LargeCommunities:    []string{"65000:1:2"},
		ExtendedCommunities: []string{"0002000100000001"},
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv4Unicast: {{
				NextHop: "10.0.0.1",
				Action:  routeaction.Add,
				NLRIs:   []any{"10.0.0.0/24"},
			}},
		},
	}

	packed := packEventAttrs(event, "10.0.0.1")
	require.NotEmpty(t, packed)

	handle, err := pool.RibOut.Intern(packed)
	require.NoError(t, err)
	defer func() { _ = pool.RibOut.Release(handle) }()

	entry := ribOutEntry{MsgID: 1, AttrHandle: handle}
	route := reconstructRoute(entry, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("10.0.0.0/24")})

	assert.Equal(t, "10.0.0.1", route.NextHop, "NextHop must survive round-trip")
	assert.NotNil(t, route.Origin, "Origin must survive round-trip")
	assert.Equal(t, attribute.Origin(0), *route.Origin)
	assert.Equal(t, []uint32{65001, 65002}, route.ASPath)
	require.NotNil(t, route.MED)
	assert.Equal(t, uint32(100), *route.MED)
	require.NotNil(t, route.LocalPreference)
	assert.Equal(t, uint32(200), *route.LocalPreference)
	assert.Len(t, route.Communities, 1)
	assert.Len(t, route.LargeCommunities, 1)
	assert.Equal(t, attribute.LargeCommunity{GlobalAdmin: 65000, LocalData1: 1, LocalData2: 2}, route.LargeCommunities[0])
	assert.Len(t, route.ExtendedCommunities, 1)
}

func TestPackEventAttrs_ASPathOver255(t *testing.T) {
	asns := make([]uint32, 300)
	for i := range asns {
		asns[i] = uint32(65000 + i)
	}

	event := &Event{
		Origin: "igp",
		ASPath: asns,
	}

	packed := packEventAttrs(event, "")
	require.NotEmpty(t, packed)

	handle, err := pool.RibOut.Intern(packed)
	require.NoError(t, err)
	defer func() { _ = pool.RibOut.Release(handle) }()

	entry := ribOutEntry{MsgID: 1, AttrHandle: handle}
	route := reconstructRoute(entry, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("10.0.0.0/24")})

	assert.Len(t, route.ASPath, 300, "all 300 ASNs must survive multi-segment encoding")
	for i, asn := range route.ASPath {
		assert.Equal(t, uint32(65000+i), asn, "ASN at index %d", i)
	}
}

func TestParseOutRouteKey(t *testing.T) {
	tests := []struct {
		key    string
		prefix string
		pathID uint32
	}{
		{"10.0.0.0/24", "10.0.0.0/24", 0},
		{"10.0.0.0/24:42", "10.0.0.0/24", 42},
		{"2001:db8::/32", "2001:db8::/32", 0},
		{"2001:db8::/32:7", "2001:db8::/32", 7},
	}
	for _, tt := range tests {
		prefix, pathID := parseOutRouteKey(tt.key)
		assert.Equal(t, tt.prefix, prefix, "key=%q", tt.key)
		assert.Equal(t, tt.pathID, pathID, "key=%q", tt.key)
	}
}

// TestRibOutSourceOwnership keeps one destination's withdrawal from releasing
// another destination's source, including when their selected origins differ.
func TestRibOutSourceOwnership(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.IPv4Unicast
	key := ribOutKey{Prefix: netip.MustParsePrefix("10.0.0.0/24")}
	raw := []byte{24, 10, 0, 0}
	r.peerMeta[101] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.10")}
	first := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[201] = &peerMetadata{Address: first}
	second := netip.MustParseAddr("192.0.2.2")
	r.peerMeta[202] = &peerMetadata{Address: second}
	r.storeSentEntries(201, fam, raw, false, ribOutEntry{SourceOwner: 101}, "192.0.2.10", false, false, nil, 0)
	r.storeSentEntries(202, fam, raw, false, ribOutEntry{SourceOwner: 102}, "192.0.2.11", false, false, nil, 0)
	assert.Equal(t, "192.0.2.10", testRibOutGet(&r.ribOut, 201, fam, key).SourcePeer)
	assert.Equal(t, "192.0.2.11", testRibOutGet(&r.ribOut, 202, fam, key).SourcePeer)
	_, _, err := r.markStaleCommand([]string{"192.0.2.10", "0", "2"})
	require.NoError(t, err)
	assert.Equal(t, uint8(2), testRibOutGet(&r.ribOut, 201, fam, key).StaleLevel)
	assert.Zero(t, testRibOutGet(&r.ribOut, 202, fam, key).StaleLevel, "a different destination's origin must stay fresh")
	r.removeSentNLRIs(201, fam, raw, false)
	r.removeSentNLRIs(201, fam, raw, false)
	assert.Equal(t, "192.0.2.11", testRibOutGet(&r.ribOut, 202, fam, key).SourcePeer)
	r.removeSentNLRIs(202, fam, raw, false)
	assert.Equal(t, 0, r.ribOut.TotalLen())
}

// TestRibOutSourceReplay preserves received ownership on replay feedback, while
// a new locally injected advertisement deliberately takes ownership.
func TestRibOutSourceReplay(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.IPv4Unicast
	key := ribOutKey{Prefix: netip.MustParsePrefix("10.0.0.0/24")}
	raw := []byte{24, 10, 0, 0}
	peer := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[201] = &peerMetadata{Address: peer}
	r.storeSentEntries(201, fam, raw, false, ribOutEntry{StaleLevel: 2, SourceOwner: 101}, "192.0.2.10", false, false, nil, 0)
	r.storeSentEntries(201, fam, raw, false, ribOutEntry{}, "", true, false, nil, 0)
	assert.Equal(t, "192.0.2.10", testRibOutGet(&r.ribOut, 201, fam, key).SourcePeer)
	assert.Equal(t, uint8(2), testRibOutGet(&r.ribOut, 201, fam, key).StaleLevel)
	r.storeSentEntries(201, fam, raw, false, ribOutEntry{}, "", false, false, nil, 0)
	assert.Empty(t, testRibOutGet(&r.ribOut, 201, fam, key).SourcePeer)
	assert.Zero(t, testRibOutGet(&r.ribOut, 201, fam, key).StaleLevel)
	r.removeSentNLRIs(201, fam, raw, false)
}

func TestReconstructRoute_InvalidHandle(t *testing.T) {
	entry := ribOutEntry{MsgID: 42, SourcePeer: "src"}
	route := reconstructRoute(entry, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("10.0.0.0/24")})

	assert.Equal(t, uint64(42), route.MsgID)
	assert.Equal(t, "10.0.0.0/24", route.Prefix)
	assert.Equal(t, "src", route.SourcePeer)
	assert.Empty(t, route.NextHop, "no wire bytes means no NextHop")
}

func TestParseASPathWire_MultiSegment(t *testing.T) {
	// 2 segments: AS_SEQUENCE(2 ASNs) + AS_SET(1 ASN)
	var buf []byte
	// Segment 1: AS_SEQUENCE with 2 ASNs
	buf = append(buf, 2, 2) // type=SEQUENCE, count=2
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, 65001)
	buf = append(buf, b...)
	binary.BigEndian.PutUint32(b, 65002)
	buf = append(buf, b...)
	// Segment 2: AS_SET with 1 ASN
	buf = append(buf, 1, 1) // type=SET, count=1
	binary.BigEndian.PutUint32(b, 65003)
	buf = append(buf, b...)

	result := parseASPathWire(buf)
	// All segments flattened into single slice
	assert.Equal(t, []uint32{65001, 65002, 65003}, result)
}

// packEventAttrs only encodes NEXT_HOP (type 3) for IPv4. IPv6 next-hops
// live in MP_REACH_NLRI which packEventAttrs does not build. This is
// acceptable: the JSON event path without raw-attributes is external-plugin
// only, and IPv6 families always have raw wire bytes in the structured path.
func TestPackEventAttrs_IPv6NextHopNotPacked(t *testing.T) {
	event := &Event{
		Origin: "igp",
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv6Unicast: {{
				NextHop: "2001:db8::1",
				Action:  routeaction.Add,
				NLRIs:   []any{"2001:db8::/32"},
			}},
		},
	}

	packed := packEventAttrs(event, "2001:db8::1")
	handle, err := pool.RibOut.Intern(packed)
	require.NoError(t, err)
	defer func() { _ = pool.RibOut.Release(handle) }()

	entry := ribOutEntry{MsgID: 1, AttrHandle: handle}
	route := reconstructRoute(entry, family.IPv6Unicast, ribOutKey{Prefix: netip.MustParsePrefix("2001:db8::/32")})

	assert.Empty(t, route.NextHop, "IPv6 next-hop not encoded by packEventAttrs (requires MP_REACH)")
}

func TestExtractNextHopFromMPReach_IPv6(t *testing.T) {
	// AFI(2) + SAFI(1) + NH-Len(1) + NextHop(16) + Reserved(1)
	value := make([]byte, 4+16+1)
	binary.BigEndian.PutUint16(value[0:], 2) // AFI IPv6
	value[2] = 1                             // SAFI unicast
	value[3] = 16                            // NH length
	copy(value[4:], net.ParseIP("2001:db8::1").To16())
	value[20] = 0 // reserved

	nh := extractNextHopFromMPReach(value)
	assert.Equal(t, "2001:db8::1", nh)
}

// TestUnparsableCommunityStringsPackNoAttribute holds the fail-closed shape of
// packEventAttrs: an attribute is written only when a member actually parsed.
//
// Each of the three parsers drops a string it cannot read and returns the rest,
// so a slice whose members all fail yields an empty value. appendAttr writes a
// well-formed header over whatever it is given, so guarding on the LENGTH OF THE
// EVENT SLICE emitted `C0 10 00` -- a zero-length EXTENDED_COMMUNITIES -- into
// the interned ribOut bytes that are replayed to a peer on reconnect. RFC 4271
// Section 4.3 defines these attributes as a set of fixed-width members, so a
// zero-length one is malformed, and RFC 7606 makes a conforming peer
// treat-as-withdraw or send a NOTIFICATION.
//
// The strings below are deliberately unparsable in each vocabulary: not 16 hex
// characters, not a named form, not an AS:NN pair.
func TestUnparsableCommunityStringsPackNoAttribute(t *testing.T) {
	event := &Event{
		Communities:         []string{"not-a-community"},
		LargeCommunities:    []string{"not-a-large-community"},
		ExtendedCommunities: []string{"not-an-ext-community"},
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv4Unicast: {{
				NextHop: "10.0.0.1",
				Action:  routeaction.Add,
				NLRIs:   []any{"10.0.0.0/24"},
			}},
		},
	}

	packed := packEventAttrs(event, "10.0.0.1")

	// Walk the attributes and refuse any zero-length one. Reading the bytes
	// rather than asserting a total length keeps the test honest if an
	// unrelated attribute is added later.
	for i := 0; i+2 < len(packed); {
		flags, code := packed[i], packed[i+1]
		var valLen int
		var hdr int
		if flags&0x10 == 0 {
			valLen = int(packed[i+2])
			hdr = 3
		} else {
			valLen = int(packed[i+2])<<8 | int(packed[i+3])
			hdr = 4
		}
		if valLen == 0 {
			t.Errorf("attribute type %d packed with length 0: a set-valued attribute "+
				"with no members is malformed under RFC 4271 Section 4.3, and this one "+
				"reaches a peer on reconnect", code)
		}
		i += hdr + valLen
	}
}
