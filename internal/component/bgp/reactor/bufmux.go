// Design: docs/architecture/forward-congestion-pool.md -- block-backed buffer multiplexer
// Design: docs/architecture/buffer-architecture.md -- Choosing a pool
// Related: session.go -- read/build buffer pools replaced by BufMux instances
// Related: forward_pool.go -- overflow pool uses same buffers, held longer during congestion
// Related: forward_pool_weight.go -- burst fraction, buffer demand for pool sizing

package reactor

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// BufHandle is a buffer obtained from a BufMux. The ID and idx fields route
// returns to the correct block and slot. Callers use Buf for reads/writes
// and pass the full handle to Return().
//
// Zero value (Buf == nil) means "no buffer available" (pool exhausted).
// Caller MUST call Return() (or the appropriate return function) after use.
type BufHandle struct {
	ID  uint32 // block this buffer belongs to
	idx int    // buffer index within the block (internal routing)
	Buf []byte // the buffer slice (into block's backing array)
}

// noPoolBufID is a sentinel BufHandle.ID that marks a handle as "not from a
// pool". returnReadBuffer checks for it and skips the pool return. Real
// pools never assign this ID: BufMux.growLocked allocates block IDs via
// m.nextID starting at 0 and incrementing; it would take 2^32 grows to
// collide with the sentinel, and the budget would exhaust long before.
// MixedBufMux uses block IDs as slot indices into m.blocks, capped by
// m.maxBlocks which is far below 2^32.
//
// Production use: the RFC 7606 treat-as-withdraw path dispatches each extra MP
// family's synthesized withdraw over a heap-allocated body (buildWithdrawBody),
// not a session pool slot. Wrapping that body in a noPoolBufID handle lets it
// enter the recentUpdates forward cache (the gate requires buf.Buf != nil) so a
// route server forwards it, while eviction's returnReadBuffer is a no-op instead
// of corrupting a real slot. See session_read.go's treat-as-withdraw dispatch.
//
// Also used by tests that need to pass a non-nil Buf to notifyMessageReceiver
// without consuming a real session-pool slot. See testPoolBuf in
// reactor_test.go.
const noPoolBufID uint32 = ^uint32(0)

// bufBlock is one contiguous backing array divided into equal-sized buffers.
// Each block tracks how many of its buffers are free for deterministic
// lifetime management: when freeCount == total, every buffer is home and
// the block can be safely deleted.
type bufBlock struct {
	backing   []byte // single allocation: make([]byte, total*bufSize)
	free      []int  // indices of available buffers within this block
	inUse     []bool // tracks which buffers are currently out (double-return guard)
	total     int    // number of buffers in this block
	freeCount int    // number of buffers currently in free list
	bufSize   int    // size of each buffer
	id        uint32 // block ID (matches BufHandle.ID)
}

// get takes a buffer from this block's free list.
// Returns the buffer index and slice, or -1 and nil if empty.
func (b *bufBlock) get() (int, []byte) {
	if len(b.free) == 0 {
		return -1, nil
	}
	// Pop from end (O(1)).
	idx := b.free[len(b.free)-1]
	b.free = b.free[:len(b.free)-1]
	b.freeCount--
	b.inUse[idx] = true
	off := idx * b.bufSize
	return idx, b.backing[off : off+b.bufSize]
}

// put returns a buffer to this block's free list by index.
// Guards against out-of-bounds index and double-return.
func (b *bufBlock) put(idx int) {
	if idx < 0 || idx >= b.total {
		reportEngineDefect("read buffer index",
			"Ze received an invalid read buffer index and could not return the buffer to its pool.")
		fwdLogger().Error("bufmux: invalid buffer index in put",
			"code", diagnostic.CodeDoctorInternalDefect,
			"idx", idx, "total", b.total, "blockID", b.id)
		return
	}
	if !b.inUse[idx] {
		reportEngineDefect("read buffer double return",
			"Ze tried to return the same read buffer twice. The pool ignored the second return.")
		fwdLogger().Error("bufmux: double return detected",
			"code", diagnostic.CodeDoctorInternalDefect,
			"idx", idx, "blockID", b.id)
		return
	}
	b.inUse[idx] = false
	b.free = append(b.free, idx)
	b.freeCount++
}

// fullyReturned reports whether every buffer in this block is free.
func (b *bufBlock) fullyReturned() bool {
	return b.freeCount == b.total
}

// freeRatio returns the fraction of buffers currently free (0.0 to 1.0).
func (b *bufBlock) freeRatio() float64 {
	if b.total == 0 {
		return 0
	}
	return float64(b.freeCount) / float64(b.total)
}

// newBufBlock allocates a block with one contiguous backing array.
func newBufBlock(id uint32, bufSize, count int) *bufBlock {
	b := &bufBlock{
		backing:   make([]byte, count*bufSize),
		free:      make([]int, count),
		inUse:     make([]bool, count),
		total:     count,
		freeCount: count,
		bufSize:   bufSize,
		id:        id,
	}
	// All buffers start free.
	for i := range b.free {
		b.free[i] = i
	}
	return b
}

