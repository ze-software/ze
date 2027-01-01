//go:build debug

// Related: table_test.go -- the tables and helpers these use

package attrtable

import (
	"bytes"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/memguard"
)

// TestFreedPositionIsScrambled keeps what it read past the end of its right to
// it, as a defective reader would.
//
// VALIDATES: AC-10: in a debug build a freed cell, list and node are scrambled,
// and none of their positions is used again.
// PREVENTS: a reader that is late and reads plausible attributes of another
// route in a test, with nothing to show it.
func TestFreedPositionIsScrambled(t *testing.T) {
	tt := newTestTables()
	values := [][]byte{[]byte("192.0.2.1"), bytes.Repeat([]byte{7}, 5000)} // a cell, and an allocation of its own
	refs := storeAll(t, tt.nextHops, values)
	late := make([][]byte, len(refs))
	for n, ref := range refs {
		octets, err := tt.nextHops.Value(ref)
		require.NoError(t, err)
		late[n] = octets
	}
	list := tt.list(t, 3, "192.0.2.9", "65000:1")
	i, at := list.split()
	held := tt.lists.list(i, at)
	path := tt.storePath(t, sequence(1, 2, 3))
	i, last := path.node()
	end := tt.paths.nodes.at(i, last-1)

	releaseAll(t, tt.nextHops, refs)
	require.NoError(t, tt.lists.Release(list))
	require.NoError(t, tt.paths.Release(path))
	requireValues(t, tt.nextHops, refs, values) // they wait, and are whole
	requireNothingLeft(t, tt.group)

	for n := range late {
		require.True(t, memguard.IsPoisonedForTest(late[n]), "value %d reads %x", n, late[n])
	}
	require.True(t, memguard.IsPoisonedForTest(unsafe.Slice((*byte)(unsafe.Pointer(held)), unsafe.Sizeof(*held))))
	require.Equal(t, node{first: nodeScramble, second: nodeScramble}, *end)

	for n, ref := range storeAll(t, tt.nextHops, values) {
		require.NotEqual(t, refs[n], ref)
		require.True(t, memguard.IsPoisonedForTest(late[n]))
	}
	require.NotEqual(t, list, tt.list(t, 3, "192.0.2.9", "65000:1"))
	require.NotEqual(t, path, tt.storePath(t, sequence(1, 2, 3)))
}
