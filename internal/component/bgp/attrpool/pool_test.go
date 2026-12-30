package attrpool

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Test helpers for cleaner error handling

func mustGet(t *testing.T, p *Pool, h Handle) []byte {
	t.Helper()
	data, err := p.Get(h)
	require.NoError(t, err)
	return data
}

func mustLength(t *testing.T, p *Pool, h Handle) int {
	t.Helper()
	length, err := p.Length(h)
	require.NoError(t, err)
	return length
}

func mustRelease(t *testing.T, p *Pool, h Handle) {
	t.Helper()
	err := p.Release(h)
	require.NoError(t, err)
}

func mustIntern(t *testing.T, p *Pool, data []byte) Handle {
	t.Helper()
	h, err := p.Intern(data)
	require.NoError(t, err)
	return h
}

func mustNewWithIdx(t *testing.T, idx uint8, cap int) *Pool {
	t.Helper()
	p, err := NewWithIdx(idx, cap)
	require.NoError(t, err)
	return p
}

// TestInternDeduplication verifies that interning identical data returns
// the same handle and increments reference count.
//
// VALIDATES: Memory efficiency through deduplication.
//
// PREVENTS: Memory bloat - without deduplication, 1M routes sharing the
// same AS_PATH would store 1M copies instead of 1 with refCount=1M.
func TestInternDeduplication(t *testing.T) {
	p := New(1024)

	h1 := mustIntern(t, p, []byte("hello"))
	h2 := mustIntern(t, p, []byte("hello"))

	require.Equal(t, h1, h2, "identical data must return same handle")
	require.True(t, h1.IsValid(), "handle must be valid")
}

// TestInternUnique verifies that different data gets different handles.
//
// VALIDATES: Correct storage of distinct entries.
//
// PREVENTS: Data corruption where different data incorrectly shares
// the same handle, returning wrong data on Get().
func TestInternUnique(t *testing.T) {
	p := New(1024)

	h1 := mustIntern(t, p, []byte("hello"))
	h2 := mustIntern(t, p, []byte("world"))

	require.NotEqual(t, h1, h2, "different data must return different handles")
}

// TestGetReturnsCorrectData verifies Get() returns the interned data.
//
// VALIDATES: Data integrity through intern/get cycle.
//
// PREVENTS: Data corruption or loss during storage.
func TestGetReturnsCorrectData(t *testing.T) {
	p := New(1024)
	data := []byte("test data 12345")

	h := mustIntern(t, p, data)
	got := mustGet(t, p, h)

	require.Equal(t, data, got, "Get must return original data")
}

// TestGetMultipleEntries verifies multiple entries can be retrieved correctly.
//
// VALIDATES: Multiple entries stored independently.
//
// PREVENTS: Entries overwriting each other in storage.
func TestGetMultipleEntries(t *testing.T) {
	p := New(1024)

	h1 := mustIntern(t, p, []byte("first"))
	h2 := mustIntern(t, p, []byte("second"))
	h3 := mustIntern(t, p, []byte("third"))

	require.Equal(t, []byte("first"), mustGet(t, p, h1))
	require.Equal(t, []byte("second"), mustGet(t, p, h2))
	require.Equal(t, []byte("third"), mustGet(t, p, h3))
}

// TestReleaseDecrementsRefCount verifies Release() decrements reference count.
//
// VALIDATES: Reference counting correctness.
//
// PREVENTS: Memory leaks from entries never being freed, or
// use-after-free from premature deletion.
func TestReleaseDecrementsRefCount(t *testing.T) {
	p := New(1024)

	// Intern twice (refCount = 2)
	h := mustIntern(t, p, []byte("data"))
	mustIntern(t, p, []byte("data"))

	// Release once (refCount = 1)
	mustRelease(t, p, h)

	// Data should still be accessible
	got := mustGet(t, p, h)
	require.Equal(t, []byte("data"), got, "data must survive partial release")
}

// TestReleaseToZeroMarksDead verifies that releasing to refCount=0 marks dead.
//
// VALIDATES: Entry lifecycle management.
//
// PREVENTS: Dead entries remaining live (memory leak) or live entries
// being marked dead (use-after-free).
func TestReleaseToZeroMarksDead(t *testing.T) {
	p := New(1024)

	h := mustIntern(t, p, []byte("data"))
	mustRelease(t, p, h)

	// After release to zero, entry should be dead
	// New intern of same data should get new handle (or reuse slot)
	h2 := mustIntern(t, p, []byte("data"))
	// Either same slot reused or new slot - both are valid
	require.True(t, h2.IsValid())

	// New handle should still work
	require.Equal(t, []byte("data"), mustGet(t, p, h2))
}

// TestDoubleReleaseError verifies that double-release returns error.
//
// VALIDATES: Double-release is detected and rejected.
//
// PREVENTS: freeSlots corruption from adding same slot twice,
// which would cause data corruption on subsequent Intern calls.
func TestDoubleReleaseError(t *testing.T) {
	p := New(1024)

	h := mustIntern(t, p, []byte("data"))

	// First release should succeed
	err := p.Release(h)
	require.NoError(t, err, "first release should succeed")

	// Second release should return ErrSlotDead
	err = p.Release(h)
	require.ErrorIs(t, err, ErrSlotDead, "double release must return ErrSlotDead")

	// Get on dead slot should also fail
	_, err = p.Get(h)
	require.ErrorIs(t, err, ErrSlotDead, "Get on released handle must return ErrSlotDead")
}

