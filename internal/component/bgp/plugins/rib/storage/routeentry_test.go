package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// mustIntern stores a value in a table. The caller MUST give the reference back.
func mustIntern[K any](t *testing.T, table *attrtable.Values[K], data []byte) attrtable.ValueRef[K] {
	t.Helper()
	ref, err := table.Store(data)
	require.NoError(t, err)
	return ref
}

// TestRouteEntry_NewEmpty verifies that an empty RouteEntry names no list and no path.
func TestRouteEntry_NewEmpty(t *testing.T) {
	entry := NewRouteEntry()

	assert.True(t, entry.list.IsNone(), "an empty route must name no attribute list")
	assert.True(t, entry.path.IsNone(), "an empty route must name no AS_PATH")
}

// TestRouteEntry_HasAttribute verifies attribute presence checks.
func TestRouteEntry_HasAttribute(t *testing.T) {
	entry := NewRouteEntry()

	assert.False(t, entry.HasASPath(), "ASPath should be absent")
	assert.True(t, entry.list.IsNone(), "the attribute list should be absent")

	entry = storedRoute(t, wireOriginIGP)
	defer entry.Release()

	_, hasOrigin := entry.Attributes().Origin()
	assert.True(t, hasOrigin, "Origin should be present in the stored list")
	assert.False(t, entry.HasASPath(), "ASPath should still be absent")
}

// TestRouteEntry_Release verifies that a released route holds nothing.
func TestRouteEntry_Release(t *testing.T) {
	entry := storedRoute(t, wireOriginIGP, wireLocalPref100,
		[]byte{0x40, 2, 6, 2, 1, 0xFA, 0xDE, 0, 1})
	list, path := entry.list, entry.path

	require.False(t, list.IsNone())
	require.False(t, path.IsNone())
	before := lists.ReferencesForTest(list)

	entry.Release()

	assert.True(t, entry.list.IsNone(), "a released route must name no attribute list")
	assert.True(t, entry.path.IsNone(), "a released route must name no AS_PATH")
	assert.Equal(t, before-1, lists.ReferencesForTest(list), "the release must give the reference to the list back")
	requireNothingWaits(t)
	require.ErrorIs(t, paths.Retain(path), attrtable.ErrNotHeld, "the AS_PATH that only this route had must be freed")
}

// TestRouteEntry_AddRef verifies reference counting for sharing.
func TestRouteEntry_AddRef(t *testing.T) {
	value := []byte{2, 1, 0xFA, 0xDE, 0, 2}
	entry := storedRoute(t, []byte{0x40, 1, 1, 1}, append([]byte{0x40, 2, 6}, value...))
	before := entry.AttributeReferencesForTest()

	err := entry.AddRef()
	require.NoError(t, err)
	second := entry
	assert.Equal(t, before+1, entry.AttributeReferencesForTest())

	// Now it has to be released twice. The second owner still has the route after
	// the first one released it.
	entry.Release()
	requireNothingWaits(t)
	assert.Equal(t, before, second.AttributeReferencesForTest())
	path := second.path
	require.NoError(t, paths.Retain(path), "the AS_PATH must be stored for the second owner")
	require.NoError(t, paths.Release(path))
	assert.Equal(t, value, asPathOf(t, &second))

	second.Release()
	requireNothingWaits(t)
	require.ErrorIs(t, paths.Retain(path), attrtable.ErrNotHeld, "the last owner must free the AS_PATH")
}

// TestRouteEntry_Clone verifies entry cloning with ref increment.
func TestRouteEntry_Clone(t *testing.T) {
	entry := storedRoute(t,
		[]byte{0x40, 1, 1, 2},
		[]byte{0x80, 4, 4, 0x00, 0x00, 0x00, 0x0A},
		wireASPath65001)
	entry.AttrFingerprint = 0xDEADBEEF
	entry.AttrLen = 42
	before := entry.AttributeReferencesForTest()

	clone := entry.Clone()
	require.NotNil(t, clone, "Clone should succeed")

	assert.Equal(t, entry.list, clone.list)
	assert.Equal(t, entry.path, clone.path)
	assert.Equal(t, entry.AttrFingerprint, clone.AttrFingerprint)
	assert.Equal(t, entry.AttrLen, clone.AttrLen)
	assert.Equal(t, before+1, clone.AttributeReferencesForTest(), "a clone must hold a reference of its own")

	entry.Release()
	clone.Release()
}

