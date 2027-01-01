// Design: docs/architecture/plugin/rib-storage-design.md -- compact Adj-RIB-Out storage tests
// Related: ribout_store.go -- ribOutStore, cidr4OutKey, cidr6OutKey, cidrOutEntry
package rib

import (
	"encoding/binary"
	"net/netip"
	"reflect"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
)

func typeContainsPointer(t reflect.Type) bool {
	// Only Go composite kinds can hide a GC pointer; primitive scalar kinds cannot.
	//exhaustive:ignore
	switch t.Kind() {
	case reflect.Pointer, reflect.UnsafePointer, reflect.String, reflect.Slice,
		reflect.Map, reflect.Chan, reflect.Func, reflect.Interface:
		return true
	case reflect.Array:
		return typeContainsPointer(t.Elem())
	case reflect.Struct:
		for field := range t.Fields() {
			if typeContainsPointer(field.Type) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// TestRibOutStoreCompactSizes verifies the memory footprint and pointer-free
// layout of the compact CIDR keys and entry value.
//
// VALIDATES: cidr4OutKey (12B), cidr6OutKey (24B), and cidrOutEntry (40B) stay
// compact and contain zero GC pointers so Go allocates their map buckets noscan.
// PREVENTS: Accidental addition of string/slice/map/pointer fields regressing
// Adj-RIB-Out heap size or GC scan cost.
func TestRibOutStoreCompactSizes(t *testing.T) {
	assert.Equal(t, uintptr(12), unsafe.Sizeof(cidr4OutKey{}), "cidr4OutKey must be 12 bytes")
	assert.Equal(t, uintptr(24), unsafe.Sizeof(cidr6OutKey{}), "cidr6OutKey must be 24 bytes")
	assert.LessOrEqual(t, unsafe.Sizeof(cidrOutEntry{}), uintptr(64), "cidrOutEntry must be <= 64 bytes")
	assert.Equal(t, uintptr(40), unsafe.Sizeof(cidrOutEntry{}), "cidrOutEntry must be 40 bytes")

	assert.False(t, typeContainsPointer(reflect.TypeFor[cidr4OutKey]()), "cidr4OutKey must have 0 GC pointers")
	assert.False(t, typeContainsPointer(reflect.TypeFor[cidr6OutKey]()), "cidr6OutKey must have 0 GC pointers")
	assert.False(t, typeContainsPointer(reflect.TypeFor[cidrOutEntry]()), "cidrOutEntry must have 0 GC pointers")

	t.Logf("before: ribOutKey=%dB + ribOutEntry=%dB = %dB",
		unsafe.Sizeof(ribOutKey{}), unsafe.Sizeof(ribOutEntry{}),
		unsafe.Sizeof(ribOutKey{})+unsafe.Sizeof(ribOutEntry{}))
	t.Logf("after:  cidr4OutKey=%dB + cidrOutEntry=%dB = %dB; cidr6OutKey=%dB + cidrOutEntry=%dB = %dB",
		unsafe.Sizeof(cidr4OutKey{}), unsafe.Sizeof(cidrOutEntry{}),
		unsafe.Sizeof(cidr4OutKey{})+unsafe.Sizeof(cidrOutEntry{}),
		unsafe.Sizeof(cidr6OutKey{}), unsafe.Sizeof(cidrOutEntry{}),
		unsafe.Sizeof(cidr6OutKey{})+unsafe.Sizeof(cidrOutEntry{}))
}

// TestRibOutStoreRoundTrip verifies lossless round-trip storage across IPv4
// CIDR, IPv6 CIDR, ADD-PATH, opaque non-CIDR families, and rare extra fields.
//
// VALIDATES: Every field of ribOutEntry round-trips identically through
// ribOutStore for IPv4, IPv6, IPv4-in-IPv6, ADD-PATH PathID 0 vs nonzero,
// opaque families, and CIDR entries with NativeNLRI/InputMeta extras.
// PREVENTS: Silent field truncation, flag bit collisions, or lost extras.
func TestRibOutStoreRoundTrip(t *testing.T) {
	var s ribOutStore

	sentRef, err := pool.StoreSent([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 198, 51, 100, 42})
	require.NoError(t, err)
	t.Cleanup(func() { pool.ReleaseSent(sentRef) })
	inputRef, err := pool.StoreSent([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 198, 51, 100, 43})
	require.NoError(t, err)
	t.Cleanup(func() { pool.ReleaseSent(inputRef) })
	require.NotEqual(t, sentRef, inputRef, "two blocks have two references, so a swap of the fields shows")

	fullCIDR := ribOutEntry{
		MsgID:              1001,
		DestinationSession: 2002,
		AttrHandle:         sentRef,
		StaleLevel:         2,
		ConfigStatic:       true,
		NextHopSelf:        true,
		Selected:           true,
		DirectOrigin:       true,
		AddPath:            true,
		NextHop:            "192.0.2.1",
		SourcePeer:         "192.0.2.10",
		SourceMessageID:    3003,
		SourcePolicyEpoch:  4004,
		SourceID:           5005,
		SourceOwner:        6006,
		SourceConnectionID: 7007,
		SourcePath:         8008,
		SourceAddPath:      true,
		LocalOrigin:        true,
		InputKind:          ribOutInputDistinct,
		InputRail:          wireu.PrePolicyRailAnnounce,
		InputASN4:          true,
		InputHandle:        inputRef,
		InputMPNextHop:     "\x00\x02\x01\x10\x20\x01\x0d\xb8\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01",
	}

	v4Cases := []ribOutKey{
		{Prefix: netip.MustParsePrefix("0.0.0.0/0"), PathID: 0},
		{Prefix: netip.MustParsePrefix("10.0.0.0/24"), PathID: 0},
		{Prefix: netip.MustParsePrefix("10.0.0.0/24"), PathID: 7},
		{Prefix: netip.MustParsePrefix("198.51.100.128/25"), PathID: 42},
		{Prefix: netip.MustParsePrefix("203.0.113.9/32"), PathID: 0},
	}
	for i, key := range v4Cases {
		want := fullCIDR
		want.MsgID += uint64(i)
		want.AddPath = i%2 == 0
		want.refused = i%2 == 1
		old, existed := s.Set(101, family.IPv4Unicast, key, want)
		require.False(t, existed)
		require.Equal(t, ribOutEntry{}, old)

		got, ok := s.Get(101, family.IPv4Unicast, key)
		require.True(t, ok)
		require.Equal(t, want, got)
	}
	assert.Equal(t, len(v4Cases), s.FamilyLen(101, family.IPv4Unicast))
	assert.Equal(t, 4, s.FamilyView(101, family.IPv4Unicast).DistinctPrefixCount(),
		"10.0.0.0/24 with PathID 0 and PathID 7 must count as 1 distinct prefix")
	assert.Nil(t, s.peers[101].families[family.IPv4Unicast].extra4, "standard CIDR routes must not allocate extra4")

	v6Cases := []ribOutKey{
		{Prefix: netip.MustParsePrefix("::/0"), PathID: 0},
		{Prefix: netip.MustParsePrefix("2001:db8::/32"), PathID: 0},
		{Prefix: netip.MustParsePrefix("2001:db8::/32"), PathID: 9},
		{Prefix: netip.MustParsePrefix("::ffff:192.0.2.0/120"), PathID: 3},
		{Prefix: netip.MustParsePrefix("2001:db8::1/128"), PathID: 0},
	}
	for i, key := range v6Cases {
		want := fullCIDR
		want.MsgID += uint64(100 + i)
		_, existed := s.Set(101, family.IPv6Unicast, key, want)
		require.False(t, existed)

		got, ok := s.Get(101, family.IPv6Unicast, key)
		require.True(t, ok)
		require.Equal(t, want, got)
	}
	assert.Equal(t, len(v6Cases), s.FamilyLen(101, family.IPv6Unicast))
	assert.Equal(t, 4, s.FamilyView(101, family.IPv6Unicast).DistinctPrefixCount())
	assert.Nil(t, s.peers[101].families[family.IPv6Unicast].extra6, "standard IPv6 CIDR routes must not allocate extra6")

	// Rare extra fields on a CIDR entry (NativeNLRI + InputMeta).
	extraKey := ribOutKey{Prefix: netip.MustParsePrefix("192.0.2.0/24"), PathID: 5}
	withExtra := fullCIDR
	withExtra.NativeNLRI = string([]byte{24, 192, 0, 2})
	withExtra.InputMeta = map[string]any{"rpki": uint8(1), "tag": "edge"}
	s.Set(101, family.IPv4Unicast, extraKey, withExtra)
	gotExtra, ok := s.Get(101, family.IPv4Unicast, extraKey)
	require.True(t, ok)
	require.True(t, reflect.DeepEqual(withExtra, gotExtra))
	require.NotNil(t, s.peers[101].families[family.IPv4Unicast].extra4)

	// Overwriting with an entry without extras must clean up extra4.
	prevExtra, existed := s.Set(101, family.IPv4Unicast, extraKey, fullCIDR)
	require.True(t, existed)
	require.True(t, reflect.DeepEqual(withExtra, prevExtra))
	assert.Nil(t, s.peers[101].families[family.IPv4Unicast].extra4, "extra4 must be nil when no CIDR entry carries extras")

	// Non-CIDR opaque family (FlowSpec).
	flowFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	flowKey := ribOutKey{Native: "\x01\x18\xc6\x33\x64", PathID: 11}
	flowEntry := fullCIDR
	flowEntry.NativeNLRI = "\x05\x01\x18\xc6\x33\x64"
	flowEntry.InputMeta = map[string]any{"origin": "flow"}
	s.Set(101, flowFam, flowKey, flowEntry)
	gotFlow, ok := s.Get(101, flowFam, flowKey)
	require.True(t, ok)
	require.True(t, reflect.DeepEqual(flowEntry, gotFlow))
	assert.Equal(t, 3, s.PeerFamilyCount(101))
	assert.Equal(t, len(v4Cases)+len(v6Cases)+2, s.TotalLen())
}

// TestRibOutStoreReclaimAndProvenanceReuse verifies empty-map reclamation on
// mass withdrawal, peer deletion on empty, and provenance slot recycling.
//
// VALIDATES: Mass withdrawal past ribOutReclaimPeakThreshold reclaims the map
// backing table, deleting the last route removes peer/family containers, and
// provenance refcounting frees and recycles slots on source churn.
// PREVENTS: Retained empty map buckets or unbounded provenance table growth.
func TestRibOutStoreReclaimAndProvenanceReuse(t *testing.T) {
	var s ribOutStore
	const count = ribOutReclaimPeakThreshold + 128

	// Keep one IPv6 route in the same family container so the familyRibOut
	// stays alive while we test f.v4 nil-reclamation independently.
	anchorKey := ribOutKey{Prefix: netip.MustParsePrefix("2001:db8::/32")}
	s.Set(1, family.IPv4Unicast, anchorKey, ribOutEntry{MsgID: 1, SourcePeer: "192.0.2.1"})

	for i := range count {
		pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		s.Set(1, family.IPv4Unicast, ribOutKey{Prefix: pfx}, ribOutEntry{
			MsgID:              uint64(i + 10),
			DestinationSession: 77,
			SourceOwner:        500,
			SourcePeer:         "192.0.2.10",
		})
	}
	f := s.peers[1].families[family.IPv4Unicast]
	require.GreaterOrEqual(t, f.peakV4, count)
	require.Equal(t, 2, len(s.peers[1].provIndex), "all 1152 IPv4 routes share 1 provenance slot + 1 anchor slot")

	for i := range count {
		pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 0}), 24)
		_, existed := s.Delete(1, family.IPv4Unicast, ribOutKey{Prefix: pfx})
		require.True(t, existed)
	}
	assert.Nil(t, f.v4, "f.v4 must be nil-reclaimed after emptying from peak >= threshold")
	assert.Equal(t, 0, f.peakV4, "peakV4 must reset after reclamation")
	assert.Equal(t, 1, len(s.peers[1].provIndex), "released provenance slot must leave provIndex")
	assert.Len(t, s.peers[1].freeProvs, 1, "released provenance slot must be queued for reuse")

	// Inserting a route with a new provenance must reuse the freed slot.
	slotsBefore := len(s.peers[1].provs)
	s.Set(1, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.100.0/24")}, ribOutEntry{
		MsgID:       9999,
		SourceOwner: 600,
		SourcePeer:  "192.0.2.20",
	})
	assert.Equal(t, slotsBefore, len(s.peers[1].provs), "freed provenance slot must be reused")
	assert.Empty(t, s.peers[1].freeProvs)

	// Deleting the remaining routes must remove both family and peer containers.
	s.Delete(1, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.100.0/24")})
	s.Delete(1, family.IPv4Unicast, anchorKey)
	assert.False(t, s.HasPeer(1), "empty peer must be removed from store")
	assert.Equal(t, 0, s.PeerCount())
	assert.Equal(t, 0, s.TotalLen())
}

