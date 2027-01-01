// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB route batching and lock-free reload
// Overview: fibvpp.go -- fibVPP.run drives the batcher and dispatches chunks through processEvent
//
// routeBatcher coalesces incoming (system-rib, best-change) updates by
// (routeTable, prefix) while preserving first-seen slot order, and serves
// bounded chunks of at most batch-size entries per f.mu lock acquisition.
// Live config changes update atomicBatchConfig outside fibMu and wake the
// writer's existing fibVPP.run goroutine without starting any extra goroutine.
package fibvpp

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

const (
	defaultBatchSize       uint16 = 256
	minBatchSize           uint16 = 1
	maxBatchSize           uint16 = 65535
	defaultBatchIntervalMs uint16 = 10
	minBatchIntervalMs     uint16 = 1
	maxBatchIntervalMs     uint16 = 60000

	// batchCompactMinHead is the consumed prefix length at which drainChunk
	// compacts slots in place to keep amortized cost O(1) without retaining
	// stale backing arrays during large replays.
	batchCompactMinHead = 4096
)

// batchConfig holds the live-reloadable route batching thresholds.
type batchConfig struct {
	size       uint16
	intervalMs uint16
}

func defaultBatchConfig() batchConfig {
	return batchConfig{
		size:       defaultBatchSize,
		intervalMs: defaultBatchIntervalMs,
	}
}

// atomicBatchConfig stores batchConfig in one atomic.Uint32 so live config
// apply and rollback never acquire fibMu or f.mu. Safe for concurrent use.
type atomicBatchConfig struct {
	packed atomic.Uint32
}

func newAtomicBatchConfig(cfg batchConfig) *atomicBatchConfig {
	a := &atomicBatchConfig{}
	a.store(cfg)
	return a
}

func (a *atomicBatchConfig) store(cfg batchConfig) {
	a.packed.Store(uint32(cfg.size)<<16 | uint32(cfg.intervalMs))
}

func (a *atomicBatchConfig) load() batchConfig {
	v := a.packed.Load()
	return batchConfig{
		size:       uint16(v >> 16),    //nolint:gosec // high 16 bits hold size
		intervalMs: uint16(v & 0xFFFF), //nolint:gosec // low 16 bits hold intervalMs
	}
}

// batchSlot is one queued entry in routeBatcher. Entries with a valid prefix
// and nonzero route table set keyed = true so repeated updates coalesce in
// place; invalid-prefix or zero-table entries stay unkeyed so refusal logging
// is preserved in arrival order.
type batchSlot struct {
	key    routeTableKey
	keyed  bool
	change incomingChange
}

// routeBatcher coalesces incoming route changes and yields bounded chunks to
// fibVPP.run. Safe for concurrent use: mu is a leaf lock never held across
// f.mu or VPP I/O.
type routeBatcher struct {
	cfg    *atomicBatchConfig
	wakeup chan struct{}

	mu       sync.Mutex
	slots    []batchSlot
	head     int
	index    map[routeTableKey]int
	firstAt  time.Time
	draining bool
	closed   bool
}

func newRouteBatcher(cfg *atomicBatchConfig) *routeBatcher {
	return &routeBatcher{
		cfg:    cfg,
		wakeup: make(chan struct{}, 1),
		index:  make(map[routeTableKey]int),
	}
}

func (b *routeBatcher) config() batchConfig {
	return b.cfg.load()
}

// notifyConfig wakes fibVPP.run non-blockingly after a live config change.
func (b *routeBatcher) notifyConfig() {
	b.notify()
}

func (b *routeBatcher) notify() {
	select {
	case b.wakeup <- struct{}{}:
	default:
	}
}

func (b *routeBatcher) lenLocked() int {
	return len(b.slots) - b.head
}

// state returns the number of queued entries and when the oldest unemptied
// entry arrived.
func (b *routeBatcher) state() (int, time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lenLocked(), b.firstAt
}

// busy reports whether a route waits to be sent to VPP or is being sent. A writer
// without a batcher sends each route as it comes.
func (b *routeBatcher) busy() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.draining || b.lenLocked() > 0
}

// enqueueOrDirect either authorizes the caller to dispatch changes directly
// (when batch-size is 1 and nothing is queued or in flight) or appends and
// coalesces changes into the queue and wakes fibVPP.run.
func (b *routeBatcher) enqueueOrDirect(changes []incomingChange) bool {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return false
	}
	if b.cfg.load().size == 1 && b.lenLocked() == 0 && !b.draining {
		b.mu.Unlock()
		return true
	}
	if b.lenLocked() == 0 {
		b.firstAt = time.Now()
	}
	for i := range changes {
		b.enqueueOneLocked(&changes[i])
	}
	b.mu.Unlock()
	b.notify()
	return false
}

