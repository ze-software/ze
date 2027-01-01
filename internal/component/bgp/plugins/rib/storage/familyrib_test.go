package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestFamilyRIB_OpaqueNonCIDR exercises the non-CIDR opaque-map backend:
// FamilyRIB accepts arbitrary NLRI wire bytes (EVPN in this test), stores
// them keyed by the full byte sequence, and survives Insert/Lookup/Remove/
// Iterate/MarkStale/PurgeStale without a netip.Prefix round-trip.
//
// VALIDATES: non-CIDR families (EVPN, flowspec, VPN, MVPN, RTC, bgp-ls)
// have functional storage in FamilyRIB.
// PREVENTS: the Phase-2 regression where any non-CIDR NLRI was silently
// dropped because NLRIToPrefix returned ok=false.
func TestFamilyRIB_OpaqueNonCIDR(t *testing.T) {
	// AFI=L2VPN, SAFI=EVPN is the canonical non-CIDR family.
	fam := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	rib := newFamilyRIB(fam, false)
	defer rib.Release()

	attrs := concat(wireOriginIGP, wireASPath65001, wireNextHop)
	// Two distinct EVPN NLRIs. Bytes are arbitrary; the test doesn't care
	// about EVPN route-type semantics, only that different byte sequences
	// become different keys.
	nlri1 := []byte{0x02, 0x19, 0x01, 0x02, 0x03}
	nlri2 := []byte{0x02, 0x19, 0x01, 0x02, 0x04}

	rib.Insert(attrs, nlri1)
	rib.Insert(attrs, nlri2)
	assert.Equal(t, 2, rib.Len(), "two distinct opaque NLRIs stored")

	_, ok := rib.lookupEntry(nlri1)
	assert.True(t, ok)
	_, ok = rib.lookupEntry(nlri2)
	assert.True(t, ok)

	// Iterate yields both entries.
	seen := map[string]bool{}
	rib.IterateEntry(func(n []byte, _ RouteEntry) bool {
		seen[string(n)] = true
		return true
	})
	assert.Len(t, seen, 2, "Iterate must yield every opaque entry")

	// MarkStale + StaleCount + PurgeStale.
	rib.MarkStale(2)
	assert.Equal(t, 2, rib.StaleCount())
	assert.Equal(t, 2, rib.PurgeStale(), "both entries are stale")
	assert.Equal(t, 0, rib.Len())

	// Remove reports absence correctly.
	assert.False(t, rib.Remove(nlri1))
}

// TestFamilyRIB_OpaqueImplicitWithdraw verifies the same-attrs short-circuit
// and implicit withdraw on the opaque backend.
//
// VALIDATES: re-insert with identical attrs keeps the stored references and
// clears the stale flag; different attrs release the old entry.
func TestFamilyRIB_OpaqueImplicitWithdraw(t *testing.T) {
	fam := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	rib := newFamilyRIB(fam, false)
	defer rib.Release()

	attrs1 := concat(wireOriginIGP, wireASPath65001, wireNextHop)
	nlri := []byte{0x02, 0x19, 0x01, 0x02, 0x03}

	rib.Insert(attrs1, nlri)
	entry1, _ := rib.lookupEntry(nlri)
	held := entry1.AttributeReferencesForTest()

	// Mark stale, then re-insert with identical attrs -- stale flag clears,
	// references stay the same.
	rib.MarkStale(1)
	rib.Insert(attrs1, nlri)
	entry2, ok := rib.lookupEntry(nlri)
	require.True(t, ok)
	assert.Equal(t, StaleLevelFresh, entry2.StaleLevel, "stale flag cleared on re-insert")
	assert.Equal(t, entry1.list, entry2.list, "attribute list kept on identical attrs")
	assert.Equal(t, entry1.path, entry2.path, "AS_PATH kept on identical attrs")
	assert.Equal(t, held, entry2.AttributeReferencesForTest(), "no reference added on identical attrs")
	assert.Equal(t, 1, rib.Len())
}