// TestRibOutStoreReleaseAndDeletePeer verifies that ReleaseAndDeletePeer drops
// both AttrHandle and distinct InputHandle references in pool.RibOut.
//
// VALIDATES: Pool references owned by compact CIDR entries are released without
// leaking slots when a destination peer is retired.
// PREVENTS: Attribute pool leaks on peer removal.
func TestRibOutStoreReleaseAndDeletePeer(t *testing.T) {
	sentHandle, err := pool.StoreSent([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 198, 51, 100, 99})
	require.NoError(t, err)
	inputHandle, err := pool.StoreSent([]byte{0x40, 1, 1, 2, 0x40, 2, 0, 0x40, 3, 4, 198, 51, 100, 98})
	require.NoError(t, err)

	var s ribOutStore
	s.Set(42, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.100.0/24")}, ribOutEntry{
		MsgID:       1,
		AttrHandle:  sentHandle,
		InputKind:   ribOutInputDistinct,
		InputHandle: inputHandle,
	})
	s.ReleaseAndDeletePeer(42)

	assert.False(t, s.HasPeer(42))
	assert.False(t, sentBlockHeld(t, sentHandle), "sent AttrHandle must be released")
	assert.False(t, sentBlockHeld(t, inputHandle), "distinct InputHandle must be released")
}