// combinedBudget tracks total allocated bytes across multiple BufMux instances
// using an atomic counter. Lock-free reads make it safe to call from within
// growLocked() without risking cross-mux deadlock (AC-27).
//
// Each BufMux that shares a budget calls tryReserve/releaseBytes when blocks
// are added/removed, and registers itself as a member so a starved mux can ask
// idle siblings to yield fully-returned blocks (including their last block)
// without ever nesting two mux mutexes.
type combinedBudget struct {
	allocated atomic.Int64 // total allocated bytes across all muxes
	maxBytes  atomic.Int64 // 0 = unlimited; updated by weight tracker

	// membersMu protects members and is NEVER nested with any BufMux.mu.
	membersMu sync.RWMutex
	members   []*BufMux
}

// addMember registers m with this shared budget (idempotent).
func (cb *combinedBudget) addMember(m *BufMux) {
	cb.membersMu.Lock()
	defer cb.membersMu.Unlock()
	if slices.Contains(cb.members, m) {
		return
	}
	cb.members = append(cb.members, m)
}

// removeMember unregisters m from this shared budget.
func (cb *combinedBudget) removeMember(m *BufMux) {
	cb.membersMu.Lock()
	defer cb.membersMu.Unlock()
	for i, existing := range cb.members {
		if existing != m {
			continue
		}
		copy(cb.members[i:], cb.members[i+1:])
		last := len(cb.members) - 1
		cb.members[last] = nil
		cb.members = cb.members[:last]
		return
	}
}

// snapshotSiblings appends every member other than requester into dst.
// Caller MUST NOT hold any BufMux.mu.
func (cb *combinedBudget) snapshotSiblings(requester *BufMux, dst []*BufMux) []*BufMux {
	cb.membersMu.RLock()
	for _, m := range cb.members {
		if m != requester {
			dst = append(dst, m)
		}
	}
	cb.membersMu.RUnlock()
	return dst
}

// reclaimIdleFromSiblings asks sibling muxes on this shared budget to release
// fully-returned blocks until at least needBytes have been freed or no idle
// sibling blocks remain. Caller MUST NOT hold any BufMux.mu.
func (cb *combinedBudget) reclaimIdleFromSiblings(requester *BufMux, needBytes int) int64 {
	if needBytes <= 0 {
		return 0
	}
	var stack [4]*BufMux
	siblings := cb.snapshotSiblings(requester, stack[:0])
	var reclaimed int64
	for _, sib := range siblings {
		remaining := needBytes - int(reclaimed)
		if remaining <= 0 {
			break
		}
		reclaimed += sib.reclaimIdleBlocks(cb, remaining)
	}
	return reclaimed
}

// reclaimableFromSiblings returns the total bytes currently held in
// fully-returned blocks of sibling muxes on this shared budget. Caller MUST NOT
// hold any BufMux.mu.
func (cb *combinedBudget) reclaimableFromSiblings(requester *BufMux) int64 {
	var stack [4]*BufMux
	siblings := cb.snapshotSiblings(requester, stack[:0])
	var total int64
	for _, sib := range siblings {
		total += sib.idleBlockBytes(cb)
	}
	return total
}

// signalSiblings wakes any waiter blocked on a sibling mux's freed signal after
// a block in sender became fully returned and therefore reclaimable. Caller
// MUST NOT hold any BufMux.mu.
func (cb *combinedBudget) signalSiblings(sender *BufMux) {
	var stack [4]*BufMux
	siblings := cb.snapshotSiblings(sender, stack[:0])
	for _, sib := range siblings {
		sib.freed.signal()
	}
}

// newCombinedBudget creates a shared budget. maxBytes <= 0 means unlimited.
func newCombinedBudget(maxBytes int64) *combinedBudget {
	cb := &combinedBudget{}
	cb.maxBytes.Store(maxBytes)
	return cb
}

// tryReserve atomically checks whether adding blockBytes would stay within
// budget and, if so, reserves the space. Returns true if the reservation
// succeeded. Uses a CAS loop to eliminate the TOCTOU gap between checking
// and recording — two muxes cannot both pass the check concurrently.
func (cb *combinedBudget) tryReserve(blockBytes int) bool {
	add := int64(blockBytes)
	limit := cb.maxBytes.Load()
	if limit <= 0 {
		cb.allocated.Add(add)
		return true
	}
	for {
		cur := cb.allocated.Load()
		if cur+add > limit {
			return false
		}
		if cb.allocated.CompareAndSwap(cur, cur+add) {
			return true
		}
	}
}

// releaseBytes removes blockBytes from the allocation counter.
func (cb *combinedBudget) releaseBytes(blockBytes int) {
	cb.allocated.Add(-int64(blockBytes))
}

// allocatedBytes returns the current total across all muxes.
func (cb *combinedBudget) allocatedBytes() int64 {
	return cb.allocated.Load()
}