// TestInternDataTooLargeError verifies Intern returns error for large data.
//
// VALIDATES: Intern returns error on large data.
//
// PREVENTS: Panic in error-returning function (API inconsistency).
func TestInternDataTooLargeError(t *testing.T) {
	p := New(1024)

	// Data exceeding MaxDataLength should return error, not panic
	tooLarge := make([]byte, MaxDataLength+1)
	h, err := p.Intern(tooLarge)
	require.ErrorIs(t, err, ErrDataTooLarge)
	require.Equal(t, InvalidHandle, h)

	// Max length should still work
	maxData := make([]byte, MaxDataLength)
	h, err = p.Intern(maxData)
	require.NoError(t, err)
	require.True(t, h.IsValid())
}

// TestInternEmpty verifies empty byte slice handling.
//
// VALIDATES: Edge case - empty data is valid input.
//
// PREVENTS: Panic or corruption on empty input.
func TestInternEmpty(t *testing.T) {
	p := New(1024)

	h := mustIntern(t, p, []byte{})
	require.True(t, h.IsValid())

	got := mustGet(t, p, h)
	require.Equal(t, []byte{}, got)
}

// TestInternNil verifies nil byte slice handling.
//
// VALIDATES: Edge case - nil data treated as empty.
//
// PREVENTS: Panic on nil input.
func TestInternNil(t *testing.T) {
	p := New(1024)

	h := mustIntern(t, p, nil)
	require.True(t, h.IsValid())

	got := mustGet(t, p, h)
	require.Equal(t, []byte{}, got)
}

// TestUnusedShardStorage validates that the first intern allocates only the
// shard it uses, and compaction leaves the other shards dormant.
func TestUnusedShardStorage(t *testing.T) {
	const shardCapacity = 1024
	p := New(shardCapacity * numShards)

	p.Compact()
	p.StartCompaction()
	require.Equal(t, PoolCompacting, p.State())
	require.Zero(t, p.Metrics().BufferCap)
	require.True(t, p.MigrateBatch(1))
	require.Equal(t, PoolNormal, p.State())
	require.Zero(t, p.Metrics().BufferCap)

	data := []byte("first attribute")
	h := mustIntern(t, p, data)
	require.Equal(t, int64(shardCapacity), p.Metrics().BufferCap)

	p.StartCompaction()
	require.True(t, p.MigrateBatch(1))
	require.Equal(t, data, mustGet(t, p, h))
	for i := range p.shards {
		if uint32(i) == h.shardID() {
			continue
		}
		s := &p.shards[i]
		require.Nil(t, s.index, "unused shard %d allocated a deduplication index", i)
		require.Nil(t, s.slots, "unused shard %d allocated a slot table", i)
		require.Nil(t, s.buffers[0].data, "unused shard %d allocated its first buffer", i)
		require.Nil(t, s.buffers[1].data, "unused shard %d allocated its second buffer", i)
	}
}

// TestConcurrentIntern verifies thread-safety of concurrent Intern calls.
//
// VALIDATES: Thread-safety under concurrent access.
//
// PREVENTS: Data races, corruption, panics under load from multiple
// BGP peers interning routes simultaneously.
func TestConcurrentIntern(t *testing.T) {
	p := New(1024 * 1024)
	var wg sync.WaitGroup

	for i := range 100 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 1000 {
				data := fmt.Appendf(nil, "data-%d-%d", id, j)
				h := mustIntern(t, p, data)
				got := mustGet(t, p, h)
				assert.Equal(t, data, got)
			}
		}(i)
	}

	wg.Wait()
}

// TestConcurrentInternDedup verifies deduplication works under concurrent access.
//
// VALIDATES: Thread-safe deduplication.
//
// PREVENTS: Race conditions causing duplicate storage of same data.
func TestConcurrentInternDedup(t *testing.T) {
	p := New(1024)
	var wg sync.WaitGroup
	handles := make([]Handle, 100)

	// All goroutines intern the same data
	for i := range 100 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			handles[idx] = mustIntern(t, p, []byte("shared-data"))
		}(i)
	}

	wg.Wait()

	// All handles should be the same (deduplication)
	first := handles[0]
	for i, h := range handles {
		require.Equal(t, first, h, "handle %d should match first handle", i)
	}
}

// TestConcurrentRelease verifies thread-safety of concurrent Release calls.
//
// VALIDATES: Thread-safe reference counting.
//
// PREVENTS: Race conditions corrupting reference counts.
func TestConcurrentRelease(t *testing.T) {
	p := New(1024)

	// Intern same data 100 times (refCount = 100)
	var handles []Handle
	for range 100 {
		handles = append(handles, mustIntern(t, p, []byte("shared")))
	}

	// Release from multiple goroutines
	var wg sync.WaitGroup
	for _, h := range handles {
		wg.Add(1)
		go func(handle Handle) {
			defer wg.Done()
			_ = p.Release(handle)
		}(h)
	}

	wg.Wait()

	// After all releases, data should be dead
	// Re-interning should work
	h := mustIntern(t, p, []byte("shared"))
	require.True(t, h.IsValid())
}

// TestLength verifies Length() returns correct data length.
//
// VALIDATES: Length query without data copy.
//
// PREVENTS: Incorrect length reporting for wire format construction.
func TestLength(t *testing.T) {
	p := New(1024)

	h := mustIntern(t, p, []byte("hello world"))
	require.Equal(t, 11, mustLength(t, p, h))

	h2 := mustIntern(t, p, []byte{})
	require.Equal(t, 0, mustLength(t, p, h2))
}