// TestWireToCIDROutKeyParity verifies that wireToCIDR4OutKey and
// wireToCIDR6OutKey match ribOutRouteKey across valid and invalid inputs.
//
// VALIDATES: Direct wire-to-CIDR key decoding masks host bits identically to
// netip.Prefix.Masked() and rejects malformed lengths identically.
// PREVENTS: Key mismatch between hot-path structured writes and slow-path reads.
func TestWireToCIDROutKeyParity(t *testing.T) {
	v4Inputs := [][]byte{
		{0},
		{1, 0xff},
		{7, 0xff},
		{8, 10},
		{24, 192, 168, 1},
		{25, 198, 51, 100, 0xff},
		{32, 203, 0, 113, 9},
		{33, 1, 2, 3, 4, 5}, // invalid length
		{24, 10, 0},         // truncated
		{},                  // empty
	}
	for _, addPath := range []bool{false, true} {
		for _, base := range v4Inputs {
			raw := base
			if addPath {
				buf := make([]byte, 4+len(base))
				binary.BigEndian.PutUint32(buf[:4], 17)
				copy(buf[4:], base)
				raw = buf
			}
			want, wantOK := ribOutRouteKey(family.IPv4Unicast, raw, addPath)
			got4, gotOK := wireToCIDR4OutKey(raw, addPath)
			require.Equal(t, wantOK, gotOK, "v4 addPath=%v raw=%x", addPath, raw)
			if gotOK {
				require.Equal(t, want, got4.ribOutKey(), "v4 key mismatch raw=%x", raw)
			}
		}
	}

	v6Inputs := [][]byte{
		{0},
		{1, 0xff},
		{32, 0x20, 0x01, 0x0d, 0xb8},
		{33, 0x20, 0x01, 0x0d, 0xb8, 0xff},
		{128, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1},
		{129, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0},
		{64, 0x20, 0x01}, // truncated
		{},               // empty
	}
	for _, addPath := range []bool{false, true} {
		for _, base := range v6Inputs {
			raw := base
			if addPath {
				buf := make([]byte, 4+len(base))
				binary.BigEndian.PutUint32(buf[:4], 99)
				copy(buf[4:], base)
				raw = buf
			}
			want, wantOK := ribOutRouteKey(family.IPv6Unicast, raw, addPath)
			got6, gotOK := wireToCIDR6OutKey(raw, addPath)
			require.Equal(t, wantOK, gotOK, "v6 addPath=%v raw=%x", addPath, raw)
			if gotOK {
				require.Equal(t, want, got6.ribOutKey(), "v6 key mismatch raw=%x", raw)
			}
		}
	}
}

