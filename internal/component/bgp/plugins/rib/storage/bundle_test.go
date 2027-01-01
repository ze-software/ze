// Design: docs/architecture/pool-architecture.md — Design decisions: routes share a list of their attributes other than the path
// Related: bundle.go — attributeList, giveBackList and retainList

package storage

import (
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/memguard"
)

func TestBundleSizeCompact(t *testing.T) {
	assert.Equal(t, uintptr(44), unsafe.Sizeof(attributeList{}),
		"the list must be exactly 44 bytes (7 references and 3 numbers of 4 octets, ORIGIN and the presence bits, padded)")
}

// TestBundlePoolInternDedup stores one attribute set twice.
func TestBundlePoolInternDedup(t *testing.T) {
	nextHop := []byte{0x40, 3, 4, 198, 18, 101, 1}
	before := lists.Figures().Live

	first := storedRoute(t, wireOriginIGP, nextHop)
	require.False(t, first.list.IsNone())
	assert.Equal(t, before+1, lists.Figures().Live, "one unique list")
	assert.Equal(t, uint32(1), lists.ReferencesForTest(first.list))

	second := storedRoute(t, wireOriginIGP, nextHop)
	assert.Equal(t, first.list, second.list, "identical lists must have the same reference")
	assert.Equal(t, before+1, lists.Figures().Live, "still one unique list")
	assert.Equal(t, uint32(2), lists.ReferencesForTest(first.list), "a stored list that is stored again gets one more reference")

	first.Release()
	second.Release()
}

// TestBundlePoolReleaseCascade frees a list, and expects the values that only it
// held to be freed too.
func TestBundlePoolReleaseCascade(t *testing.T) {
	before := lists.Figures().Live

	// Unique data unlikely to be stored by any other test.
	entry := storedRoute(t,
		[]byte{0x40, 3, 4, 0xCA, 0xFE, 0xBA, 0xBE},
		[]byte{0xC0, 8, 4, 0xFE, 0xED, 0xFA, 0xCE})
	list, ref := listOf(t, &entry), entry.list
	require.Equal(t, uint32(1), lists.ReferencesForTest(ref))

	entry.Release()
	assert.Equal(t, uint32(0), lists.ReferencesForTest(ref), "the list must have no reference")
	assert.Equal(t, before, lists.Figures().Live, "the list must not be in use")

	requireNothingWaits(t)
	require.ErrorIs(t, lists.Retain(ref), attrtable.ErrNotHeld, "the list must be freed")
	requireValueFreed(t, pool.NextHop, list.nextHop, "the NEXT_HOP must be released with its list")
	requireValueFreed(t, pool.Communities, list.communities, "the COMMUNITIES must be released with their list")
}

// TestBundlePoolAddRef gives one of two references back.
func TestBundlePoolAddRef(t *testing.T) {
	before := lists.Figures().Live
	octets := []byte{198, 18, 102, 1}
	nextHop := mustIntern(t, pool.NextHop, octets)
	ref, err := lists.Store(attributeList{nextHop: nextHop})
	require.NoError(t, err)
	assert.Equal(t, uint32(1), lists.ReferencesForTest(ref))

	require.NoError(t, lists.Retain(ref))
	assert.Equal(t, uint32(2), lists.ReferencesForTest(ref))

	require.NoError(t, lists.Release(ref))
	requireNothingWaits(t)
	assert.Equal(t, uint32(1), lists.ReferencesForTest(ref), "one release, still in use")
	assert.Equal(t, before+1, lists.Figures().Live)

	// One more reference is refused for a value that is freed.
	require.NoError(t, pool.NextHop.Retain(nextHop), "a value must be stored for as long as a list in use holds it")
	data, err := pool.NextHop.Value(nextHop)
	require.NoError(t, err)
	assert.Equal(t, octets, data)
	require.NoError(t, pool.NextHop.Release(nextHop))

	require.NoError(t, lists.Release(ref))
	requireNothingWaits(t)
	assert.Equal(t, uint32(0), lists.ReferencesForTest(ref))
	assert.Equal(t, before, lists.Figures().Live)
	requireValueFreed(t, pool.NextHop, nextHop, "the value must go with the last reference to its list")
}

// TestBundlePoolGet reads a list back: what the route carries, and nothing else.
func TestBundlePoolGet(t *testing.T) {
	entry := storedRoute(t,
		[]byte{0x40, 1, 1, 2},
		[]byte{0x80, 4, 4, 0x00, 0x00, 0x00, 0x32})
	defer entry.Release()

	got, err := lists.List(entry.list)
	require.NoError(t, err)
	assert.Equal(t, uint8(2), got.origin)
	assert.Equal(t, uint32(50), got.med)
	assert.True(t, got.nextHop.IsNone())
	assert.False(t, got.carries(carriesLocalPref))
	assert.Equal(t, attributeList{origin: 2, med: 50, present: carriesOrigin | carriesMED}, got)
}

// TestBundlePoolSlotReuse stores and releases lists that differ, one at a time,
// and expects the table to take no more memory for them. A release does not free
// at once, so the next list is not owed the same position.
func TestBundlePoolSlotReuse(t *testing.T) {
	requireNothingWaits(t)
	before := lists.Figures()
	// Each section of the table gets about 768 of them, and a chunk holds 256.
	for i := range uint32(3 * 16 * 256) {
		entry := storedRoute(t, []byte{0x80, 4, 4, 0xFA, byte(i >> 16), byte(i >> 8), byte(i)})
		entry.Release()
	}
	after := lists.Figures()
	assert.Equal(t, before.Live, after.Live)
	if !memguard.Enabled { // a debug build uses no freed position again
		assert.LessOrEqual(t, after.Waiting, 16*16, "at most 16 released lists may wait in each section")
		assert.LessOrEqual(t, after.Waiting+after.Free, before.Free+16*256, "a freed position must be used again")
	}
	requireNothingWaits(t)
	assert.Zero(t, lists.Figures().Waiting)
}

// TestBundlePoolHandleEncoding stores the empty list. A reference to it is not
// the one that names no list.
func TestBundlePoolHandleEncoding(t *testing.T) {
	ref, err := lists.Store(attributeList{})
	require.NoError(t, err)

	assert.Equal(t, "attribute-list", lists.Name())
	assert.False(t, ref.IsNone())
	got, err := lists.List(ref)
	require.NoError(t, err)
	assert.Equal(t, attributeList{}, got)

	require.NoError(t, lists.Release(ref))
}

func TestBundleNewBundleAllInvalid(t *testing.T) {
	entry := NewRouteEntry()
	a := entry.Attributes()
	_, hasOrigin := a.Origin()
	assert.False(t, hasOrigin)
	assert.False(t, a.HasNextHop())
	_, hasLocalPref := a.LocalPref()
	assert.False(t, hasLocalPref)
	_, hasMED := a.MED()
	assert.False(t, hasMED)
	assert.False(t, a.stored.carries(carriesAtomicAggregate))
	assert.True(t, a.stored.aggregator.IsNone())
	assert.False(t, a.HasCommunities())
	assert.False(t, a.HasLargeCommunities())
	assert.False(t, a.HasExtCommunities())
	assert.False(t, a.HasClusterList())
	assert.False(t, a.HasOriginatorID())
	assert.False(t, a.HasOtherAttrs())
}