// TestRouteEntry_ClonePreservesFingerprint verifies Clone copies AttrFingerprint and AttrLen.
func TestRouteEntry_ClonePreservesFingerprint(t *testing.T) {
	attrs := concat(wireOriginIGP, wireASPath65001, wireNextHop)
	entry, fp, attrLen, err := ParseRouteEntry(attrs)
	require.NoError(t, err)

	clone := entry.Clone()
	require.NotNil(t, clone)

	assert.Equal(t, fp, clone.AttrFingerprint)
	assert.Equal(t, attrLen, clone.AttrLen)
	assert.NotZero(t, clone.AttrFingerprint)
	assert.NotZero(t, clone.AttrLen)

	entry.Release()
	clone.Release()
}

// TestRouteEntry_SharedOrigin verifies that two routes with the same ORIGIN share one list.
func TestRouteEntry_SharedOrigin(t *testing.T) {
	entry1 := storedRoute(t, wireOriginIGP)
	entry2 := storedRoute(t, wireOriginIGP)

	assert.Equal(t, entry1.list, entry2.list, "identical attributes should share one list")

	entry1.Release()
	entry2.Release()
}

// TestRouteEntry_CloneReturnsNilOnError verifies Clone of a route that is stored,
// and of one whose attributes are freed.
func TestRouteEntry_CloneReturnsNilOnError(t *testing.T) {
	entry := storedRoute(t, []byte{0x40, 3, 4, 198, 18, 103, 1})

	clone := entry.Clone()
	assert.NotNil(t, clone, "Clone should succeed while the route is stored")

	stale := entry
	entry.Release()
	if clone != nil {
		clone.Release()
	}
	requireNothingWaits(t)
	assert.Nil(t, stale.Clone(), "a route whose attributes are freed has no clone")
}

// TestRouteEntry_DifferentMED verifies that a different MED makes a different list.
func TestRouteEntry_DifferentMED(t *testing.T) {
	entry1 := storedRoute(t, wireOriginIGP, wireLocalPref100, []byte{0x80, 4, 4, 0x00, 0x00, 0x00, 0x0A})
	entry2 := storedRoute(t, wireOriginIGP, wireLocalPref100, []byte{0x80, 4, 4, 0x00, 0x00, 0x00, 0x14})

	assert.NotEqual(t, entry1.list, entry2.list,
		"different MED should produce different attribute lists")

	entry1.Release()
	entry2.Release()
}

// TestRouteEntry_WireRoundTrip verifies parse → store → reconstruct preserves data.
func TestRouteEntry_WireRoundTrip(t *testing.T) {
	wireOrigin := []byte{0x40, 0x01, 0x01, 0x00}
	wireASPath := []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9}
	wireNextHop := []byte{0x40, 0x03, 0x04, 0x0A, 0x00, 0x00, 0x01}
	wireLocalPref := []byte{0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0x64}
	wireMED := []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x32}

	original := concat(wireOrigin, wireASPath, wireNextHop, wireLocalPref, wireMED)

	entry, err := ParseAttributes(original)
	require.NoError(t, err)
	defer entry.Release()

	reconstructed, err := entry.ToWireBytes()
	require.NoError(t, err)

	entry2, err := ParseAttributes(reconstructed)
	require.NoError(t, err)
	defer entry2.Release()

	got, again := entry.Attributes(), entry2.Attributes()

	origOrigin, ok := got.Origin()
	require.True(t, ok)
	reconOrigin, ok := again.Origin()
	require.True(t, ok)
	assert.Equal(t, origOrigin, reconOrigin, "ORIGIN value should match")

	assert.Equal(t, asPathOf(t, &entry), asPathOf(t, &entry2), "AS_PATH value should match")
	assert.Equal(t, valueOf(t, got.NextHop), valueOf(t, again.NextHop), "NEXT_HOP value should match")

	origLocalPref, ok := got.LocalPref()
	require.True(t, ok)
	reconLocalPref, ok := again.LocalPref()
	require.True(t, ok)
	assert.Equal(t, origLocalPref, reconLocalPref, "LOCAL_PREF value should match")

	origMED, ok := got.MED()
	require.True(t, ok)
	reconMED, ok := again.MED()
	require.True(t, ok)
	assert.Equal(t, origMED, reconMED, "MED value should match")
}