// TestStoreSentEntriesIPv4ZeroAlloc verifies that the hot IPv4 CIDR write path
// in storeSentEntries does not allocate Prefix.String() or intermediate objects.
//
// VALIDATES: Updating an existing IPv4 CIDR route via storeSentEntries performs
// zero heap allocations once the peer/family map is warm.
// PREVENTS: Hot-path string formatting or interface boxing regressions.
func TestStoreSentEntriesIPv4ZeroAlloc(t *testing.T) {
	r := newTestRIBManager(t)
	t.Cleanup(func() { r.ribOut.ReleaseAll() })

	handle, err := pool.StoreSent([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
	require.NoError(t, err)
	t.Cleanup(func() { pool.ReleaseSent(handle) })

	fam := family.IPv4Unicast
	raw := []byte{24, 198, 51, 100}
	tmpl := ribOutEntry{
		MsgID:              1,
		DestinationSession: 55,
		AttrHandle:         handle,
		SourceOwner:        101,
		SourceConnectionID: 202,
		SourceMessageID:    303,
		SourcePolicyEpoch:  4,
		InputKind:          ribOutInputSharesSent,
		InputRail:          wireu.PrePolicyRailAnnounce,
		InputASN4:          true,
	}

	// Warm the map, provenance slot, and sent-path-id tracker.
	r.storeSentEntries(201, fam, raw, false, tmpl, "192.0.2.10", false, false, nil, 0)

	allocs := testing.AllocsPerRun(100, func() {
		tmpl.MsgID++
		r.storeSentEntries(201, fam, raw, false, tmpl, "192.0.2.10", false, false, nil, 0)
	})
	assert.Equal(t, float64(0), allocs, "warm IPv4 CIDR storeSentEntries must allocate 0 objects")
}
