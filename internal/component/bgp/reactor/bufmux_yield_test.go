// Design: docs/architecture/buffer-architecture.md -- bufMuxStd / bufMuxExt shared byte budget
// Related: bufmux.go -- combinedBudget sibling reclaim and bounded cap enforcement

package reactor

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

// TestBufMux_Idle64KYieldsBudgetTo4KPressure reproduces the 2026-10-21 budget
// starvation defect: an idle 64K pool holds one 8 MB block on an 8.9 MB shared
// budget, preventing the 4K pool from growing a second 512 KB block. With
// sibling reclaim, the idle 64K block yields its budget so the 4K pool grows
// without killing sessions or exceeding the shared cap.
//
// VALIDATES: AC-16 — idle 64K blocks (including the last block) release budget
// back when the 4K pool needs to grow under shared-budget pressure, and
// lendable() reflects the reclaimable headroom.
func TestBufMux_Idle64KYieldsBudgetTo4KPressure(t *testing.T) {
	const blockSize = bufMuxBlockSize // 128 buffers per block
	stdBlockBytes := int64(message.MaxMsgLen * blockSize)
	extBlockBytes := int64(message.ExtMsgLen * blockSize)
	// Budget floor matching the journaled scenario (~8.9 MB: 1 ext block + 1 std block + small headroom < 2 std blocks).
	budgetCap := extBlockBytes + stdBlockBytes + stdBlockBytes/2

	muxStd := newBufMux(message.MaxMsgLen, blockSize)
	muxExt := newBufMux(message.ExtMsgLen, blockSize)
	cb := newCombinedBudget(budgetCap)
	muxStd.setBudget(cb)
	muxExt.setBudget(cb)

	// Warm the 64K pool with 1 block, then return its buffer so the 64K block is idle.
	hExt := muxExt.Get()
	require.NotNil(t, hExt.Buf)
	require.Equal(t, 1, muxExt.blockCount())
	muxExt.Return(hExt)
	require.Equal(t, 1, muxExt.blockCount(), "idle 64K pool initially retains its single block")

	// Fill the first 4K block completely.
	stdHeld := make([]BufHandle, 0, blockSize+1)
	for range blockSize {
		h := muxStd.Get()
		require.NotNil(t, h.Buf, "first 4K block must allocate within budget")
		stdHeld = append(stdHeld, h)
	}
	require.Equal(t, 1, muxStd.blockCount())

	// Before reclaim, lendable() on the 4K pool must see the idle 64K headroom.
	require.GreaterOrEqual(t, muxStd.lendable(), blockSize,
		"4K lendable() must account for reclaimable idle 64K blocks")

	// The next 4K Get needs a second 4K block: must reclaim the idle 64K block and succeed.
	extra := muxStd.Get()
	require.NotNil(t, extra.Buf, "4K pool must grow by reclaiming the idle 64K block")
	stdHeld = append(stdHeld, extra)

	assert.Equal(t, 0, muxExt.blockCount(), "idle 64K block must have yielded back to the shared budget")
	assert.Equal(t, 2, muxStd.blockCount(), "4K pool grew to 2 blocks")
	assert.Equal(t, 2*stdBlockBytes, cb.allocatedBytes(), "shared budget reflects only the 2 live 4K blocks")
	assert.LessOrEqual(t, cb.allocatedBytes(), budgetCap, "shared memory cap must never be exceeded")

	// Clean up and prove the 64K pool can re-grow cleanly once 4K buffers return.
	for _, h := range stdHeld {
		muxStd.Return(h)
	}
	reExt := muxExt.Get()
	require.NotNil(t, reExt.Buf, "64K pool must re-grow by reclaiming idle 4K blocks once pressure subsides")
	assert.LessOrEqual(t, cb.allocatedBytes(), budgetCap)
	muxExt.Return(reExt)
}