// TestFamilyRIB_PerAttrDedup verifies per-attribute deduplication.
//
// VALIDATES: Routes that differ in MED alone share the value of each other attribute.
// PREVENTS: Full blob duplication when only one attribute differs.
func TestFamilyRIB_PerAttrDedup(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	// Two routes with the same attributes but a different MED.
	attrs1 := concat(wireOriginIGP, wireNextHop, wireLocalPref100, wireMED100, wireCommunity)
	wireMED20 := []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x14}
	attrs2 := concat(wireOriginIGP, wireNextHop, wireLocalPref100, wireMED20, wireCommunity)

	nlri1 := []byte{24, 10, 0, 0} // 10.0.0.0/24
	nlri2 := []byte{24, 10, 0, 1} // 10.0.1.0/24

	rib.Insert(attrs1, nlri1)
	rib.Insert(attrs2, nlri2)

	// Lookup both routes.
	entry1, ok := rib.lookupEntry(nlri1)
	require.True(t, ok, "route 1 should exist")

	entry2, ok := rib.lookupEntry(nlri2)
	require.True(t, ok, "route 2 should exist")
	list1, list2 := listOf(t, &entry1), listOf(t, &entry2)

	// Each value that a table holds is stored once.
	require.False(t, list1.nextHop.IsNone())
	assert.Equal(t, list1.nextHop, list2.nextHop, "NEXT_HOP should be stored once")
	require.False(t, list1.communities.IsNone())
	assert.Equal(t, list1.communities, list2.communities, "COMMUNITIES should be stored once")

	// The lists differ in the MED and in nothing else, ORIGIN and LOCAL_PREF included.
	assert.NotEqual(t, entry1.list, entry2.list, "the lists should be different")
	assert.Equal(t, uint32(100), list1.med)
	assert.Equal(t, uint32(20), list2.med)
	list2.med = list1.med
	assert.Equal(t, list1, list2, "ORIGIN and LOCAL_PREF should be equal")
}

// TestFamilyRIB_Insert verifies basic insert with per-attr storage.
//
// VALIDATES: Insert parses attributes and stores RouteEntry.
// PREVENTS: Insert failing or not using the attribute tables.
func TestFamilyRIB_Insert(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	attrs := concat(wireOriginIGP, wireASPath65001, wireNextHop)
	nlriBytes := []byte{24, 192, 168, 1} // 192.168.1.0/24

	rib.Insert(attrs, nlriBytes)

	assert.Equal(t, 1, rib.Len(), "should have 1 route")

	entry, ok := rib.lookupEntry(nlriBytes)
	require.True(t, ok)
	_, hasOrigin := entry.Attributes().Origin()
	assert.True(t, hasOrigin)
	assert.True(t, entry.HasASPath())
	assert.True(t, entry.Attributes().HasNextHop())
}

// TestFamilyRIB_InsertRejectsMalformedAttributes verifies malformed attributes are not installed.
//
// VALIDATES: Insert drops updates whose path attribute list cannot be parsed completely.
// PREVENTS: Remote malformed UPDATE bytes from creating routes with missing attributes.
func TestFamilyRIB_InsertRejectsMalformedAttributes(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	attrs := []byte{0x40, 0x01, 0x64, 0x00, 0x00} // ORIGIN length says 100, only 2 bytes present.
	nlriBytes := []byte{24, 192, 168, 1}

	rib.Insert(attrs, nlriBytes)

	assert.Equal(t, 0, rib.Len())
	_, ok := rib.lookupEntry(nlriBytes)
	assert.False(t, ok)
}