// TestLargeData verifies handling of larger data chunks.
//
// VALIDATES: Variable-size data storage.
//
// PREVENTS: Buffer overflow or truncation on large inputs.
func TestLargeData(t *testing.T) {
	p := New(1024 * 1024)

	// Create 10KB of data
	large := make([]byte, 10*1024)
	for i := range large {
		large[i] = byte(i % 256)
	}

	h := mustIntern(t, p, large)
	got := mustGet(t, p, h)

	require.Equal(t, large, got)
	require.Equal(t, 10*1024, mustLength(t, p, h))
}

// TestPoolIdxEncoding verifies Pool embeds idx in returned handles.
//
// VALIDATES: Intern returns handles with correct poolIdx encoded.
//
// PREVENTS: Wrong pool lookup when multiple pools exist.
func TestPoolIdxEncoding(t *testing.T) {
	p := mustNewWithIdx(t, 5, 1024) // idx=5
	h := mustIntern(t, p, []byte("test"))

	require.Equal(t, uint8(5), h.PoolIdx(), "handle must encode pool idx")
	require.True(t, h.IsValid(), "handle must be valid")
}

// TestPoolExtractsSlot verifies Pool methods use slot portion of handle.
//
// VALIDATES: Get/Length/Release work with encoded handles.
//
// PREVENTS: Using full handle as slot index (would be wrong offset).
func TestPoolExtractsSlot(t *testing.T) {
	p := mustNewWithIdx(t, 5, 1024)
	h := mustIntern(t, p, []byte("hello"))

	// Get works with encoded handle
	require.Equal(t, []byte("hello"), mustGet(t, p, h), "Get must extract slot correctly")

	// Length works
	require.Equal(t, 5, mustLength(t, p, h), "Length must extract slot correctly")

	// Verify pool handles encode poolIdx correctly
	require.Equal(t, uint8(5), h.PoolIdx(), "PoolIdx must be preserved in handle")
}

// TestPoolIdxValidation verifies pool rejects invalid idx.
//
// VALIDATES: Pool creation validates idx range.
//
// PREVENTS: Creating pool with reserved idx=31.
func TestPoolIdxValidation(t *testing.T) {
	_, err := NewWithIdx(31, 1024)
	require.ErrorIs(t, err, ErrInvalidIdx, "pool must reject idx=31")
}

// TestPoolIdxBoundary verifies boundary values for pool idx.
//
// VALIDATES: Pool accepts idx 0-30, rejects 31.
// BOUNDARY: idx 0-30 valid, 31 reserved.
//
// PREVENTS: Off-by-one errors in idx validation.
func TestPoolIdxBoundary(t *testing.T) {
	t.Run("idx_0_valid", func(t *testing.T) {
		p := mustNewWithIdx(t, 0, 64)
		h := mustIntern(t, p, []byte("a"))
		require.Equal(t, uint8(0), h.PoolIdx())
	})

	t.Run("idx_30_last_valid", func(t *testing.T) {
		p := mustNewWithIdx(t, 30, 64)
		h := mustIntern(t, p, []byte("b"))
		require.Equal(t, uint8(30), h.PoolIdx())
	})

	t.Run("idx_31_reserved", func(t *testing.T) {
		_, err := NewWithIdx(31, 64)
		require.ErrorIs(t, err, ErrInvalidIdx)
	})
}

// TestPoolMultiplePools verifies handles from different pools have different poolIdx.
//
// VALIDATES: Multiple pools coexist with distinct poolIdx.
//
// PREVENTS: Pool confusion when routing NLRI handles to correct pool.
func TestPoolMultiplePools(t *testing.T) {
	p0 := mustNewWithIdx(t, 0, 64)
	p1 := mustNewWithIdx(t, 1, 64)
	p5 := mustNewWithIdx(t, 5, 64)

	h0 := mustIntern(t, p0, []byte("data"))
	h1 := mustIntern(t, p1, []byte("data"))
	h5 := mustIntern(t, p5, []byte("data"))

	require.Equal(t, uint8(0), h0.PoolIdx())
	require.Equal(t, uint8(1), h1.PoolIdx())
	require.Equal(t, uint8(5), h5.PoolIdx())

	// Each pool returns its own data
	require.Equal(t, []byte("data"), mustGet(t, p0, h0))
	require.Equal(t, []byte("data"), mustGet(t, p1, h1))
	require.Equal(t, []byte("data"), mustGet(t, p5, h5))
}

// TestPoolWrongPoolError verifies using handle with wrong pool returns error.
//
// VALIDATES: Cross-pool handle misuse is detected and rejected.
//
// PREVENTS: Silent data corruption from using handle with wrong pool.
func TestPoolWrongPoolError(t *testing.T) {
	p0 := mustNewWithIdx(t, 0, 64)
	p1 := mustNewWithIdx(t, 1, 64)

	h0 := mustIntern(t, p0, []byte("data"))

	// Using h0 (from p0) with p1 should return ErrWrongPool
	_, err := p1.Get(h0)
	require.ErrorIs(t, err, ErrWrongPool, "Get with wrong pool must return ErrWrongPool")

	_, err = p1.Length(h0)
	require.ErrorIs(t, err, ErrWrongPool, "Length with wrong pool must return ErrWrongPool")

	err = p1.Release(h0)
	require.ErrorIs(t, err, ErrWrongPool, "Release with wrong pool must return ErrWrongPool")
}