// BufMux is a block-backed buffer multiplexer that replaces sync.Pool.
//
// Three rules govern its behavior:
//  1. Allocate from lowest block with free buffers (steady-state packs low,
//     higher blocks drain and become collapse candidates).
//  2. Grow a new block when Get() finds no free buffer (subject to budget).
//  3. Collapse highest block (via tryCollapse or when Return() empties a block
//     while more than one block exists) when fully returned and block below has
//     >=50% free. Also triggered externally by probedPool on a traffic-driven
//     interval — no timer.
//
// No permanent block. No speculative growth.
//
// Thread-safe: one mutex protects all operations. This is acceptable
// because Get() and Return() are O(1).
type BufMux struct {
	mu        sync.Mutex
	blocks    []*bufBlock     // ordered by creation; index may not equal ID after collapse
	bufSize   int             // buffer size for this multiplexer
	blockSize int             // buffers per block
	maxBlocks int             // 0 = unlimited
	nextID    uint32          // next block ID to assign
	budget    *combinedBudget // shared budget across mux instances; nil = unlimited
	freed     bufWake         // wakes a reader waiting for a buffer (Session.awaitReadBuffer)
}

// bufWake wakes every goroutine waiting for a buffer of one BufMux. A waiter
// MUST take the channel with wait BEFORE it retries Get: a Return between its
// failed Get and its wait then closes the channel it holds, so no Return is
// missed. signal closes the current channel once, and the next wait makes a
// new one. Safe for concurrent use; signal with no waiter is one atomic load,
// because it runs on every Return.
type bufWake struct {
	mu sync.Mutex
	ch atomic.Pointer[chan struct{}]
}

// wait returns the channel the next signal closes.
func (w *bufWake) wait() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()

	if current := w.ch.Load(); current != nil {
		return *current
	}
	ch := make(chan struct{})
	w.ch.Store(&ch)
	return ch
}

// signal wakes every goroutine that took the current channel.
func (w *bufWake) signal() {
	if w.ch.Load() == nil {
		return // No waiter: the Return hot path.
	}
	w.mu.Lock()
	current := w.ch.Swap(nil)
	w.mu.Unlock()
	if current != nil {
		close(*current)
	}
}

// newBufMux creates a multiplexer for buffers of the given size.
// blockSize is the number of buffers per block.
// The multiplexer starts with zero blocks; the first Get() allocates block 0.
func newBufMux(bufSize, blockSize int) *BufMux {
	return &BufMux{
		bufSize:   bufSize,
		blockSize: blockSize,
	}
}

// setMaxBlocks limits the number of blocks. 0 = unlimited.
// Must be called before concurrent use.
func (m *BufMux) setMaxBlocks(n int) {
	m.mu.Lock()
	m.maxBlocks = n
	m.mu.Unlock()
}

// setBudget sets a shared budget that limits combined allocated bytes
// across multiple BufMux instances. The budget is an atomic counter --
// safe to check from growLocked without cross-mux deadlock.
// Nil = unlimited growth (default). Safe for concurrent use.
//
// If blocks already exist (budget set after initial growth), their bytes
// are added to the budget counter so accounting stays consistent.
func (m *BufMux) setBudget(cb *combinedBudget) {
	m.mu.Lock()
	old := m.budget
	if old == cb {
		m.mu.Unlock()
		if cb != nil {
			cb.addMember(m)
		}
		return
	}
	m.budget = cb
	if cb != nil {
		for range m.blocks {
			cb.allocated.Add(int64(m.blockBytes()))
		}
	}
	m.mu.Unlock()
	if old != nil {
		old.removeMember(m)
	}
	if cb != nil {
		cb.addMember(m)
	}
}

