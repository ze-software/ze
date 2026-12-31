package blockpool

import (
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
)

// record has a pointer in it, which is what this pool is for.
type record struct {
	name  string
	count uint64
}

// VALIDATES: a new pool holds no slot memory, whatever its limit is.
func TestNewPoolHoldsNoBlock(t *testing.T) {
	pool := New[record](1_000_000, 256)
	require.Zero(t, pool.made)
	require.Empty(t, pool.free)
}

// VALIDATES: the pool grows by whole blocks, and stops at its limit.
func TestPoolGrowsByBlockUpToItsLimit(t *testing.T) {
	const slots = 256
	perBlock := blockBytes / (slots * int(unsafe.Sizeof(record{})))
	require.Greater(t, perBlock, 1, "one block must serve several runs")
	limit := 2*perBlock + 3
	pool := New[record](limit, slots)
	runs := make([][]record, 0, limit)
	for n := 1; n <= limit; n++ {
		run := pool.Get()
		require.Len(t, run, slots, "run %d of %d", n, limit)
		require.Equal(t, slots, cap(run), "an append could reach the next run")
		runs = append(runs, run)
		blocks := (n + perBlock - 1) / perBlock
		require.Equal(t, min(blocks*perBlock, limit), pool.made, "after %d runs", n)
	}
	require.Nil(t, pool.Get(), "the pool passed its limit")
	pool.Put(runs[0])
	require.NotNil(t, pool.Get(), "a returned run must serve again")
	require.Equal(t, limit, pool.made, "a returned run must need no more memory")
}

// VALIDATES: a run larger than one block still comes, one at a time.
func TestRunLargerThanABlock(t *testing.T) {
	slots := blockBytes/int(unsafe.Sizeof(record{})) + 1
	pool := New[record](2, slots)
	require.Len(t, pool.Get(), slots)
	require.Equal(t, 1, pool.made)
	require.Len(t, pool.Get(), slots)
	require.Nil(t, pool.Get())
}

// VALIDATES: runs of one block share no slot, and a returned run carries
// nothing to its next owner. PREVENTS: one subscriber reading the records of
// another.
func TestRunsAreSeparateAndCleared(t *testing.T) {
	const slots = 8
	pool := New[record](3, slots)
	runs := [][]record{pool.Get(), pool.Get(), pool.Get()}
	for i, run := range runs {
		for s := range run {
			run[s] = record{name: string(rune('a' + i)), count: uint64(i + 1)}
		}
	}
	pool.Put(runs[1])
	for _, i := range []int{0, 2} {
		for _, slot := range runs[i] {
			require.Equal(t, record{name: string(rune('a' + i)), count: uint64(i + 1)}, slot)
		}
	}
	for _, slot := range pool.Get() {
		require.Zero(t, slot)
	}
}

// VALIDATES: Put refuses each slice that is not a run it handed out. PREVENTS:
// one run with two owners.
func TestPutRefusesWhatGetDidNotAnswer(t *testing.T) {
	pool := New[record](4, 8)
	run := pool.Get()
	require.Panics(t, func() { pool.Put(nil) }, "no run")
	require.Panics(t, func() { pool.Put(run[:4]) }, "a part of a run")
	require.Panics(t, func() { pool.Put(make([]record, 8)) }, "memory of another owner")
	require.Panics(t, func() { pool.Put(New[record](1, 8).Get()) }, "a run of another pool")
	pool.Put(run)
	require.Panics(t, func() { pool.Put(run) }, "the same run twice")
}

// VALIDATES: the limits a disabled owner passes, and slots with no size.
func TestPoolLimits(t *testing.T) {
	require.Nil(t, New[record](0, 0).Get())
	require.Nil(t, New[record](-1, 8).Get())
	require.Panics(t, func() { New[record](1, 0) })
	require.Len(t, New[struct{}](1, 8).Get(), 8)
}

// VALIDATES: a Get and Put that find a free run allocate nothing.
func TestReuseAllocatesNothing(t *testing.T) {
	pool := New[record](2, 256)
	pool.Put(pool.Get())
	require.Zero(t, testing.AllocsPerRun(100, func() { pool.Put(pool.Get()) }))
}