// TestFamilyRIB_ImplicitWithdraw verifies implicit withdraw behavior.
//
// VALIDATES: Same NLRI with new attrs releases old entry.
// PREVENTS: Memory leak from unreleased old RouteEntry.
func TestFamilyRIB_ImplicitWithdraw(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	nlriBytes := []byte{24, 10, 0, 0} // 10.0.0.0/24

	// First insert with a MED and a next hop that no other test uses.
	nextHop := []byte{0x40, 3, 4, 198, 18, 104, 1}
	attrs1 := concat(wireOriginIGP, nextHop, []byte{0x80, 4, 4, 0xFA, 0xCE, 0, 1})
	rib.Insert(attrs1, nlriBytes)

	entry1, ok := rib.lookupEntry(nlriBytes)
	require.True(t, ok)
	// Save the list before implicit withdraw releases the entry.
	list1 := listOf(t, &entry1)
	require.Equal(t, uint32(1), entry1.AttributeReferencesForTest())

	// Second insert with another MED (implicit withdraw).
	attrs2 := concat(wireOriginIGP, nextHop, []byte{0x80, 4, 4, 0xFA, 0xCE, 0, 2})
	rib.Insert(attrs2, nlriBytes)

	entry2, ok := rib.lookupEntry(nlriBytes)
	require.True(t, ok)
	list2 := listOf(t, &entry2)

	// The next hop is stored once (same value stored twice).
	assert.Equal(t, list1.nextHop, list2.nextHop,
		"NEXT_HOP should be stored once after implicit withdraw")
	assert.Equal(t, list1.origin, list2.origin)

	// MED should be different (different values).
	assert.NotEqual(t, list1.med, list2.med,
		"MED should be different after implicit withdraw")
	assert.Zero(t, entry1.AttributeReferencesForTest(), "the replaced route should give its attribute list back")

	// Still only 1 route.
	assert.Equal(t, 1, rib.Len())
}

// TestFamilyRIB_Remove verifies route removal.
//
// VALIDATES: Remove releases what the RouteEntry holds.
// PREVENTS: Memory leak from unreleased references on remove.
func TestFamilyRIB_Remove(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	attrs := concat(wireOriginIGP, wireLocalPref100)
	nlriBytes := []byte{24, 10, 0, 0}

	rib.Insert(attrs, nlriBytes)
	assert.Equal(t, 1, rib.Len())
	entry, ok := rib.lookupEntry(nlriBytes)
	require.True(t, ok)
	held := entry.AttributeReferencesForTest()

	removed := rib.Remove(nlriBytes)
	assert.True(t, removed)
	assert.Equal(t, 0, rib.Len())
	assert.Equal(t, held-1, entry.AttributeReferencesForTest(), "the removed route should give its attribute list back")

	_, ok = rib.lookupEntry(nlriBytes)
	assert.False(t, ok, "route should not exist after remove")
}

// TestFamilyRIB_IterateEntry verifies iteration over entries.
//
// VALIDATES: IterateEntry visits all routes with their RouteEntry.
// PREVENTS: Missing routes during iteration.
func TestFamilyRIB_IterateEntry(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	attrs := concat(wireOriginIGP, wireLocalPref100)
	nlri1 := []byte{24, 10, 0, 0}
	nlri2 := []byte{24, 10, 0, 1}

	rib.Insert(attrs, nlri1)
	rib.Insert(attrs, nlri2)

	var count int
	rib.IterateEntry(func(nlriBytes []byte, entry RouteEntry) bool {
		count++
		_, hasOrigin := entry.Attributes().Origin()
		_, hasLocalPref := entry.Attributes().LocalPref()
		assert.True(t, hasOrigin)
		assert.True(t, hasLocalPref)
		return true
	})

	assert.Equal(t, 2, count, "should iterate 2 routes")
}