// Get returns a buffer handle from the lowest block with free buffers.
// If no block has free buffers, a new block is grown (unless at maximum).
// When a shared budget denies growth, idle blocks held by sibling muxes on that
// budget (including a sibling's last idle block) are reclaimed before failing.
// Returns zero-value BufHandle (Buf == nil) when pool is exhausted.
//
// Caller MUST call Return() when done with the buffer to avoid resource
// exhaustion. Every Get() must be paired with exactly one Return().
func (m *BufMux) Get() BufHandle {
	m.mu.Lock()
	if h := m.getLocked(); h.Buf != nil {
		m.mu.Unlock()
		return h
	}
	budget := m.budget
	need := m.blockBytes()
	atMaxBlocks := m.maxBlocks > 0 && len(m.blocks) >= m.maxBlocks
	m.mu.Unlock()

	// refuse-by-default: guards BufMux.getLocked -- a standalone mux without a shared combinedBudget has no sibling pool to reclaim from, so zero BufHandle is the caller's pool-exhausted sentinel.
	if budget == nil {
		return BufHandle{}
	}
	if atMaxBlocks {
		return BufHandle{}
	}
	if budget.reclaimIdleFromSiblings(m, need) == 0 {
		return BufHandle{}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	return m.getLocked()
}

// getLocked allocates from lowest block or grows. Caller must hold mu.
// Lowest-first keeps steady-state traffic in low blocks, letting higher
// blocks drain and become collapse candidates.
func (m *BufMux) getLocked() BufHandle {
	// Walk blocks from lowest to highest looking for a free buffer.
	for i := range m.blocks {
		b := m.blocks[i]
		if idx, buf := b.get(); idx >= 0 {
			return BufHandle{ID: b.id, idx: idx, Buf: buf}
		}
	}

	// No free buffer in any block. Try to grow.
	b := m.growLocked()
	if b == nil {
		return BufHandle{} // exhausted
	}
	idx, buf := b.get()
	if idx < 0 {
		// Should never happen: fresh block has all buffers free.
		return BufHandle{}
	}
	return BufHandle{ID: b.id, idx: idx, Buf: buf}
}

// Return releases a buffer handle back to its origin block.
// The handle's ID routes to the block, idx identifies the slot. O(1).
//
// Must be called exactly once per Get(). Returning a zero-value handle
// (Buf == nil) is a no-op.
func (m *BufMux) Return(h BufHandle) {
	if h.Buf == nil {
		return // zero handle, nothing to return
	}
	m.mu.Lock()
	b := m.blockByID(h.ID)
	if b == nil {
		m.mu.Unlock()
		// Block was already collapsed. This should not happen if
		// callers follow the contract (return before collapse), but
		// defensive: log and discard.
		reportEngineDefect("read buffer owner",
			"Ze could not return a read buffer because its pool had already released the block.")
		fwdLogger().Error("bufmux: return to deleted block", "code", diagnostic.CodeDoctorInternalDefect, "blockID", h.ID)
		return
	}
	b.put(h.idx)
	becameIdle := b.fullyReturned()
	if len(m.blocks) > 1 && becameIdle {
		m.collapseLocked()
	}
	budget := m.budget
	m.mu.Unlock()

	// After the unlock: a woken reader's Get takes mu at once.
	m.freed.signal()
	if becameIdle && budget != nil {
		// A fully-returned block can now be reclaimed by a sibling mux sharing
		// this budget (for example, an idle 64K block yielding to a waiting 4K
		// reader in awaitReadBuffer).
		budget.signalSiblings(m)
	}
}

// Stats returns the total allocated buffer slots and the number currently
// in use across all blocks. Safe for concurrent use (acquires mu).
// The values are a point-in-time snapshot.
func (m *BufMux) Stats() (allocated, inUse int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.blocks {
		allocated += b.total
		inUse += b.total - b.freeCount
	}
	return
}

// lendable reports how many buffers Get could hand out now if none were
// returned: the free slots of every block, plus the slots of the blocks
// growLocked may still add under maxBlocks and the shared budget (including
// fully-returned blocks idle sibling muxes can yield). Session reads and the
// other mux draw on the same slots and budget at once, so the answer sizes a
// burst and promises nothing: Get stays the authority, and a caller still
// handles a nil buffer. Unlimited growth answers math.MaxInt.
// Safe for concurrent use (acquires mu, never nested with sibling mu).
func (m *BufMux) lendable() int {
	m.mu.Lock()
	free := 0
	for _, b := range m.blocks {
		free += b.freeCount
	}
	blocks := math.MaxInt // The blocks growLocked may still add.
	if m.maxBlocks > 0 {
		blocks = max(0, m.maxBlocks-len(m.blocks))
	}
	budget := m.budget
	blockBytes := m.blockBytes()
	blockSize := m.blockSize
	m.mu.Unlock()

	if budget != nil {
		if limit := budget.maxBytes.Load(); limit > 0 {
			reclaimable := budget.reclaimableFromSiblings(m)
			avail := min(limit, max(0, limit-budget.allocatedBytes()+reclaimable))
			// Rounded down: growLocked reserves whole blocks only.
			room := avail / int64(blockBytes)
			blocks = min(blocks, int(room))
		}
	}
	if blocks > (math.MaxInt-free)/blockSize {
		return math.MaxInt
	}
	return free + blocks*blockSize
}

// reclaimIdleBlocks releases fully-returned blocks (including the last block)
// from m back to cb until at least needBytes are freed or no idle block
// remains. Returns the number of bytes released.
func (m *BufMux) reclaimIdleBlocks(cb *combinedBudget, needBytes int) int64 {
	if needBytes <= 0 {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.budget != cb {
		return 0
	}
	var reclaimed int64
	blockBytes := m.blockBytes()
	for i := len(m.blocks) - 1; i >= 0 && reclaimed < int64(needBytes); i-- {
		if !m.blocks[i].fullyReturned() {
			continue
		}
		copy(m.blocks[i:], m.blocks[i+1:])
		last := len(m.blocks) - 1
		m.blocks[last] = nil
		m.blocks = m.blocks[:last]
		cb.releaseBytes(blockBytes)
		reclaimed += int64(blockBytes)
	}
	return reclaimed
}

// idleBlockBytes returns the total bytes held by fully-returned blocks in m
// while m belongs to cb.
func (m *BufMux) idleBlockBytes(cb *combinedBudget) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.budget != cb {
		return 0
	}
	var idle int64
	blockBytes := int64(m.blockBytes())
	for _, b := range m.blocks {
		if b.fullyReturned() {
			idle += blockBytes
		}
	}
	return idle
}

// blockBytes returns the byte size of one block (blockSize * bufSize).
func (m *BufMux) blockBytes() int {
	return m.blockSize * m.bufSize
}

// growLocked allocates a new block. Returns nil if at maximum or if
// the budget denies. Caller holds mu.
func (m *BufMux) growLocked() *bufBlock {
	if m.maxBlocks > 0 && len(m.blocks) >= m.maxBlocks {
		return nil
	}
	if m.budget != nil && !m.budget.tryReserve(m.blockBytes()) {
		return nil
	}
	b := newBufBlock(m.nextID, m.bufSize, m.blockSize)
	m.blocks = append(m.blocks, b)
	m.nextID++
	return b
}

// collapseLocked deletes the highest block if fully returned and the
// block below has >=50% free. Cascades downward.
// Caller must hold mu.
func (m *BufMux) collapseLocked() {
	for len(m.blocks) > 1 {
		highest := m.blocks[len(m.blocks)-1]
		below := m.blocks[len(m.blocks)-2]

		if !highest.fullyReturned() {
			return
		}
		if below.freeRatio() < 0.5 {
			return
		}

		// Delete highest: nil the tail slot before trimming so the slice's
		// backing array does not pin the removed block in memory.
		last := len(m.blocks) - 1
		m.blocks[last] = nil
		m.blocks = m.blocks[:last]
		if m.budget != nil {
			m.budget.releaseBytes(m.blockBytes())
		}
	}
}

// tryCollapse runs a collapse check on the block list. Called by probedPool
// on a traffic-driven interval to reclaim fully-returned overflow blocks.
func (m *BufMux) tryCollapse() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.collapseLocked()
}