// TestMaxSlotsConstant verifies the sharded slot-capacity constants match the
// handle Slot sub-field widths (4 shard bits + 22 per-shard slot bits).
//
// VALIDATES: Slot limit constants are correctly defined (AC-7).
//
// PREVENTS: Mismatch between the constants and the handle bit layout.
func TestMaxSlotsConstant(t *testing.T) {
	require.Equal(t, uint32(0x3FFFFF+1), uint32(MaxSlotsPerShard),
		"MaxSlotsPerShard must be the 22-bit per-shard slot range (4,194,304)")
	require.Equal(t, 16, numShards, "shardIDBits=4 yields 16 shards")
	require.Equal(t, uint32(0x4000000), uint32(MaxSlots),
		"MaxSlots aggregate must be numShards*MaxSlotsPerShard (67,108,864)")
}

// TestPoolIdxDeduplication verifies dedup works correctly with non-zero idx.
//
// VALIDATES: Deduplication uses h.Slot() not raw handle as slot index.
//
// PREVENTS: Panic when second Intern triggers dedup path with idx>0.
// REPRODUCES: Bug found during code review - p.slots[h] instead of p.slots[h.Slot()].
func TestPoolIdxDeduplication(t *testing.T) {
	p := mustNewWithIdx(t, 5, 1024)

	// First intern - creates new entry. The first slot within its shard is 0;
	// the full Slot() is composite (shard id in the high bits).
	h1 := mustIntern(t, p, []byte("test"))
	require.Equal(t, uint8(5), h1.PoolIdx())
	require.Equal(t, uint32(0), h1.shardSlot(), "first per-shard slot is 0")

	// Second intern of same data - triggers dedup path
	h2 := mustIntern(t, p, []byte("test"))
	require.Equal(t, h1, h2, "dedup should return same handle")

	// Verify data is correct
	require.Equal(t, []byte("test"), mustGet(t, p, h1))
}

// TestInternMaxLength verifies maximum data length handling.
//
// VALIDATES: Data up to MaxDataLength (65535) can be interned.
//
// PREVENTS: Silent truncation of large data.
func TestInternMaxLength(t *testing.T) {
	p := New(1024 * 1024)

	// Max length should work
	maxData := make([]byte, MaxDataLength)
	for i := range maxData {
		maxData[i] = byte(i % 256)
	}
	h := mustIntern(t, p, maxData)
	require.True(t, h.IsValid())
	require.Equal(t, MaxDataLength, mustLength(t, p, h))

	// Verify data integrity
	got := mustGet(t, p, h)
	require.Equal(t, maxData, got)
}

// TestInternTooLarge verifies data exceeding MaxDataLength returns error.
//
// VALIDATES: Large data is rejected, not silently truncated.
//
// PREVENTS: Data corruption from uint16 length overflow.
func TestInternTooLarge(t *testing.T) {
	p := New(1024 * 1024)

	// One byte over limit should return error
	tooLarge := make([]byte, MaxDataLength+1)
	_, err := p.Intern(tooLarge)
	require.ErrorIs(t, err, ErrDataTooLarge, "data exceeding MaxDataLength must return error")
}

// TestPoolIdxRebuildIndex verifies rebuildIndex includes poolIdx in handles.
//
// VALIDATES: After buffer growth, index contains handles with correct poolIdx.
//
// PREVENTS: rebuildIndex creating handles with poolIdx=0 instead of pool's idx.
func TestPoolIdxRebuildIndex(t *testing.T) {
	// Start with tiny capacity to force buffer growth
	p := mustNewWithIdx(t, 7, 64)

	// Intern enough data to trigger buffer growth
	var handles []Handle
	for i := range 100 {
		h := mustIntern(t, p, fmt.Appendf(nil, "data-%d-padding-to-make-it-longer", i))
		handles = append(handles, h)
		require.Equal(t, uint8(7), h.PoolIdx(), "handle %d should have poolIdx=7", i)
	}

	// Now dedup should still work - this exercises rebuilt index
	h := mustIntern(t, p, []byte("data-0-padding-to-make-it-longer"))
	require.Equal(t, handles[0], h, "dedup should return original handle after buffer growth")
	require.Equal(t, uint8(7), h.PoolIdx(), "deduped handle should have poolIdx=7")
}

// TestPoolAddRef verifies AddRef increments reference count.
//
// VALIDATES: AddRef allows sharing handles between owners.
//
// PREVENTS: Use-after-free when multiple owners release same handle.
func TestPoolAddRef(t *testing.T) {
	p := mustNewWithIdx(t, 0, 1024)

	h := mustIntern(t, p, []byte("shared-data"))

	// Add reference
	require.NoError(t, p.AddRef(h))

	// First release
	require.NoError(t, p.Release(h))

	// Data still accessible (second owner still holds ref)
	data, err := p.Get(h)
	require.NoError(t, err)
	require.Equal(t, []byte("shared-data"), data)

	// Second release
	require.NoError(t, p.Release(h))

	// Now data should be dead
	_, err = p.Get(h)
	require.Error(t, err)
}

// TestPoolGetBySlot verifies GetBySlot retrieves data by slot index.
//
// VALIDATES: Normalized slot access works correctly.
//
// PREVENTS: Data corruption when handles stored without bufferBit.
func TestPoolGetBySlot(t *testing.T) {
	p := mustNewWithIdx(t, 5, 1024)

	h := mustIntern(t, p, []byte("slot-data"))
	slotIdx := h.Slot()

	// Get by slot
	data, err := p.GetBySlot(slotIdx)
	require.NoError(t, err)
	require.Equal(t, []byte("slot-data"), data)

	// Get by handle should return same data
	data2, err := p.Get(h)
	require.NoError(t, err)
	require.Equal(t, data, data2)
}