// TestFamilyRIB_NoOpUpdate verifies same attrs don't create duplicates.
//
// VALIDATES: Same NLRI+attrs = no-op (no extra references).
// PREVENTS: Reference leaks from redundant updates.
func TestFamilyRIB_NoOpUpdate(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	attrs := concat(wireOriginIGP, wireLocalPref100)
	nlriBytes := []byte{24, 10, 0, 0}

	// Insert twice with same data.
	rib.Insert(attrs, nlriBytes)
	entry1, _ := rib.lookupEntry(nlriBytes)
	held := entry1.AttributeReferencesForTest()

	rib.Insert(attrs, nlriBytes)
	entry2, _ := rib.lookupEntry(nlriBytes)

	// Should be same entry, with no reference more.
	assert.Equal(t, entry1.list, entry2.list)
	assert.Equal(t, held, entry2.AttributeReferencesForTest())
	assert.Equal(t, 1, rib.Len())
}

// TestFamilyRIB_ToWireBytes verifies wire reconstruction.
//
// VALIDATES: RouteEntry can be reconstructed to valid wire format.
// PREVENTS: Data loss during storage/reconstruction cycle.
func TestFamilyRIB_ToWireBytes(t *testing.T) {
	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	// Insert with known attributes.
	attrs := concat(wireOriginIGP, wireLocalPref100, wireMED100)
	nlriBytes := []byte{24, 10, 0, 0}

	rib.Insert(attrs, nlriBytes)

	entry, ok := rib.lookupEntry(nlriBytes)
	require.True(t, ok)

	// Reconstruct wire bytes.
	reconstructed, err := entry.ToWireBytes()
	require.NoError(t, err)

	// Should contain ORIGIN, LOCAL_PREF, MED.
	// Parse reconstructed to verify.
	entry2, err := ParseAttributes(reconstructed)
	require.NoError(t, err)
	defer entry2.Release()

	// Verify values match by comparing the stored values.
	origin1, ok1 := entry.Attributes().Origin()
	origin2, ok2 := entry2.Attributes().Origin()
	assert.True(t, ok1 && ok2, "ORIGIN should be in both")
	assert.Equal(t, origin1, origin2, "ORIGIN should match")

	localPref1, ok1 := entry.Attributes().LocalPref()
	localPref2, ok2 := entry2.Attributes().LocalPref()
	assert.True(t, ok1 && ok2, "LOCAL_PREF should be in both")
	assert.Equal(t, localPref1, localPref2, "LOCAL_PREF should match")

	med1, ok1 := entry.Attributes().MED()
	med2, ok2 := entry2.Attributes().MED()
	assert.True(t, ok1 && ok2, "MED should be in both")
	assert.Equal(t, med1, med2, "MED should match")
}

// TestFamilyRIB_InsertEntry_CIDR verifies that InsertEntry produces the same
// RIB state as Insert for CIDR families.
func TestFamilyRIB_InsertEntry_CIDR(t *testing.T) {
	attrs := concat(wireOriginIGP, wireASPath65001, wireNextHop, wireLocalPref100)
	nlri1 := []byte{24, 10, 0, 0}
	nlri2 := []byte{24, 10, 0, 1}
	nlri3 := []byte{24, 10, 0, 2}

	// Insert via old path.
	ribOld := newFamilyRIB(family.IPv4Unicast, false)
	defer ribOld.Release()
	ribOld.Insert(attrs, nlri1)
	ribOld.Insert(attrs, nlri2)
	ribOld.Insert(attrs, nlri3)

	// Insert via new parse-once path.
	ribNew := newFamilyRIB(family.IPv4Unicast, false)
	defer ribNew.Release()
	entry, fp, attrLen, err := ParseRouteEntry(attrs)
	require.NoError(t, err)
	require.NoError(t, ribNew.InsertEntry(nlri1, entry, fp, attrLen))
	require.NoError(t, ribNew.InsertEntry(nlri2, entry, fp, attrLen))
	require.NoError(t, ribNew.InsertEntry(nlri3, entry, fp, attrLen))
	entry.Release()

	assert.Equal(t, ribOld.Len(), ribNew.Len())

	// Both RIBs should have identical entries.
	ribOld.IterateEntry(func(nlri []byte, oldE RouteEntry) bool {
		newE, ok := ribNew.lookupEntry(nlri)
		require.True(t, ok, "NLRI %x missing from InsertEntry RIB", nlri)
		assert.True(t, entriesEqual(oldE, newE), "entries should have the same references for NLRI %x", nlri)
		assert.Equal(t, oldE.AttrFingerprint, newE.AttrFingerprint)
		assert.Equal(t, oldE.AttrLen, newE.AttrLen)
		return true
	})
}