// blockByID finds a block by its ID. Returns nil if not found.
// Caller must hold mu.
func (m *BufMux) blockByID(id uint32) *bufBlock {
	for _, b := range m.blocks {
		if b.id == id {
			return b
		}
	}
	return nil
}

// blockCount returns the number of active blocks (for testing).
func (m *BufMux) blockCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.blocks)
}

// probedPool wraps a BufMux and fires a probe callback on every Get().
// The wrapper is a pure trigger — it holds no counter or interval. The
// probe target (overflow pool) owns the counter and decides when to act.
// This uses regular network I/O as an implicit clock instead of a timer.
type probedPool struct {
	mux   *BufMux
	probe func() // called on every Get(); nil = no-op
}

// newProbedPool creates a buffer multiplexer wrapper. The probe callback
// is not set — call SetProbe to wire monitoring.
func newProbedPool(bufSize, blockSize int) *probedPool {
	return &probedPool{
		mux: newBufMux(bufSize, blockSize),
	}
}

// Get returns a buffer handle from the underlying BufMux.
// Fires the probe callback on every call — the probe target decides
// whether to act (counter and interval are the target's responsibility).
func (p *probedPool) Get() BufHandle {
	if p.probe != nil {
		p.probe()
	}
	return p.mux.Get()
}

// Return releases a buffer handle back to the underlying BufMux.
func (p *probedPool) Return(h BufHandle) {
	p.mux.Return(h)
}

// freed returns the channel the next Return to this pool closes. Take it
// before retrying Get (bufWake).
func (p *probedPool) freed() <-chan struct{} {
	return p.mux.freed.wait()
}

// setProbe sets the function fired on every Get(). The probe target owns
// the counter and decides when to check. Must be called before concurrent use.
func (p *probedPool) setProbe(fn func()) {
	p.probe = fn
}

// addProbe chains an additional probe callback. The new probe fires after
// any existing probe on every Get(). Use this to add overflow/backpressure
// monitoring without replacing the collapse probe.
// Must be called before concurrent use.
func (p *probedPool) addProbe(fn func()) {
	old := p.probe
	if old == nil {
		p.probe = fn
	} else {
		p.probe = func() { old(); fn() }
	}
}

// Stats returns (allocated, inUse) buffer slot counts from the underlying BufMux.
func (p *probedPool) Stats() (allocated, inUse int) {
	return p.mux.Stats()
}

// lendable reports how many buffers the underlying BufMux could lend now.
func (p *probedPool) lendable() int {
	return p.mux.lendable()
}

// setBudget sets the shared budget on the underlying BufMux.
// Must be called before concurrent use.
func (p *probedPool) setBudget(cb *combinedBudget) {
	p.mux.setBudget(cb)
}

// tryCollapse triggers a collapse check on the underlying BufMux.
func (p *probedPool) tryCollapse() {
	p.mux.tryCollapse()
}

