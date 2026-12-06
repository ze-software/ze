// Design: docs/architecture/forward-congestion-pool.md -- buffer block collapse and memory reclaim.
// Related: bufmux.go -- BufMux.Return and BufMux.collapseLocked.
package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBufMuxCollapseNilsTailSlots verifies collapseLocked clears dropped tail
// slots in m.blocks's backing array so collapsed blocks are eligible for GC.
//
// VALIDATES: Every trimmed slot in m.blocks[:cap(m.blocks)] is nil after collapse.
// PREVENTS: Slice backing-array pointer pinning that keeps collapsed 512 KB / 8 MB
// bufBlocks live on the heap forever.
func TestBufMuxCollapseNilsTailSlots(t *testing.T) {
	mux := newBufMux(64, 4)

	// Grow 3 blocks (12 handles).
	handles := make([]BufHandle, 12)
	for i := range handles {
		handles[i] = mux.Get()
		require.NotNil(t, handles[i].Buf)
	}
	require.Equal(t, 3, mux.blockCount())

	// Return block 2 and block 1, plus 3 of 4 from block 0 (75% free >= 50%).
	for i := 4; i < 12; i++ {
		mux.Return(handles[i])
	}
	for i := range 3 {
		mux.Return(handles[i])
	}
	mux.tryCollapse()
	require.Equal(t, 1, mux.blockCount())

	mux.mu.Lock()
	backing := mux.blocks[:cap(mux.blocks)]
	for i := len(mux.blocks); i < len(backing); i++ {
		assert.Nil(t, backing[i], "collapsed tail slot %d must be nil to release block for GC", i)
	}
	mux.mu.Unlock()

	mux.Return(handles[3])
}

// TestBufMuxReturnCollapsesIdleBlocks verifies that Return collapses excess
// blocks automatically when blocks drain to idle in any order, without waiting
// for another Get() probe.
//
// VALIDATES: Returning all handles in forward, reverse, or middle-last order
// collapses a multi-block BufMux down to 1 block, releases shared budget bytes,
// and nils all dropped tail slots.
// PREVENTS: Multi-megabyte burst blocks remaining allocated indefinitely after
// traffic stops and routes drain to zero.
func TestBufMuxReturnCollapsesIdleBlocks(t *testing.T) {
	orders := []struct {
		name  string
		order []int
	}{
		{name: "forward", order: []int{0, 1, 2, 3}},
		{name: "reverse", order: []int{3, 2, 1, 0}},
		{name: "middle-last", order: []int{0, 3, 2, 1}},
	}

	for _, tc := range orders {
		t.Run(tc.name, func(t *testing.T) {
			const bufSize = 64
			const blockSize = 4
			mux := newBufMux(bufSize, blockSize)
			budget := newCombinedBudget(int64(bufSize * blockSize * 8))
			mux.setBudget(budget)

			// Grow 4 blocks.
			byBlock := make([][]BufHandle, 4)
			for b := range 4 {
				byBlock[b] = make([]BufHandle, blockSize)
				for i := range blockSize {
					byBlock[b][i] = mux.Get()
					require.NotNil(t, byBlock[b][i].Buf)
				}
			}
			require.Equal(t, 4, mux.blockCount())
			require.Equal(t, int64(4*bufSize*blockSize), budget.allocatedBytes())

			// Return every handle in the test order without calling tryCollapse or Get.
			for _, b := range tc.order {
				for _, h := range byBlock[b] {
					mux.Return(h)
				}
			}

			assert.Equal(t, 1, mux.blockCount(), "idle pool must collapse to 1 block on Return")
			assert.Equal(t, int64(bufSize*blockSize), budget.allocatedBytes(),
				"shared budget must release collapsed block bytes")

			mux.mu.Lock()
			backing := mux.blocks[:cap(mux.blocks)]
			for i := len(mux.blocks); i < len(backing); i++ {
				assert.Nil(t, backing[i], "collapsed tail slot %d must be nil", i)
			}
			mux.mu.Unlock()
		})
	}
}