// TestFamilyRIB_InsertEntry_NoOpFingerprint verifies that re-inserting the
// same attributes via InsertEntry hits the fingerprint short-circuit.
func TestFamilyRIB_InsertEntry_NoOpFingerprint(t *testing.T) {
	attrs := concat(wireOriginIGP, wireASPath65001, wireNextHop)
	nlri := []byte{24, 10, 0, 0}

	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	// First insert.
	entry1, fp1, al1, err := ParseRouteEntry(attrs)
	require.NoError(t, err)
	require.NoError(t, rib.InsertEntry(nlri, entry1, fp1, al1))
	entry1.Release()

	e1, ok := rib.lookupEntry(nlri)
	require.True(t, ok)
	held := e1.AttributeReferencesForTest()

	// Second insert with same attrs should be a no-op.
	entry2, fp2, al2, err := ParseRouteEntry(attrs)
	require.NoError(t, err)
	require.NoError(t, rib.InsertEntry(nlri, entry2, fp2, al2))
	entry2.Release()

	e2, ok := rib.lookupEntry(nlri)
	require.True(t, ok)
	assert.Equal(t, e1.list, e2.list, "no-op insert should preserve original entry")
	assert.Equal(t, held, e2.AttributeReferencesForTest(), "no-op insert should keep no reference")
}

// TestFamilyRIB_InsertEntry_Replace verifies that InsertEntry with different
// attributes replaces the existing entry.
func TestFamilyRIB_InsertEntry_Replace(t *testing.T) {
	attrsA := concat(wireOriginIGP, wireASPath65001, wireNextHop, wireLocalPref100)
	attrsB := concat(wireOriginIGP, wireASPath65001, wireNextHop, wireMED100)
	nlri := []byte{24, 10, 0, 0}

	rib := newFamilyRIB(family.IPv4Unicast, false)
	defer rib.Release()

	entryA, fpA, alA, err := ParseRouteEntry(attrsA)
	require.NoError(t, err)
	require.NoError(t, rib.InsertEntry(nlri, entryA, fpA, alA))
	entryA.Release()

	e1, _ := rib.lookupEntry(nlri)
	listA := e1.list

	entryB, fpB, alB, err := ParseRouteEntry(attrsB)
	require.NoError(t, err)
	require.NoError(t, rib.InsertEntry(nlri, entryB, fpB, alB))
	entryB.Release()

	e2, ok := rib.lookupEntry(nlri)
	require.True(t, ok)
	assert.NotEqual(t, listA, e2.list, "different attrs should replace entry")
}

// TestFamilyRIB_InsertEntry_Opaque verifies InsertEntry works for non-CIDR families.
func TestFamilyRIB_InsertEntry_Opaque(t *testing.T) {
	fam := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}
	rib := newFamilyRIB(fam, false)
	defer rib.Release()

	attrs := concat(wireOriginIGP, wireASPath65001, wireNextHop)
	nlri1 := []byte{0x02, 0x19, 0x01, 0x02, 0x03}
	nlri2 := []byte{0x02, 0x19, 0x01, 0x02, 0x04}

	entry, fp, attrLen, err := ParseRouteEntry(attrs)
	require.NoError(t, err)
	require.NoError(t, rib.InsertEntry(nlri1, entry, fp, attrLen))
	require.NoError(t, rib.InsertEntry(nlri2, entry, fp, attrLen))
	entry.Release()

	assert.Equal(t, 2, rib.Len())
	_, ok := rib.lookupEntry(nlri1)
	assert.True(t, ok)
	_, ok = rib.lookupEntry(nlri2)
	assert.True(t, ok)
}