// blockCount returns the number of active blocks (for testing).
func (p *probedPool) blockCount() int {
	return p.mux.blockCount()
}

// combinedMuxStats returns total allocated and in-use byte counts across two BufMux instances.
// Used for shared memory budget decisions (AC-27).
func combinedMuxStats(a, b *BufMux) (totalBytes, usedBytes int64) {
	aAlloc, aUsed := a.Stats()
	bAlloc, bUsed := b.Stats()
	totalBytes = int64(aAlloc)*int64(a.bufSize) + int64(bAlloc)*int64(b.bufSize)
	usedBytes = int64(aUsed)*int64(a.bufSize) + int64(bUsed)*int64(b.bufSize)
	return
}

// combinedMuxUsedRatio returns the fraction of allocated bytes in use across
// two BufMux instances (0.0 to 1.0). Returns 0.0 if nothing is allocated.
// Clamped to 1.0 because the two Stats() calls are not atomic — transient
// inconsistency can produce used > total.
func combinedMuxUsedRatio(a, b *BufMux) float64 {
	total, used := combinedMuxStats(a, b)
	if total == 0 {
		return 0.0
	}
	return min(float64(used)/float64(total), 1.0)
}

// MixedBufMux is a shared overflow pool backed by a single pool of 64K blocks.
//
// Three-level slicing from contiguous chunk allocations:
//  1. Chunk level: make([]byte, N*64K) -- amortized allocation, one per growth event
//  2. Block level: 64K slice into a chunk, tracked by overflowBlock
//  3. Slice level: 16 x 4K slices within a subdivided block
//
// Each block can be used in one of two modes:
//   - Whole: the entire 64K is handed out as one buffer (ExtMsg peers).
//   - Subdivided: split into 16 x 4K slices, each handed out individually.
//     When all 16 slices return, the block goes back to the free list.
//
// A block returned to the free list can be reused for either mode next time.
// This avoids partitioning memory between 4K and 64K request paths.
//
// Block ID = slot index in the blocks slice. Slots are never moved or swapped.
// Collapsed blocks are nil'd (tombstoned) and their indices are reused on
// growth. The slice only grows up to maxBlocks and never shrinks. At 50K
// blocks the overhead is 400KB -- negligible next to GB of backing memory.
//
// Budget bounds total live blocks (non-nil entries). The congestion controller
// polls UsedRatio() = liveBlocks / maxBlocks for graduated backpressure
// (80% denial, 95% teardown). Get returns nil when at max capacity.
//
// Thread-safe. All methods may be called from any goroutine.
type MixedBufMux struct {
	mu         sync.Mutex
	blocks     []*overflowBlock // indexed by block ID; nil = collapsed slot
	active     map[uint32]bool  // block IDs with outstanding handles
	free       []uint32         // block IDs available for reuse (non-nil, no handles out)
	tombstones []uint32         // nil'd slot indices, reusable on next chunk growth
	liveBlocks int              // count of non-nil entries in blocks (active + free)
	maxBlocks  int              // hard ceiling (0 = unlimited)
	minBlocks  int              // floor: never collapse below this
	subdiv     *overflowBlock   // current subdivided block with free slices (fast path)
	// No chunks slice. Each overflowBlock.backing is a slice into its chunk's
	// underlying array. Go GC keeps the array alive as long as any slice
	// references it. When all blocks in a chunk are tombstoned (nil'd), no
	// slices remain and the array is collected.
}

// overflowBlockSize is the backing size for each block (64K).
const overflowBlockSize = 65536

// overflowSliceCount is the number of 4K slices per subdivided block.
// 65536 / 4096 = 16.
const overflowSliceCount = 16

// overflowChunkBlocks is the number of blocks per chunk allocation.
// Each chunk = 16 x 64K = 1MB. Amortizes make() calls.
const overflowChunkBlocks = 16

// overflowBlock tracks one 64K region within a chunk.
type overflowBlock struct {
	backing []byte // 64K slice into parent chunk
	id      uint32 // stable: slot index in MixedBufMux.blocks, never changes

	// Mode: whole = entire block handed out as one handle.
	// When false and sliceOut > 0, block is subdivided with slices out.
	// A free block has whole=false, sliceOut=0.
	whole bool

	// Subdivision tracking (bitmask for O(1) free-slot finding).
	sliceFree uint16 // bit i set = slice i is free (0-15)
	sliceOut  int    // count of slices currently handed out
}

// initSubdivided prepares the block for 4K slice mode. All 16 slices free.
func (b *overflowBlock) initSubdivided() {
	b.whole = false
	b.sliceFree = 0xFFFF // all 16 bits set
	b.sliceOut = 0
}