// TestPoolReleaseBySlot verifies ReleaseBySlot decrements reference count.
//
// VALIDATES: Normalized slot release works correctly.
//
// PREVENTS: Memory leaks when handles stored without bufferBit.
func TestPoolReleaseBySlot(t *testing.T) {
	p := mustNewWithIdx(t, 5, 1024)

	h := mustIntern(t, p, []byte("release-by-slot"))
	slotIdx := h.Slot()

	// Release by slot
	require.NoError(t, p.ReleaseBySlot(slotIdx))

	// Data should be dead
	_, err := p.GetBySlot(slotIdx)
	require.Error(t, err)
}

// TestPoolIncrementalCompaction verifies MigrateBatch works correctly.
//
// VALIDATES: Non-blocking incremental compaction migrates data.
//
// PREVENTS: Data loss or corruption during background compaction.
func TestPoolIncrementalCompaction(t *testing.T) {
	p := mustNewWithIdx(t, 0, 1024)

	// Create several entries
	h1 := mustIntern(t, p, []byte("entry-1"))
	h2 := mustIntern(t, p, []byte("entry-2"))
	h3 := mustIntern(t, p, []byte("entry-3"))

	// Release one to create dead space
	require.NoError(t, p.Release(h2))

	// Start compaction
	p.StartCompaction()
	require.Equal(t, PoolCompacting, p.State())

	// Migrate in batches
	for !p.MigrateBatch(1) {
		// Keep migrating
	}

	// Data still accessible via original handles
	data1, err := p.Get(h1)
	require.NoError(t, err)
	require.Equal(t, []byte("entry-1"), data1)

	data3, err := p.Get(h3)
	require.NoError(t, err)
	require.Equal(t, []byte("entry-3"), data3)

	// Wait for old buffer release (no more refs)
	p.CheckOldBufferRelease()
}

// TestPoolBothHandlesValidDuringCompaction verifies old and new handles work.
//
// VALIDATES: Both buffer bits valid during compaction.
//
// PREVENTS: Handle invalidation during background compaction.
func TestPoolBothHandlesValidDuringCompaction(t *testing.T) {
	p := mustNewWithIdx(t, 0, 1024)

	// Create entry before compaction
	h1 := mustIntern(t, p, []byte("before-compact"))
	originalBit := h1.BufferBit()

	// Start compaction (flips currentBit)
	p.StartCompaction()

	// Old handle still works
	data, err := p.Get(h1)
	require.NoError(t, err)
	require.Equal(t, []byte("before-compact"), data)

	// New intern creates handle with new bufferBit
	h2 := mustIntern(t, p, []byte("during-compact"))
	require.NotEqual(t, originalBit, h2.BufferBit(), "new handle should have different bufferBit")

	// Both handles work
	data1, err := p.Get(h1)
	require.NoError(t, err)
	require.Equal(t, []byte("before-compact"), data1)

	data2, err := p.Get(h2)
	require.NoError(t, err)
	require.Equal(t, []byte("during-compact"), data2)

	// Complete migration
	for !p.MigrateBatch(100) {
	}
}

// TestCompactDuringIncrementalCompaction verifies Compact() is no-op during incremental.
//
// VALIDATES: Stop-the-world Compact doesn't interfere with incremental compaction.
//
// PREVENTS: Data corruption from concurrent compaction methods.
func TestCompactDuringIncrementalCompaction(t *testing.T) {
	p := mustNewWithIdx(t, 0, 1024)

	// Create entries
	h1 := mustIntern(t, p, []byte("entry-1"))
	h2 := mustIntern(t, p, []byte("entry-2"))

	// Release one to create dead space
	require.NoError(t, p.Release(h1))

	// Start incremental compaction
	p.StartCompaction()
	require.Equal(t, PoolCompacting, p.State())

	// Calling Compact() during incremental should be no-op
	p.Compact()

	// Should still be in compacting state
	require.Equal(t, PoolCompacting, p.State())

	// Data should still be accessible
	data, err := p.Get(h2)
	require.NoError(t, err)
	require.Equal(t, []byte("entry-2"), data)

	// Complete incremental compaction
	for !p.MigrateBatch(100) {
	}
	p.CheckOldBufferRelease()
}

// TestInternDuringCompactionUnmigratedData verifies dedup works for unmigrated slots.
//
// VALIDATES: Intern finds existing data in unmigrated slots during compaction.
//
// PREVENTS: Duplicate storage when interning data that exists but hasn't migrated.
func TestInternDuringCompactionUnmigratedData(t *testing.T) {
	p := mustNewWithIdx(t, 0, 1024)

	// Create entry before compaction
	h1 := mustIntern(t, p, []byte("existing-data"))
	originalSlot := h1.Slot()

	// Start compaction but don't migrate anything yet
	p.StartCompaction()
	require.Equal(t, PoolCompacting, p.State())

	// Intern same data - should find existing entry (unmigrated)
	h2 := mustIntern(t, p, []byte("existing-data"))

	// Should return same slot (dedup worked)
	require.Equal(t, originalSlot, h2.Slot(), "should dedup to same slot")

	// Both handles should work
	data1, err := p.Get(h1)
	require.NoError(t, err)
	require.Equal(t, []byte("existing-data"), data1)

	data2, err := p.Get(h2)
	require.NoError(t, err)
	require.Equal(t, []byte("existing-data"), data2)

	// Complete migration
	for !p.MigrateBatch(100) {
	}
}

