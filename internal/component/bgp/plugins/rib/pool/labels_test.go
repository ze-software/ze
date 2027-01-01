package pool

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAppendLabelsReadsTheStackIntoTheCallersBuffer verifies AppendLabels
// yields the interned stack, top first, after what dst already holds.
//
// VALIDATES: a two-label stack comes back in order behind dst's own element,
// and ResolveLabels answers the same stack as an owned slice.
// PREVENTS: a walk that reads one label of a stack, or a reversed stack.
func TestAppendLabelsReadsTheStackIntoTheCallersBuffer(t *testing.T) {
	ref, err := InternLabels([]uint32{100, 200})
	require.NoError(t, err)
	require.False(t, ref.IsNone())
	t.Cleanup(func() { require.NoError(t, Labels.Release(ref.handle())) })

	var stack [4]uint32
	stack[0] = 7

	require.Equal(t, []uint32{7, 100, 200}, AppendLabels(stack[:1], ref))
	require.Equal(t, []uint32{100, 200}, ResolveLabels(ref))
}

// TestAppendLabelsAppendsNothingWithoutAStack verifies the answer a caller
// reads as "no label stack": dst comes back at its own length.
//
// VALIDATES: an empty stack is not stored and its reference names none, which
// appends nothing, and ResolveLabels answers nil.
// PREVENTS: a zero label invented for a route that has no label binding.
func TestAppendLabelsAppendsNothingWithoutAStack(t *testing.T) {
	var stack [4]uint32

	ref, err := InternLabels(nil)
	require.NoError(t, err)
	require.True(t, ref.IsNone())
	require.Empty(t, AppendLabels(stack[:0], ref))
	require.Nil(t, ResolveLabels(ref))
	require.Error(t, RetainLabels(ref))
}
