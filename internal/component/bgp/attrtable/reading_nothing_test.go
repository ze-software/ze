// Design: docs/architecture/pool-architecture.md -- How a table works: what a read of a reference answers
// Related: delayed_test.go -- the same references, released

package attrtable

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReadOfNothingIsRefused reads references that the tables never gave out.
//
// VALIDATES: the contract of ErrNotHeld: a read of a value or a list answers it for
// the zero reference, for a position in a chunk that does not exist, and for a class
// that does not exist, and gives nothing beside it.
// PREVENTS: a crash of the daemon, or the attributes of some route, for a reference
// that a defect in Ze made.
func TestReadOfNothingIsRefused(t *testing.T) {
	tt := newTestTables()
	value, err := tt.nextHops.Store([]byte("hop"))
	require.NoError(t, err)
	section, cell := value.split()
	list := tt.list(t, 1, "hop", "communities")

	for name, ref := range map[string]ValueRef[nextHopTable]{
		"no value":                  {},
		"value in a missing chunk":  newValueRef[nextHopTable](section, cell+100000),
		"value of a missing class":  newValueRef[nextHopTable](section, 15<<valuePositionBits),
		"value in an empty section": newValueRef[nextHopTable]((section+1)%sectionCount, 1<<valuePositionBits-1),
	} {
		got, err := tt.nextHops.Value(ref)
		require.ErrorIs(t, err, ErrNotHeld, name)
		require.Empty(t, got, name)
	}
	for name, ref := range map[string]ListRef[testList]{
		"no list":                 {},
		"list in a missing chunk": {bits: list.bits + 100000},
	} {
		got, err := tt.lists.List(ref)
		require.ErrorIs(t, err, ErrNotHeld, name)
		require.Zero(t, got, name)
	}

	require.NoError(t, tt.nextHops.Release(value))
	require.NoError(t, tt.lists.Release(list))
	requireNothingLeft(t, tt.group)
}

// TestNilIsTheEmptyValue stores nil beside an empty slice.
//
// VALIDATES: both are one value of no octets, which reads back empty and is not the
// reference that names nothing.
// PREVENTS: an attribute of no octets, such as an empty AS_PATH, that is stored twice
// or reads as one that is missing.
func TestNilIsTheEmptyValue(t *testing.T) {
	tt := newTestTables()
	fromNil, err := tt.nextHops.Store(nil)
	require.NoError(t, err)
	fromEmpty, err := tt.nextHops.Store([]byte{})
	require.NoError(t, err)
	require.Equal(t, fromNil, fromEmpty)
	require.False(t, fromNil.IsNone())
	got, err := tt.nextHops.Value(fromNil)
	require.NoError(t, err)
	require.Empty(t, got)
	require.NoError(t, tt.nextHops.Release(fromNil))
	require.NoError(t, tt.nextHops.Release(fromEmpty))
	requireNothingLeft(t, tt.group)
}