// getSlice takes a 4K slice. Returns slice index and buffer, or -1, nil if none free.
func (b *overflowBlock) getSlice() (int, []byte) {
	if b.sliceFree == 0 {
		return -1, nil
	}
	// Find lowest set bit.
	idx := 0
	mask := b.sliceFree
	for mask&1 == 0 {
		idx++
		mask >>= 1
	}
	b.sliceFree &^= 1 << uint(idx)
	b.sliceOut++
	off := idx * message.MaxMsgLen
	return idx, b.backing[off : off+message.MaxMsgLen]
}

// putSlice returns a 4K slice. Returns true if all 16 slices are now back.
func (b *overflowBlock) putSlice(idx int) bool {
	if idx < 0 || idx >= overflowSliceCount {
		reportEngineDefect("overflow buffer index",
			"Ze could not release an overflow buffer because its index is outside the block.")
		fwdLogger().Error("overflowblock: invalid slice index", "code", diagnostic.CodeDoctorInternalDefect, "idx", idx, "blockID", b.id)
		return false
	}
	bit := uint16(1) << uint(idx)
	if b.sliceFree&bit != 0 {
		reportEngineDefect("overflow buffer double return",
			"Ze tried to release the same overflow buffer twice. The pool ignored the second return.")
		fwdLogger().Error("overflowblock: double return on slice", "code", diagnostic.CodeDoctorInternalDefect, "idx", idx, "blockID", b.id)
		return false
	}
	b.sliceFree |= bit
	b.sliceOut--
	return b.sliceOut == 0
}

// newMixedBufMux creates a mixed-size overflow pool. Starts with zero blocks.
// Call SetByteBudget to set the max block count (maxBytes / 64K).
func newMixedBufMux() *MixedBufMux {
	return &MixedBufMux{
		active: make(map[uint32]bool),
	}
}

// setByteBudget sets the byte budget by converting to a max block count.
// maxBlocks = maxBytes / 64K. 0 = unlimited.
func (m *MixedBufMux) setByteBudget(maxBytes int64) {
	m.mu.Lock()
	if maxBytes <= 0 {
		m.maxBlocks = 0
	} else {
		m.maxBlocks = max(int(maxBytes/overflowBlockSize), 1)
	}
	m.mu.Unlock()
}

// byteBudget returns the current byte budget (maxBlocks * 64K). 0 = unlimited.
func (m *MixedBufMux) byteBudget() int64 {
	m.mu.Lock()
	n := m.maxBlocks
	m.mu.Unlock()
	if n <= 0 {
		return 0
	}
	return int64(n) * overflowBlockSize
}

// get4K returns a 4096-byte buffer from a subdivided 64K block.
// Fast path: reuses the current subdivided block. Slow path: finds another
// or acquires a new block. Returns zero BufHandle when at capacity.
func (m *MixedBufMux) get4K() BufHandle {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Fast path: current subdivided block has free slices.
	if m.subdiv != nil && m.subdiv.sliceFree != 0 {
		idx, buf := m.subdiv.getSlice()
		if idx >= 0 {
			return BufHandle{ID: m.subdiv.id, idx: idx, Buf: buf}
		}
	}
	m.subdiv = nil

	// Slow path: find another active subdivided block with free slices.
	for id := range m.active {
		b := m.blocks[id]
		if b.whole || b.sliceFree == 0 {
			continue
		}
		m.subdiv = b
		idx, buf := b.getSlice()
		if idx >= 0 {
			return BufHandle{ID: b.id, idx: idx, Buf: buf}
		}
	}

	// Acquire a new block and subdivide.
	b := m.acquireBlockLocked()
	if b == nil {
		return BufHandle{} // at capacity
	}
	b.initSubdivided()
	m.active[b.id] = true
	m.subdiv = b
	idx, buf := b.getSlice()
	return BufHandle{ID: b.id, idx: idx, Buf: buf}
}

// get64K returns a 65535-byte buffer (one whole 64K block).
// Takes a free block or grows the pool. Returns zero BufHandle when at capacity.
func (m *MixedBufMux) get64K() BufHandle {
	m.mu.Lock()
	defer m.mu.Unlock()

	b := m.acquireBlockLocked()
	if b == nil {
		return BufHandle{} // at capacity
	}
	b.whole = true
	m.active[b.id] = true
	return BufHandle{ID: b.id, idx: 0, Buf: b.backing[:message.ExtMsgLen]}
}

// Return releases a buffer handle back to the pool. Routes by block mode
// (whole vs subdivided), not by buffer length. Whole blocks go to the free
// list immediately. Subdivided blocks go to the free list when all 16 slices return.
func (m *MixedBufMux) Return(h BufHandle) {
	if h.Buf == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if int(h.ID) >= len(m.blocks) || m.blocks[h.ID] == nil {
		reportEngineDefect("missing overflow block",
			"Ze could not return an overflow buffer because its block is missing.")
		fwdLogger().Error("mixedbuf: return to unknown block", "code", diagnostic.CodeDoctorInternalDefect, "blockID", h.ID)
		return
	}
	if !m.active[h.ID] {
		reportEngineDefect("inactive overflow block",
			"Ze could not return an overflow buffer because its block is no longer active.")
		fwdLogger().Error("mixedbuf: return to non-active block", "code", diagnostic.CodeDoctorInternalDefect, "blockID", h.ID)
		return
	}
	b := m.blocks[h.ID]

	if b.whole {
		b.whole = false
		delete(m.active, b.id)
		m.free = append(m.free, b.id)
		return
	}

	allBack := b.putSlice(h.idx)
	if allBack {
		if m.subdiv == b {
			m.subdiv = nil
		}
		delete(m.active, b.id)
		m.free = append(m.free, b.id)
	}
}