// TestReleaseOldHandleDuringCompaction verifies Release with old bufferBit works.
//
// VALIDATES: Release correctly decrements old buffer refCount during compaction.
//
// PREVENTS: Buffer refCount mismatch causing premature or delayed buffer release.
func TestReleaseOldHandleDuringCompaction(t *testing.T) {
	p := mustNewWithIdx(t, 0, 1024)

	// Create entry before compaction
	h := mustIntern(t, p, []byte("release-test"))
	originalBit := h.BufferBit()

	// Start compaction (flips currentBit in every shard)
	p.StartCompaction()
	require.NotEqual(t, originalBit, p.shards[h.shardID()].currentBit,
		"compaction should flip the owning shard's buffer")

	// Release using old handle (old bufferBit)
	require.NoError(t, p.Release(h))

	// Data should be dead
	_, err := p.Get(h)
	require.Error(t, err)

	// Complete migration and verify no issues
	for !p.MigrateBatch(100) {
	}
	p.CheckOldBufferRelease()
	require.Equal(t, PoolNormal, p.State())
}

// TestBufferGrowthDuringCompaction verifies rebuildIndex skips unmigrated slots.
//
// VALIDATES: Index rebuild during compaction doesn't corrupt unmigrated entries.
//
// PREVENTS: Index corruption from using uninitialized offsets for unmigrated slots.
func TestBufferGrowthDuringCompaction(t *testing.T) {
	// Start with tiny buffer to force growth
	p := mustNewWithIdx(t, 0, 64)

	// Create several entries before compaction
	h1 := mustIntern(t, p, []byte("pre-compact-1"))
	h2 := mustIntern(t, p, []byte("pre-compact-2"))
	h3 := mustIntern(t, p, []byte("pre-compact-3"))

	// Start compaction
	p.StartCompaction()

	// Migrate only first slot
	p.MigrateBatch(1)

	// Now intern enough data to trigger buffer growth
	// This forces ensureCapacity -> rebuildIndex
	var newHandles []Handle
	for i := range 50 {
		h := mustIntern(t, p, fmt.Appendf(nil, "new-data-during-compact-%d-padding", i))
		newHandles = append(newHandles, h)
	}

	// Original handles should still work
	data1, err := p.Get(h1)
	require.NoError(t, err)
	require.Equal(t, []byte("pre-compact-1"), data1)

	data2, err := p.Get(h2)
	require.NoError(t, err)
	require.Equal(t, []byte("pre-compact-2"), data2)

	data3, err := p.Get(h3)
	require.NoError(t, err)
	require.Equal(t, []byte("pre-compact-3"), data3)

	// New handles should work
	for i, h := range newHandles {
		data, err := p.Get(h)
		require.NoError(t, err)
		expected := fmt.Sprintf("new-data-during-compact-%d-padding", i)
		require.Equal(t, []byte(expected), data)
	}

	// Complete migration
	for !p.MigrateBatch(100) {
	}
	p.CheckOldBufferRelease()
}

// TestDedupAfterBufferGrowthDuringCompaction verifies dedup works for unmigrated slots.
//
// VALIDATES: Index preserves old-buffer entries during rebuildIndex.
//
// PREVENTS: Deduplication failure causing duplicate storage after buffer growth.
func TestDedupAfterBufferGrowthDuringCompaction(t *testing.T) {
	// Start with tiny buffer to force growth
	p := mustNewWithIdx(t, 0, 64)

	// Create entry before compaction
	h1 := mustIntern(t, p, []byte("dedup-test-data"))
	originalSlot := h1.Slot()

	// Start compaction but don't migrate
	p.StartCompaction()

	// Trigger buffer growth by interning lots of new data
	for i := range 50 {
		mustIntern(t, p, fmt.Appendf(nil, "grow-buffer-data-%d-padding-to-make-longer", i))
	}

	// Now try to dedup with the unmigrated entry
	// This MUST return the same slot (dedup should work)
	h2 := mustIntern(t, p, []byte("dedup-test-data"))

	require.Equal(t, originalSlot, h2.Slot(),
		"dedup must work for unmigrated slots after buffer growth")

	// Verify both handles return same data
	data1, err := p.Get(h1)
	require.NoError(t, err)
	data2, err := p.Get(h2)
	require.NoError(t, err)
	require.Equal(t, data1, data2)

	// Complete migration
	for !p.MigrateBatch(100) {
	}
}

// TestNewSlotsDuringCompaction verifies new slots added during compaction work correctly.
//
// VALIDATES: New slots during compaction are not incorrectly migrated.
//
// PREVENTS: MigrateBatch reading garbage offsets for slots created after compaction started.
func TestNewSlotsDuringCompaction(t *testing.T) {
	p := mustNewWithIdx(t, 0, 1024)

	// Create initial entries
	h1 := mustIntern(t, p, []byte("before-compact"))

	// Start compaction
	p.StartCompaction()

	// Add new slots DURING compaction
	h2 := mustIntern(t, p, []byte("during-compact-1"))
	h3 := mustIntern(t, p, []byte("during-compact-2"))

	// Migrate all - should NOT corrupt new slots
	for !p.MigrateBatch(100) {
	}

	// All handles should return correct data
	data1, err := p.Get(h1)
	require.NoError(t, err)
	require.Equal(t, []byte("before-compact"), data1)

	data2, err := p.Get(h2)
	require.NoError(t, err)
	require.Equal(t, []byte("during-compact-1"), data2, "new slot during compaction corrupted")

	data3, err := p.Get(h3)
	require.NoError(t, err)
	require.Equal(t, []byte("during-compact-2"), data3, "new slot during compaction corrupted")
}