// TestBufMux_SharedBudgetCapStillEnforcedWhenSiblingBusy verifies that sibling
// reclaim never steals a block with an outstanding buffer and never bypasses
// the bounded memory cap with an unbounded heap fallback.
//
// VALIDATES: AC-16 boundary — at exact cap with busy sibling, cap+1 fails
// cleanly (zero BufHandle), never exceeding maxBytes.
func TestBufMux_SharedBudgetCapStillEnforcedWhenSiblingBusy(t *testing.T) {
	mux4K := newBufMux(4096, 2)   // 8192 bytes per block
	mux64K := newBufMux(65535, 2) // 131070 bytes per block

	// Exact cap for 1 block of 4K + 1 block of 64K.
	capBytes := int64(4096*2 + 65535*2)
	cb := newCombinedBudget(capBytes)
	mux4K.setBudget(cb)
	mux64K.setBudget(cb)

	// Hold 1 buffer in 64K (block is NOT idle) and both buffers in 4K.
	h64 := mux64K.Get()
	require.NotNil(t, h64.Buf)
	h4a := mux4K.Get()
	h4b := mux4K.Get()
	require.NotNil(t, h4a.Buf)
	require.NotNil(t, h4b.Buf)
	require.Equal(t, capBytes, cb.allocatedBytes(), "at exact cap")

	// Cap+1 must be refused while 64K block has an active buffer.
	denied := mux4K.Get()
	assert.Nil(t, denied.Buf, "must not steal a busy 64K block or allocate past cap")
	assert.Equal(t, capBytes, cb.allocatedBytes(), "allocated bytes stay at exact cap")
	assert.Equal(t, 0, mux4K.lendable(), "lendable is 0 when cap is full and sibling is busy")

	// Returning the last 64K buffer makes the 64K block idle and signals 4K waiters.
	waitCh := mux4K.freed.wait()
	mux64K.Return(h64)
	select {
	case <-waitCh:
	case <-time.After(time.Second):
		t.Fatal("returning the last buffer of a sibling block must wake waiting 4K readers")
	}

	// Now 4K can grow into the yielded budget, still bounded by capBytes.
	grown := mux4K.Get()
	require.NotNil(t, grown.Buf, "4K must grow once sibling block becomes idle")
	assert.Equal(t, 0, mux64K.blockCount())
	assert.LessOrEqual(t, cb.allocatedBytes(), capBytes)

	// Exhaust 4K up to capBytes: must stop cleanly at cap without unbounded fallback.
	held := []BufHandle{h4a, h4b, grown}
	maxStdBlocks := int(capBytes / (4096 * 2))
	for range maxStdBlocks*2 + 4 {
		h := mux4K.Get()
		if h.Buf == nil {
			break
		}
		held = append(held, h)
	}
	assert.LessOrEqual(t, cb.allocatedBytes(), capBytes, "4K growth must stay within cap")
	assert.Nil(t, mux4K.Get().Buf, "cap+1 must still return zero BufHandle")

	for _, h := range held {
		mux4K.Return(h)
	}
}

// TestBufMux_SiblingYieldConcurrentNoDeadlock exercises concurrent 4K and 64K
// Get/Return cycles under a tight shared budget to prove AB-BA deadlock freedom
// and bounded budget invariants under -race.
func TestBufMux_SiblingYieldConcurrentNoDeadlock(t *testing.T) {
	mux4K := newBufMux(128, 4)  // 512 B/block
	mux64K := newBufMux(512, 4) // 2048 B/block
	// Cap fits either 1 ext block OR 4 std blocks, forcing constant mutual yielding.
	const capBytes = 2048
	cb := newCombinedBudget(capBytes)
	mux4K.setBudget(cb)
	mux64K.setBudget(cb)

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 200 {
				if h := mux4K.Get(); h.Buf != nil {
					mux4K.Return(h)
				}
				_ = mux4K.lendable()
			}
		}()
		go func() {
			defer wg.Done()
			for range 200 {
				if h := mux64K.Get(); h.Buf != nil {
					mux64K.Return(h)
				}
				_ = mux64K.lendable()
			}
		}()
	}
	wg.Wait()

	assert.LessOrEqual(t, cb.allocatedBytes(), int64(capBytes))
	_, used4 := mux4K.Stats()
	_, used64 := mux64K.Stats()
	assert.Zero(t, used4)
	assert.Zero(t, used64)
}