// Stats returns total allocated bytes and in-use bytes.
// Total = live blocks (active + free) * 64K. Used = active blocks * 64K.
func (m *MixedBufMux) Stats() (totalBytes, usedBytes int64) {
	m.mu.Lock()
	total := int64(m.liveBlocks) * overflowBlockSize
	used := int64(len(m.active)) * overflowBlockSize
	m.mu.Unlock()
	return total, used
}

// usedRatio returns liveBlocks / maxBlocks (0.0 to 1.0).
// This reflects real memory pressure -- live blocks (active + free, all
// holding backing memory) against the hard ceiling. The congestion
// controller uses this for 80% denial and 95% teardown. Returns 0.0
// when unlimited.
func (m *MixedBufMux) usedRatio() float64 {
	m.mu.Lock()
	maxB := m.maxBlocks
	live := m.liveBlocks
	m.mu.Unlock()
	if maxB <= 0 {
		return 0.0
	}
	return min(float64(live)/float64(maxB), 1.0)
}

// tryCollapse nils free blocks above minBlocks, returning their slot indices
// to the tombstone list for reuse on next growth. Nil'ing a block drops its
// backing slice reference. When all blocks from a chunk are nil'd, no slices
// pin the chunk's underlying array and GC collects it.
// Called on a traffic-driven interval.
func (m *MixedBufMux) tryCollapse() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for len(m.free) > 0 && m.liveBlocks > m.minBlocks {
		id := m.free[len(m.free)-1]
		m.free = m.free[:len(m.free)-1]
		m.blocks[id] = nil // tombstone: backing unreferenced
		m.tombstones = append(m.tombstones, id)
		m.liveBlocks--
	}
}

// blockCount returns the number of active blocks (with outstanding handles).
func (m *MixedBufMux) blockCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

// acquireBlockLocked returns a free block or grows the pool.
// Returns nil if at max capacity. Caller must hold mu.
//
// Hot path (free list non-empty): zero allocations -- returns a pre-existing block.
// Cold path (growth): two make() calls amortized over N blocks:
//   - make([]byte, N*64K) for buffer backing memory
//   - make([]overflowBlock, N) for block metadata
//
// All per-block work is slicing into these arrays, no per-block heap allocation.
func (m *MixedBufMux) acquireBlockLocked() *overflowBlock {
	// Hot path: reuse a free block. Zero allocations.
	if len(m.free) > 0 {
		id := m.free[len(m.free)-1]
		m.free = m.free[:len(m.free)-1]
		return m.blocks[id]
	}

	// Check budget before growing.
	if m.maxBlocks > 0 && m.liveBlocks >= m.maxBlocks {
		return nil
	}

	// Cold path: grow a chunk of N blocks with two allocations.
	needed := overflowChunkBlocks
	if m.maxBlocks > 0 {
		remaining := m.maxBlocks - m.liveBlocks
		if needed > remaining {
			needed = remaining
		}
	}
	if needed <= 0 {
		return nil
	}

	backing := make([]byte, needed*overflowBlockSize) // one allocation: buffer memory
	meta := make([]overflowBlock, needed)             // one allocation: block metadata

	// Wire each block: slice into backing array, assign stable ID.
	// No per-block heap allocation -- meta[i] is in the contiguous array.
	for i := range needed {
		b := &meta[i]
		b.backing = backing[i*overflowBlockSize : (i+1)*overflowBlockSize]

		var id uint32
		if len(m.tombstones) > 0 {
			id = m.tombstones[len(m.tombstones)-1]
			m.tombstones = m.tombstones[:len(m.tombstones)-1]
		} else {
			id = uint32(len(m.blocks))
			m.blocks = append(m.blocks, nil)
		}
		b.id = id
		m.blocks[id] = b
		m.liveBlocks++
		if i > 0 {
			m.free = append(m.free, id)
		}
	}
	return &meta[0]
}

// withCollapseProbe wires a traffic-driven collapse probe to a pool.
// The counter lives in the closure — it belongs to the probe target
// (overflow pool), not to the wrapper. When the overflow pool type is
// built, the counter will move there.
func withCollapseProbe(pp *probedPool, interval int) *probedPool {
	var count atomic.Int64
	every := int64(interval)
	pp.setProbe(func() {
		if n := count.Add(1); n%every == 0 {
			pp.tryCollapse()
		}
	})
	return pp
}