func (b *routeBatcher) enqueueOneLocked(change *incomingChange) {
	if !change.Prefix.IsValid() {
		b.slots = append(b.slots, batchSlot{change: *change})
		return
	}
	if change.TableID == 0 {
		b.slots = append(b.slots, batchSlot{change: *change})
		return
	}
	key := routeTableKey{prefix: change.Prefix.Masked(), table: change.TableID}
	if pos, exists := b.index[key]; exists {
		b.slots[pos].change = coalesceChange(&b.slots[pos].change, change)
		return
	}
	b.index[key] = len(b.slots)
	b.slots = append(b.slots, batchSlot{key: key, keyed: true, change: *change})
}

// coalesceChange merges next into prev for the same (routeTable, prefix) slot,
// keeping the slot's first-seen position in the queue.
func coalesceChange(prev, next *incomingChange) incomingChange {
	switch next.Action.Verb() {
	case routeaction.VerbSkip:
		// Never clobber an existing queued mutation with an unspecified action.
		return *prev
	case routeaction.VerbInstall:
		return *next
	case routeaction.VerbReplace:
		merged := *next
		if prev.Action.Verb() == routeaction.VerbInstall {
			merged.Action = routeaction.Add
		}
		return merged
	case routeaction.VerbRemove:
		// Keep Remove rather than dropping Install+Remove to a no-op: an
		// earlier flushed chunk may hold the route in VPP or a former main
		// table may still hold SRv6 steering.
		return *next
	default:
		panic("BUG: invalid normalized route verb")
	}
}

// drainChunk removes up to max entries from the front of the queue in FIFO
// order and marks a chunk as in flight until finishChunk is called. Caller
// MUST call finishChunk after processEvent returns whenever drainChunk returns
// a non-empty slice.
func (b *routeBatcher) drainChunk(maxCount int) []incomingChange {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	avail := b.lenLocked()
	if avail == 0 {
		return nil
	}
	if maxCount <= 0 {
		return nil
	}
	n := min(maxCount, avail)
	chunk := make([]incomingChange, n)
	for i := range n {
		slot := b.slots[b.head+i]
		chunk[i] = slot.change
		if slot.keyed {
			delete(b.index, slot.key)
		}
		b.slots[b.head+i] = batchSlot{}
	}
	b.head += n
	b.draining = true
	if b.head == len(b.slots) {
		b.slots = nil
		b.head = 0
		b.firstAt = time.Time{}
		return chunk
	}
	if b.head >= batchCompactMinHead && b.head*2 >= len(b.slots) {
		rem := len(b.slots) - b.head
		copy(b.slots, b.slots[b.head:])
		clear(b.slots[rem:])
		b.slots = b.slots[:rem]
		b.head = 0
		for i := range b.slots {
			if b.slots[i].keyed {
				b.index[b.slots[i].key] = i
			}
		}
	}
	return chunk
}

// finishChunk clears the in-flight marker set by drainChunk. MUST be called
// after processEvent returns for every non-empty chunk returned by drainChunk.
func (b *routeBatcher) finishChunk() {
	b.mu.Lock()
	b.draining = false
	b.mu.Unlock()
}

// purgeTable drops every queued unsent entry targeting routeTable so pending
// installs for a retiring network instance cannot flush after pre-teardown.
func (b *routeBatcher) purgeTable(routeTable uint32) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	if b.head >= len(b.slots) {
		return
	}
	kept := b.slots[:b.head]
	for i := b.head; i < len(b.slots); i++ {
		slot := b.slots[i]
		if slot.change.TableID == routeTable {
			if slot.keyed {
				delete(b.index, slot.key)
			}
			continue
		}
		if slot.keyed {
			b.index[slot.key] = len(kept)
		}
		kept = append(kept, slot)
	}
	clear(b.slots[len(kept):])
	b.slots = kept
	if b.head == len(b.slots) {
		b.slots = nil
		b.head = 0
		b.firstAt = time.Time{}
	}
}

// discard closes the batcher and frees any queued unsent entries immediately
// on writer retirement or context cancellation.
func (b *routeBatcher) discard() {
	b.mu.Lock()
	b.closed = true
	b.slots = nil
	b.head = 0
	b.index = nil
	b.firstAt = time.Time{}
	b.draining = false
	b.mu.Unlock()
}