// TestSlotReuseStaleIndexEntry verifies stale index entries don't cause wrong data.
//
// VALIDATES: Releasing during compaction cleans up index properly.
//
// PREVENTS: Dedup returning stale handle that reads wrong data after slot reuse.
func TestSlotReuseStaleIndexEntry(t *testing.T) {
	// this test exercises the release-only slot-reuse path; debug
	// builds disable reuse as the ABA guard (spec-unify-buffer-lifetime), so the
	// precondition is deliberately absent there. It still runs and must pass in
	// the default (release) build. See docs/architecture/memory/lifetime-contracts.md.
	if !slotReuseEnabled {
		t.Skip("slot reuse disabled in debug builds (ABA guard)")
	}
	p := mustNewWithIdx(t, 0, 1024)

	// Slot reuse and dedup happen within a single shard, so the "different"
	// payload must hash to the same shard as the original for this scenario.
	original := []byte("original-data")
	different := differentSameShard(original, "different")

	// Create entry before compaction
	h1 := mustIntern(t, p, original)
	slot1 := h1.Slot()

	// Start compaction
	p.StartCompaction()

	// Release during compaction (using old-buffer handle)
	require.NoError(t, p.Release(h1))

	// Reuse the slot with different data
	h2 := mustIntern(t, p, different)

	// The slot should be reused (same shard, same per-shard free slot)
	require.Equal(t, slot1, h2.Slot(), "slot should be reused from free list")

	// Now try to dedup with original data
	// This should NOT return the old stale handle
	h3 := mustIntern(t, p, original)

	// Get should return correct data
	data, err := p.Get(h3)
	require.NoError(t, err)
	require.Equal(t, original, data,
		"dedup must not return stale handle that reads wrong data")
}

// TestReleasedEmptyValueLeavesNoIndexEntry verifies that releasing an empty
// value removes it from the deduplication index while its buffer holds no byte.
//
// VALIDATES: An empty AS_PATH reads empty after an earlier one was released and
// another route took its slot, before and after a compaction.
//
// PREVENTS: A route with an empty AS_PATH reading the AS_PATH of another route,
// through an index entry that still names the reused slot.
func TestReleasedEmptyValueLeavesNoIndexEntry(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprintf("compact=%t", compact), func(t *testing.T) {
			p, err := NewWithShards(0, 1024, 1)
			require.NoError(t, err)

			mustRelease(t, p, mustIntern(t, p, nil))
			if compact {
				p.Compact()
			}

			path := []byte("path of another route")
			other := mustIntern(t, p, path)
			empty := mustIntern(t, p, nil)

			require.Empty(t, mustGet(t, p, empty), "an empty value must read empty")
			require.NotEqual(t, other.Slot(), empty.Slot(), "two values must not share a slot")
			require.Equal(t, path, mustGet(t, p, other))
		})
	}
}

// TestDormantShardInternDuringCompactionBySlot verifies that interning into a
// dormant shard after StartCompaction marks the appended slot migrated so
// GetBySlot, ReleaseBySlot, and MigrateBatch all operate on the current buffer.
//
// VALIDATES: Dormant shard compaction does not panic on GetBySlot or underflow
// oldBuf.refCount on ReleaseBySlot.
//
// PREVENTS: Slice bounds panic on nil old buffer and permanent PoolCompacting
// deadlock caused by appended slots leaving migrated=false.
func TestDormantShardInternDuringCompactionBySlot(t *testing.T) {
	p := New(1024)

	p.StartCompaction()
	require.Equal(t, PoolCompacting, p.State())

	data := []byte("dormant-shard-during-compaction")
	h := mustIntern(t, p, data)
	s := &p.shards[h.shardID()]
	oldBit := 1 - s.currentBit

	// GetBySlot must read from the current buffer rather than the nil old buffer.
	var got []byte
	var err error
	require.NotPanics(t, func() {
		got, err = p.GetBySlot(h.Slot())
	})
	require.NoError(t, err)
	require.Equal(t, data, got)

	// ReleaseBySlot must decrement the current buffer's refCount, leaving oldBuf
	// at zero (not -1) and retiring the slot + index entry cleanly.
	require.NoError(t, p.ReleaseBySlot(h.Slot()))
	require.Equal(t, int32(0), s.buffers[oldBit].refCount.Load(), "old buffer refCount must stay 0")
	require.Equal(t, int32(0), s.buffers[s.currentBit].refCount.Load(), "current buffer refCount must reach 0")

	_, err = p.GetBySlot(h.Slot())
	require.ErrorIs(t, err, ErrSlotDead)
	require.ErrorIs(t, p.ReleaseBySlot(h.Slot()), ErrSlotDead, "double ReleaseBySlot must return ErrSlotDead")

	// MigrateBatch finishes compaction cleanly and returns the pool to PoolNormal.
	require.True(t, p.MigrateBatch(1))
	require.Equal(t, PoolNormal, p.State())

	// Pool remains usable after compaction completes.
	h2 := mustIntern(t, p, data)
	got2, err := p.GetBySlot(h2.Slot())
	require.NoError(t, err)
	require.Equal(t, data, got2)
}

// TestAppendedSlotDuringCompactionBySlotAndRebuildIndex verifies that appending
// a new slot to a populated shard while compaction remains active (old handles
// still held after MigrateBatch) keeps GetBySlot accurate, retains the slot
// across ensureCapacity/rebuildIndex, and completes compaction cleanly when old
// and new handles are released via ReleaseBySlot.
//
// VALIDATES: Newly appended slots during PoolCompacting have migrated=true and
// per-buffer refcounts allow ReleaseBySlot to drain both buffers accurately.
//
// PREVENTS: Corrupt old-buffer reads on GetBySlot, dropped index entries after
// buffer growth, and leaked old-buffer refcounts wedging the shard in
// PoolCompacting.
func TestAppendedSlotDuringCompactionBySlotAndRebuildIndex(t *testing.T) {
	// Single shard with minimal initial capacity so every entry lands in shard 0
	// and buffer growth deterministically triggers rebuildIndex.
	p, err := NewWithShards(0, 64, 1)
	require.NoError(t, err)
	s := &p.shards[0]

	oldData := []byte("old-before-compact")
	hOld := mustIntern(t, p, oldData)
	require.Equal(t, uint32(0), hOld.shardSlot())

	p.StartCompaction()
	require.Equal(t, PoolCompacting, p.State())

	// Migrate all pre-compaction slots; hOld stays held so compaction stays active.
	require.True(t, p.MigrateBatch(100))
	require.Equal(t, PoolCompacting, p.State(), "old handle keeps shard in PoolCompacting")

	// Append a brand-new slot (slot 1 >= compactCursor) longer than oldData.
	newData := []byte("new-appended-during-compaction-longer-than-old-buffer")
	hNew := mustIntern(t, p, newData)
	require.Equal(t, uint32(1), hNew.shardSlot())

	// GetBySlot must return newData from the current buffer, not corrupt oldBuf bytes.
	gotNew, err := p.GetBySlot(hNew.Slot())
	require.NoError(t, err)
	require.Equal(t, newData, gotNew)

	gotOld, err := p.GetBySlot(hOld.Slot())
	require.NoError(t, err)
	require.Equal(t, oldData, gotOld)

	// Force current buffer growth (ensureCapacity -> rebuildIndex) while still compacting.
	capBefore := cap(s.buffers[s.currentBit].data)
	var filler []Handle
	for i := 0; cap(s.buffers[s.currentBit].data) == capBefore && i < 64; i++ {
		fh := mustIntern(t, p, fmt.Appendf(nil, "growth-filler-%02d-padding-bytes", i))
		filler = append(filler, fh)
	}
	require.Greater(t, cap(s.buffers[s.currentBit].data), capBefore,
		"precondition: current buffer must grow to exercise rebuildIndex")
	require.Equal(t, PoolCompacting, p.State())

	// rebuildIndex must retain newData in the index so re-interning deduplicates.
	hNewDup := mustIntern(t, p, newData)
	require.Equal(t, hNew, hNewDup, "re-interning appended slot after rebuildIndex must return same handle")

	// Release old, new (twice for original + dedup), and filler handles via ReleaseBySlot.
	require.NoError(t, p.ReleaseBySlot(hOld.Slot()))
	require.NoError(t, p.ReleaseBySlot(hNew.Slot()))
	require.NoError(t, p.ReleaseBySlot(hNewDup.Slot()))
	for _, fh := range filler {
		require.NoError(t, p.ReleaseBySlot(fh.Slot()))
	}

	require.Equal(t, int32(0), s.buffers[0].refCount.Load(), "buffer 0 refCount must drain to 0")
	require.Equal(t, int32(0), s.buffers[1].refCount.Load(), "buffer 1 refCount must drain to 0")

	p.CheckOldBufferRelease()
	require.Equal(t, PoolNormal, p.State(), "compaction must complete once all handles drain")
}

// TestReleaseBySlotDrainsBothBuffersOnMigratedSlot verifies that when a migrated
// slot holds both a pre-compaction old-buffer reference and a post-migration
// current-buffer dedup reference, ReleaseBySlot drains the old buffer first so
// compaction can finish while the current-buffer reference remains live.
//
// VALIDATES: Per-buffer refcount tracking on normalized slot releases.
//
// PREVENTS: Old-buffer refcount leaks when normalized slots outlive MigrateBatch.
func TestReleaseBySlotDrainsBothBuffersOnMigratedSlot(t *testing.T) {
	p, err := NewWithShards(0, 1024, 1)
	require.NoError(t, err)
	s := &p.shards[0]

	payload := []byte("shared-across-compaction")
	hOld := mustIntern(t, p, payload)

	p.StartCompaction()
	require.True(t, p.MigrateBatch(100))
	require.Equal(t, PoolCompacting, p.State())

	// Dedup hit after migration takes a reference on the current (new) buffer.
	hNew := mustIntern(t, p, payload)
	require.Equal(t, hOld.Slot(), hNew.Slot())
	require.NotEqual(t, hOld.BufferBit(), hNew.BufferBit())

	// First ReleaseBySlot drains the old-buffer reference; slot stays live.
	require.NoError(t, p.ReleaseBySlot(hOld.Slot()))
	got, err := p.GetBySlot(hNew.Slot())
	require.NoError(t, err)
	require.Equal(t, payload, got)

	// Old buffer is now drained so compaction finishes cleanly.
	p.CheckOldBufferRelease()
	require.Equal(t, PoolNormal, p.State())

	// Surviving current-buffer reference remains readable in PoolNormal.
	got, err = p.GetBySlot(hNew.Slot())
	require.NoError(t, err)
	require.Equal(t, payload, got)

	// Second ReleaseBySlot drains the current-buffer reference and retires the slot.
	require.NoError(t, p.ReleaseBySlot(hNew.Slot()))
	_, err = p.GetBySlot(hNew.Slot())
	require.ErrorIs(t, err, ErrSlotDead)
	require.Equal(t, int32(0), s.buffers[0].refCount.Load())
	require.Equal(t, int32(0), s.buffers[1].refCount.Load())
}
