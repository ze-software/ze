// Design: docs/architecture/core-design.md — recent UPDATE cache
// Overview: reactor.go — BGP reactor event loop and peer management
// Related: received_update.go — ReceivedUpdate stored in cache

package reactor

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/seqmap"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// ErrUpdateExpired is returned when an update-id is expired or not found.
var ErrUpdateExpired = errors.New("update-id expired or not found")

// cacheLogger returns the lazy logger for cache warnings.
var cacheLogger = slogutil.LazyLoggerWithDesc("bgp.cache", "BGP UPDATE cache gap-based eviction")

// defaultSafetyValveDuration is the maximum time an entry with consumers > 0
// can remain in the cache after being passed over (a later entry is fully acked).
// Detects crashed or stuck plugins without penalizing slow-but-correct processing.
// Configurable per-cache via SetSafetyValveDuration(); overridable at startup
// via the ZE_CACHE_SAFETY_VALVE environment variable.
const defaultSafetyValveDuration = 5 * time.Minute

// gapScanInterval controls how often the background gap-based safety valve scan runs.
// The scan only matters for fault detection — normal eviction is immediate via Ack().
const gapScanInterval = 30 * time.Second

// defaultPressureValveDuration is the shortened safety-valve duration applied to
// already-passed-over (gap-evictable) entries while the shared read-buffer pool is
// under pressure (utilization >= the configured high-water mark). It reclaims pinned
// read buffers sooner than the 5-minute safety valve without ever touching frontier
// entries. Configurable via SetPressureValve(); overridable at startup via the
// ze.cache.pressure.valve environment variable. Only takes effect when the high-water
// mark is configured (> 0); high-water 0 disables load-aware reclamation entirely.
const defaultPressureValveDuration = 30 * time.Second

// warnInterval controls how often the soft-limit warning is logged.
const warnInterval = 30 * time.Second

// RecentUpdateCache stores recently received UPDATEs for efficient forwarding.
// Thread-safe for concurrent Add/Get/Ack operations.
//
// Design (Phase 2 — mandatory consumer acknowledgment):
//   - Count-based tracking: entries track pending consumer count (not names)
//   - Mandatory ack: every cache-consumer plugin MUST forward or release each update
//   - FIFO ordering: plugin acks must follow receive order (implicit cumulative ack)
//   - Immediate eviction: when all consumers ack, entry evicted in O(1)
//   - Gap-based safety valve: background goroutine force-evicts stalled entries
//     after safetyValveDuration (crashed plugin detection)
//   - Soft max-entries: warns when exceeding limit but never rejects
//   - No TTL: entries never expire based on time alone
//
// Lifecycle:
//  1. Start() launches background gap scan goroutine
//  2. Add() inserts entry with pending=true, pendingConsumers=0
//  3. Activate(id, count) sets pendingConsumers from delivery count, clears pending
//  4. Each consumer calls Get() to read, then Ack(id, plugin) when done
//  5. When all consumers ack: entry evicted immediately, buffer returned to pool
//  6. Background goroutine force-evicts stalled entries (crashed plugin protection)
//  7. Stop() shuts down background goroutine
type RecentUpdateCache struct {
	recipients   cacheRecipientIndex
	lastEviction cacheEviction
	mu           sync.RWMutex
	clock        clock.Clock
	entries      *seqmap.Map[uint64, *cacheEntry]
	maxEntries   int           // Soft limit — warns but never rejects
	safetyValve  time.Duration // Per-cache safety valve duration
	lastWarnTime time.Time     // Rate-limits soft-limit warnings

	// Load-aware reclamation (pressure valve). When the shared read-buffer pool is
	// under pressure (pressureSource() >= pressureHighWater and pressureHighWater > 0),
	// runGapScan applies pressureValve in place of safetyValve when testing entries
	// for gap eviction. This shortens only the *timing* of reclamation for entries
	// that are already gap-evictable (passed over); the eviction *criteria*
	// (isGapEvictable) are unchanged, so frontier entries are never affected.
	// pressureHighWater == 0 disables the feature (default), preserving legacy behavior.
	pressureSource    func() float64 // 0.0..1.0 pool utilization; default combinedBufMuxUsedRatio
	pressureHighWater float64        // 0 = feature disabled (default); else 0.0..1.0 threshold
	pressureValve     time.Duration  // Shortened valve applied under pressure

	// Per-plugin FIFO tracking: last acked message ID per plugin.
	// Acks for IDs <= this value are silently accepted as no-ops
	// (already handled by a previous cumulative ack).
	// Initialized by RegisterConsumer() to highestAddedID at registration time.
	pluginLastAck map[string]uint64

	// Highest message ID that was fully acked and evicted.
	// Used for gap detection: if an older entry still has consumers but
	// highestFullyAcked is higher, the entry has been "passed over."
	highestFullyAcked uint64

	// Highest message ID ever passed to Add().
	// Used by RegisterConsumer() to initialize pluginLastAck so that
	// implicit acks never touch pre-registration entries.
	highestAddedID uint64

	// consumerFloor is highestAddedID at the moment each consumer registered:
	// the highest id it was never given. pluginLastAck starts there too, but an
	// unordered consumer's acks move that value, so the floor is kept apart.
	// UnregisterConsumer needs it to leave pre-registration entries alone.
	consumerFloor map[string]uint64

	// unorderedBit holds one row per consumer that processes entries out of
	// global message ID order (per-source-peer workers in bgp-rs). PRESENCE is
	// what marks a consumer unordered, so Ack answers "unordered?" and "which
	// bit?" in one map lookup on the hot path.
	//
	// For these consumers Ack() uses per-entry semantics: no cumulative ack
	// loop, and id <= lastAck acks are not skipped. The value is that consumer's
	// bit in cacheEntry.ackedUnordered, which is how UnregisterConsumer tells an
	// entry the consumer already acked from one it still owes. lastAck cannot
	// answer that here, and decrementing an already-acked entry a second time
	// evicts it under a consumer that has NOT acked it: that consumer's later
	// forward then finds nothing and the UPDATE is lost. A zero value means no
	// bit was available (more than 32 unordered consumers), and
	// UnregisterConsumer then leaves the entries to the safety valve rather than
	// risking the double decrement.
	unorderedBit map[string]uint32

	// Background gap scan lifecycle.
	stopCh       chan struct{}
	closeOnce    sync.Once
	scanInterval time.Duration // Defaults to gapScanInterval; overridable for tests
}

// setConsumerUnordered marks a registered consumer as non-FIFO (unordered).
// Unordered consumers use per-entry acking: no cumulative ack loop,
// and id <= lastAck acks are not skipped. This is required for consumers
// like bgp-rs that process entries out of global message ID order
// (e.g., per-source-peer worker pools).
func (c *RecentUpdateCache) setConsumerUnordered(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.assignUnorderedBitLocked(name)
}

// assignUnorderedBitLocked marks name unordered and gives it the lowest bit no
// other unordered consumer holds. When all 32 bits are taken the row is still
// written, with a zero bit: presence is what Ack reads to pick the per-entry
// path, and a consumer silently downgraded to cumulative acking is the very
// defect this tracking exists to prevent. Zero costs the unregister walk
// instead; see unorderedBit.
// Must be called with c.mu held.
func (c *RecentUpdateCache) assignUnorderedBitLocked(name string) {
	if c.unorderedBit == nil {
		c.unorderedBit = make(map[string]uint32, 4)
	}
	if _, ok := c.unorderedBit[name]; ok {
		return
	}
	var taken uint32
	for _, b := range c.unorderedBit {
		taken |= b
	}
	for i := range 32 {
		bit := uint32(1) << uint(i)
		if taken&bit == 0 {
			c.unorderedBit[name] = bit
			return
		}
	}
	c.unorderedBit[name] = 0
	cacheLogger().Error("no ack-tracking bit left for an unordered cache consumer; "+
		"its entries will wait for the safety valve when it unregisters",
		"code", codeDoctorBGPCacheAckTracking, "fix", fixCachePressure, "plugin", name, "limit", 32)
}

// cacheEntry wraps an update with consumer tracking.
type cacheEntry struct {
	owedNames        uint64 // inline slots for the first 64 registered consumers
	update           *ReceivedUpdate
	pending          bool         // True between Add() and Activate(); not evictable
	aborted          bool         // Lookup is closed; existing retains still own its bytes.
	retainedAt       time.Time    // When consumers first became > 0 (for safety valve)
	pendingConsumers int          // How many plugin acks are still needed
	earlyAckCount    int          // Acks received before Activate() (fast plugin race)
	retainCount      atomic.Int32 // API-level retains; atomic for lock-free Decrement fast path

	// ackedUnordered carries one bit per unordered consumer that has acked this
	// entry (RecentUpdateCache.unorderedBit). Only UnregisterConsumer reads it.
	ackedUnordered uint32
}

// totalConsumers returns the total number of active consumers (plugin + API retain).
// Must be called with c.mu held (reads pendingConsumers).
func (e *cacheEntry) totalConsumers() int {
	return e.pendingConsumers + int(e.retainCount.Load())
}

// isGapEvictable reports whether this entry should be force-evicted by the safety valve.
// An entry is gap-evictable when:
//  1. Not pending (activation complete)
//  2. Has consumers (otherwise it would already be evicted)
//  3. A later entry has been fully acked (gap detected)
//  4. The entry has been retained longer than safetyValveDuration
//
// Entries at the processing frontier (no later entry fully acked) are never
// timed out — they represent slow-but-correct processing.
func (e *cacheEntry) isGapEvictable(now time.Time, entryID, highestFullyAcked uint64, valve time.Duration) bool {
	if e.pending {
		return false
	}
	if e.aborted {
		return false // An active writer owns these bytes until its final Release.
	}
	if e.totalConsumers() <= 0 {
		return false // Zero consumers — would be evicted normally
	}
	if highestFullyAcked <= entryID {
		return false // No later entry fully acked — at the frontier
	}
	if e.retainedAt.IsZero() {
		return false
	}
	return now.Sub(e.retainedAt) > valve
}

// newRecentUpdateCache creates a cache with the given soft max size.
// maxEntries: soft limit — warns when exceeded but never rejects (0 = unlimited).
// Call Start() to launch the background gap scan goroutine.
func newRecentUpdateCache(maxEntries int) *RecentUpdateCache {
	return &RecentUpdateCache{
		clock:          clock.RealClock{},
		entries:        seqmap.New[uint64, *cacheEntry](),
		maxEntries:     maxEntries,
		safetyValve:    defaultSafetyValveDuration,
		pluginLastAck:  make(map[string]uint64),
		pressureSource: combinedBufMuxUsedRatio,
		pressureValve:  defaultPressureValveDuration,
		// pressureHighWater defaults to 0 = load-aware reclamation disabled.
	}
}

// Start launches the background gap scan goroutine.
// Must be called before the cache receives traffic. Safe to omit in tests
// that don't need background scanning (Stop is still safe to call).
func (c *RecentUpdateCache) Start() {
	c.stopCh = make(chan struct{})
	c.closeOnce = sync.Once{}
	interval := c.scanInterval
	if interval == 0 {
		interval = gapScanInterval
	}
	ticker := c.clock.NewTicker(interval)
	go c.gapScanLoop(ticker, c.stopCh)
}

// Stop shuts down the background gap scan goroutine.
// Idempotent — safe to call multiple times or without calling Start().
func (c *RecentUpdateCache) Stop() {
	if c.stopCh == nil {
		return
	}
	c.closeOnce.Do(func() {
		close(c.stopCh)
	})
}

// setGapScanInterval overrides the gap scan ticker interval.
// Must be called before Start(). Intended for tests that need fast ticking.
func (c *RecentUpdateCache) setGapScanInterval(d time.Duration) {
	c.scanInterval = d
}

// gapScanLoop runs the background gap scan on a ticker.
// Exits when stop is closed. stop is this run's channel, passed in rather than
// read from c.stopCh: Stop does not wait for the loop, so a reactor restarted
// at once makes Start write a new c.stopCh while the old loop may still read it.
func (c *RecentUpdateCache) gapScanLoop(ticker clock.Ticker, stop <-chan struct{}) {
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C():
			c.safeRunGapScan()
		}
	}
}

// safeRunGapScan wraps runGapScan with panic recovery so that a panic
// in the scan doesn't kill the background maintenance loop.
func (c *RecentUpdateCache) safeRunGapScan() {
	defer func() {
		if r := recover(); r != nil {
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			reportEngineDefect("cache scan",
				"The BGP update-cache scanner recovered from an internal panic.")
			reactorLogger().Error("gap scan panic recovered",
				"code", diagnostic.CodeDoctorInternalDefect,
				"panic", r,
				"stack", string(buf[:n]),
			)
		}
	}()
	c.runGapScan()
}

// runGapScan executes the gap-based safety valve scan under write lock.
// Evicts entries that have been passed over (a later entry is fully acked)
// and have exceeded the safety valve duration.
func (c *RecentUpdateCache) runGapScan() {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.clock.Now()

	// Load-aware reclamation: while the shared read-buffer pool is under pressure,
	// apply the shortened pressureValve to gap-evictable entries so pinned buffers
	// return sooner. The feature is disabled unless a high-water mark is configured
	// (pressureHighWater > 0). Only the valve *duration* shrinks — the eviction
	// *criteria* in isGapEvictable are unchanged, so frontier entries (nothing later
	// fully acked) are never affected. The guard pressureValve < c.safetyValve ensures
	// the pressure path can only ever shorten, never lengthen, the effective valve.
	valve := c.safetyValve
	if c.pressureHighWater > 0 && c.pressureSource != nil && c.pressureValve < valve {
		if c.pressureSource() >= c.pressureHighWater {
			valve = c.pressureValve
		}
	}

	// Collect entries to evict (cannot modify seqmap during Range iteration).
	var toEvict []uint64
	c.entries.Range(func(id uint64, _ uint64, e *cacheEntry) bool {
		if e.isGapEvictable(now, id, c.highestFullyAcked, valve) {
			toEvict = append(toEvict, id)
		}
		return true
	})

	for _, id := range toEvict {
		e, ok := c.entries.Get(id)
		if !ok {
			continue
		}
		c.lastEviction = cacheEviction{at: now, id: id, names: c.owedCacheNames(id, e)}
		cacheLogger().Warn("safety valve: force-evicting stalled entry", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
			"id", id, "consumers", e.pendingConsumers,
			"retained-for", now.Sub(e.retainedAt))
		c.evictLocked(id, e)
	}
}

// SetClock sets the clock used for safety valve calculations.
func (c *RecentUpdateCache) SetClock(clk clock.Clock) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clock = clk
}

// setSafetyValveDuration overrides the safety valve duration for gap-based eviction.
// Zero or negative values are ignored (default 5 minutes is kept).
func (c *RecentUpdateCache) setSafetyValveDuration(d time.Duration) {
	if d <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.safetyValve = d
}

// setPressureHighWater sets the shared read-buffer pool utilization high-water mark
// (0.0..1.0) at or above which runGapScan applies the shortened pressureValve to
// gap-evictable entries. A value of 0 (the default) disables load-aware reclamation
// entirely, preserving legacy behavior. Values are clamped to [0.0, 1.0].
func (c *RecentUpdateCache) setPressureHighWater(ratio float64) {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pressureHighWater = ratio
}

// setPressureValve sets the shortened safety-valve duration applied to gap-evictable
// entries while pool utilization is at or above the high-water mark. Zero or negative
// values are ignored (the default 30s is kept). Only shortens reclamation timing; the
// eviction criteria in isGapEvictable are unchanged.
func (c *RecentUpdateCache) setPressureValve(d time.Duration) {
	if d <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pressureValve = d
}

// setPressureSource overrides the pool-pressure signal used by load-aware reclamation.
// Production wires combinedBufMuxUsedRatio (set in the constructor); tests use this to
// stub utilization deterministically. A nil source disables the pressure path.
func (c *RecentUpdateCache) setPressureSource(fn func() float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pressureSource = fn
}

// Add inserts an update into the cache with pending=true and zero consumers.
// The entry is not evictable until Activate() is called.
// Always succeeds — soft limit logs a rate-limited warning but never rejects.
// Caller must call Activate(id, count) after dispatching to subscribed plugins.
// Gap scan runs in a background goroutine (Start), not inline here.
func (c *RecentUpdateCache) Add(update *ReceivedUpdate) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.clock.Now()

	// Soft limit: warn but never reject (rate-limited to avoid log flood)
	if c.maxEntries > 0 && c.entries.Len() >= c.maxEntries {
		if now.Sub(c.lastWarnTime) >= warnInterval {
			c.lastWarnTime = now
			cacheLogger().Warn("cache exceeding soft limit", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
				"current", c.entries.Len(), "limit", c.maxEntries)
		}
	}

	msgID := update.WireUpdate.MessageID()
	c.entries.Put(msgID, msgID, &cacheEntry{
		update:  update,
		pending: true, // Protected until Activate()
	})
	if msgID > c.highestAddedID {
		c.highestAddedID = msgID
	}
}

// Activate sets the consumer count and clears the pending flag.
// count is the number of cache-consumer plugins that successfully received the event.
// Called after dispatching the event to subscribed plugins.
// Early acks (from fast plugins that acked before Activate) are subtracted:
// pendingConsumers = count - earlyAckCount.
// If no consumers remain, entry is evicted immediately.
func (c *RecentUpdateCache) Activate(id uint64, count int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	e, ok := c.entries.Get(id)
	if !ok {
		return
	}
	if e.aborted {
		return
	}

	e.pending = false

	// Set consumer count, subtracting early acks (fast plugin race).
	// Clamp to zero: earlyAckCount can exceed count if a plugin acked
	// and was then unregistered before Activate (both increment earlyAckCount).
	e.pendingConsumers = max(0, count-e.earlyAckCount)
	e.earlyAckCount = 0 // Clear early acks after applying

	if e.totalConsumers() > 0 {
		e.retainedAt = c.clock.Now()
	} else {
		// No consumers left — immediate eviction
		c.evictLocked(id, e)
	}
}

// Get looks up an update without acquiring ownership. Missing and aborted
// publications return (nil, false), even if existing retains keep an aborted
// entry's bytes alive. Safe for concurrent lookup; the caller MUST already own
// pending read admission or a retain while using the returned bytes. Cached
// forward callers MUST use getRetained to acquire lookup and ownership together.
func (c *RecentUpdateCache) Get(id uint64) (*ReceivedUpdate, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.entries.Get(id)
	if !ok {
		return nil, false
	}
	if entry.aborted {
		return nil, false
	}
	return entry.update, true
}

// getRetained admits a cached forward and owns its bytes in the same cache
// transaction. The caller MUST Release after its last read or after transferring
// further retains to workers. Get followed by Retain would race an abort.
func (c *RecentUpdateCache) getRetained(id uint64) (*ReceivedUpdate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries.Get(id)
	if !ok {
		return nil, false
	}
	if e.aborted {
		return nil, false
	}
	e.retainCount.Add(1)
	if e.retainedAt.IsZero() {
		e.retainedAt = c.clock.Now()
	}
	return e.update, true
}

// abortPublication closes admission for a received UPDATE whose publication
// failed. Consumers that have not acquired it can no longer forward it; acquired
// forwards keep their existing retains, including all adopted wire variants.
// The final Release returns the bytes. Delete would free those active borrows.
func (c *RecentUpdateCache) abortPublication(id uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries.Get(id)
	if !ok {
		return
	}
	e.aborted = true
	e.pending = false
	e.pendingConsumers = 0
	e.earlyAckCount = 0
	if e.totalConsumers() <= 0 {
		c.evictLocked(id, e)
	}
}

// Ack records that a plugin has processed (forwarded or dropped) an update.
//
// FIFO consumers (default):
//
//	When id > lastAck: cumulative ack — implicitly acks all entries between
//	the plugin's last ack and this id via seqmap.Since() (O(log n + k) where
//	k = cached entries in range, not the ID gap).
//	When id <= lastAck: no-op — this plugin already acked the entry via a
//	previous cumulative ack. This happens when multi-peer delivery causes
//	session goroutines to compete for callMu, making delivery order differ
//	from message ID order.
//
// Unordered consumers (SetConsumerUnordered):
//
//	Per-entry ack only. No cumulative loop, no id <= lastAck skip.
//	Required for consumers like bgp-rs that process entries out of global
//	message ID order (per-source-peer workers).
//
// Returns ErrUpdateExpired if the target id is not in the cache.
func (c *RecentUpdateCache) Ack(id uint64, plugin string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Unordered consumer: per-entry ack only.
	// No cumulative loop — acking a high ID must NOT evict lower entries
	// that other workers haven't processed yet.
	// No id <= lastAck skip — workers may ack entries below lastAck.
	if bit, unordered := c.unorderedBit[plugin]; unordered {
		e, ok := c.entries.Get(id)
		if !ok {
			return ErrUpdateExpired
		}
		// Record the ack before it can evict, so UnregisterConsumer never
		// decrements this entry a second time on this plugin's behalf.
		e.ackedUnordered |= bit
		c.ackEntryLocked(id, e, plugin)
		if id > c.pluginLastAck[plugin] {
			c.pluginLastAck[plugin] = id
		}
		return nil
	}

	// FIFO consumer: cumulative ack (existing behavior).
	lastAck := c.pluginLastAck[plugin]

	if id <= lastAck {
		// Already acked via cumulative ack from a previous forward ack.
		// Multi-peer concurrent delivery can cause events to arrive in
		// non-ID-order, so this is expected — silently accept as no-op.
		return nil
	}

	// Check that the target entry exists
	e, ok := c.entries.Get(id)
	if !ok {
		return ErrUpdateExpired
	}

	// Forward ack: implicit cumulative ack for entries between lastAck+1 and id.
	// Acking N means "I've handled everything up to N."
	// Uses seqmap.Since() to iterate only cached entries at or above lastAck+1 —
	// k cached entries, not the ID gap size.
	// Collect-then-ack: cannot modify seqmap during Since iteration (compaction).
	type ackRef struct {
		id    uint64
		entry *cacheEntry
	}
	var intermediates []ackRef
	c.entries.Since(lastAck+1, func(key uint64, _ uint64, ie *cacheEntry) bool {
		if key >= id {
			// Stop before the target, which is acked separately below. Since
			// delivers in ascending sequence order whatever order this cache
			// inserted in (seqmap keeps its log sorted), so the first key at or
			// above the target means every later one is too, and the walk is
			// bounded by the entries in range rather than by the whole log.
			return false
		}
		intermediates = append(intermediates, ackRef{key, ie})
		return true
	})
	for _, ref := range intermediates {
		c.ackEntryLocked(ref.id, ref.entry, plugin)
	}

	// Ack the target entry
	c.ackEntryLocked(id, e, plugin)

	// Update last ack for this plugin
	c.pluginLastAck[plugin] = id

	return nil
}

// ackEntryLocked decrements the entry's pending consumer count.
// If the entry is pending (fast plugin race), the early ack count is incremented
// to be applied when Activate() is called.
// If all consumers have acked, the entry is evicted immediately.
// Must be called with c.mu held.
func (c *RecentUpdateCache) ackEntryLocked(id uint64, e *cacheEntry, name string) {
	c.recipients.mark(e, id, name, false)
	if e.pending {
		// Fast plugin race: ack arrived before Activate
		e.earlyAckCount++
		return
	}

	if e.pendingConsumers > 0 {
		e.pendingConsumers--
	}

	if e.totalConsumers() <= 0 {
		c.evictLocked(id, e)
	}
}

// evictLocked removes an entry from the cache and returns its buffer to the pool.
// Returns all pool buffers: the original read buffer, and every per-forward wire
// variant adopted onto the entry (adoptFwdHandle). Frees ze's RFC 7911 Path
// Identifier for every path the UPDATE withdrew as well: eviction is the first
// moment no rail can still forward this entry, and one UPDATE reaches both rails
// (forward_path_id.go fwdReleaseWithdrawnPathIDs).
// Updates highestFullyAcked for gap detection.
// Must be called with c.mu held.
//
// The identifier walk MUST run BEFORE any buffer goes back to the pool.
// fwdReleaseWithdrawnPathIDs parses the entry's Withdrawn Routes and MP_UNREACH
// sections, and those are slices into poolBuf. A returned slot is immediately
// available to another goroutine's getReadBuf, so freeing first leaves the walk
// reading whatever the next UPDATE wrote there: the wrong identifiers are
// released, and the paths this UPDATE really withdrew leak for the session's
// life. TestEvictionWalksTheBodyBeforeItFreesTheBuffer holds the order.
func (c *RecentUpdateCache) evictLocked(id uint64, e *cacheEntry) {
	fwdReleaseWithdrawnPathIDs(e.update)
	returnReadBuffer(e.update.poolBuf)
	e.update.returnFwdHandles()
	c.recipients.forgetOverflow(id)
	c.entries.Delete(id)
	if id > c.highestFullyAcked {
		c.highestFullyAcked = id
	}
}

// Decrement decreases the retain count by 1.
// Used by Release() for API-level retain/release commands.
// When total consumers (plugin + retain) reaches 0 and entry is not pending,
// the entry is evicted immediately.
// Safe to call before Activate() — retainCount goes negative, corrected by Retain().
// Returns true if entry found, false if not found.
func (c *RecentUpdateCache) Decrement(id uint64) bool {
	// Fast path: atomically decrement retainCount without the cache lock.
	// If the new value is positive, no eviction is possible (pendingConsumers >= 0),
	// so skip the lock entirely. Only take the lock when eviction might be needed.
	c.mu.RLock()
	e, ok := c.entries.Get(id)
	c.mu.RUnlock()
	if !ok {
		return false
	}

	newVal := e.retainCount.Add(-1)
	if newVal > 0 {
		return true
	}

	// Slow path: might need eviction. Take write lock and recheck.
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, still := c.entries.Get(id); !still {
		return true
	}
	if e.totalConsumers() <= 0 && !e.pending {
		c.evictLocked(id, e)
	}

	return true
}

// Contains checks whether an entry still admits lookup. An aborted entry with
// existing retains stays physically cached but answers false here.
// Does NOT remove the entry or transfer ownership.
func (c *RecentUpdateCache) Contains(id uint64) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries.Get(id)
	if !ok {
		return false
	}
	return !e.aborted
}

// Delete removes an update from the cache and returns its buffer to pool. It
// frees ze's Path Identifiers for the paths the UPDATE withdrew as well, for the
// reason evictLocked does, and in the order evictLocked states: the walk reads
// slices into poolBuf, so the buffer stays owned until the walk finishes.
// Returns true if the entry was found and deleted.
func (c *RecentUpdateCache) Delete(id uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if e, ok := c.entries.Get(id); ok {
		if e.aborted {
			return false // Its last active writer, rather than expire, owns release.
		}
		fwdReleaseWithdrawnPathIDs(e.update)
		returnReadBuffer(e.update.poolBuf)
		e.update.returnFwdHandles()
		c.recipients.forgetOverflow(id)
		c.entries.Delete(id)
		return true
	}
	return false
}

// Retain increments the retain count by 1.
// Used by the `bgp cache N retain` API command.
// Returns true if entry found, false if not found.
func (c *RecentUpdateCache) Retain(id uint64) bool {
	_, ok := c.getRetained(id)
	return ok
}

// retainN increments the retain count by n in a single lock acquisition.
// Returns true if entry found, false if not found.
// n must be positive; values <= 0 are no-ops.
// Internal forwards MUST already own the entry (pending read admission or a
// getRetained acquisition). They may extend that ownership after an abort;
// public Retain and getRetained refuse new admission once publication failed.
func (c *RecentUpdateCache) retainN(id uint64, n int) bool {
	if n <= 0 {
		return c.Contains(id)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if e, ok := c.entries.Get(id); ok {
		wasZero := e.retainCount.Load() == 0
		e.retainCount.Add(int32(min(n, 1<<30))) //nolint:gosec // clamped to safe range
		if wasZero && e.pendingConsumers == 0 && e.retainedAt.IsZero() {
			e.retainedAt = c.clock.Now()
		}
		return true
	}
	return false
}

// Release decrements the retain count.
// Used by the `bgp cache N release` API command.
// Returns true if entry found, false if not found.
func (c *RecentUpdateCache) Release(id uint64) bool {
	return c.Decrement(id)
}

// Len returns the physical entry count, including aborted entries whose bytes
// remain owned by existing retains. It does not count lookup-admitted entries.
func (c *RecentUpdateCache) Len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.entries.Len()
}

// occupancy returns the physical entry count and the soft limit the cache
// warns at (0 = unlimited), read together for the doctor snapshot.
func (c *RecentUpdateCache) occupancy() (entries, softLimit int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.entries.Len(), c.maxEntries
}

// List returns all cached msg-ids.
// Used by API to show cached updates.
func (c *RecentUpdateCache) List() []uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()

	ids := make([]uint64, 0, c.entries.Len())
	c.entries.Range(func(id uint64, _ uint64, _ *cacheEntry) bool {
		ids = append(ids, id)
		return true
	})
	return ids
}

// RegisterConsumer initializes FIFO tracking for a new cache-consumer plugin.
// Sets pluginLastAck to highestAddedID so that implicit acks from this plugin
// never touch entries that existed before registration.
// Called when a plugin declares cache-consumer: true during Stage 1 registration.
func (c *RecentUpdateCache) RegisterConsumer(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.pluginLastAck[name]; exists {
		reportEngineDefect("cache consumer registration",
			"Ze tried to register a BGP cache consumer twice without first unregistering it.")
		cacheLogger().Error("BUG: duplicate RegisterConsumer — plugin registered twice without unregister",
			"code", diagnostic.CodeDoctorInternalDefect,
			"plugin", name)
		return
	}
	if c.consumerFloor == nil {
		c.consumerFloor = make(map[string]uint64, 4)
	}
	// The floor is written first and the two writes stay adjacent. A name in
	// pluginLastAck with no floor row reads as floor 0, which is the permissive
	// value: the unregister walk would then cover every entry in the cache. The
	// duplicate guard above returns before either write, so no path reaches that
	// state today, and keeping the writes in this order is what stops a later
	// early return between them from creating one (ai/rules/evidence.md).
	c.consumerFloor[name] = c.highestAddedID
	c.pluginLastAck[name] = c.highestAddedID
	c.recipients.register(name)
}

// UnregisterConsumer removes a cache-consumer plugin and adjusts pending counts.
// For FIFO consumers: uses seqmap.Since(lastAck+1) to walk only entries above
// lastAck (entries below were already acked via cumulative ack).
// For unordered consumers: walks from consumerFloor instead, because its own
// acks move lastAck and it can no longer serve as the registration watermark,
// and skips every entry carrying this consumer's ackedUnordered bit, which it
// has already acked. Without that skip the walk decrements them a second time
// and evicts them under a consumer that has not acked, losing that consumer's
// UPDATE.
// Entries that reach zero total consumers are evicted immediately.
// Called when a cache-consumer plugin disconnects or is removed.
func (c *RecentUpdateCache) UnregisterConsumer(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	lastAck, ok := c.pluginLastAck[name]
	if !ok {
		return
	}
	owed := c.unregisterCacheRecipient(name)
	delete(c.pluginLastAck, name)
	bit, isUnordered := c.unorderedBit[name]
	floor := c.consumerFloor[name]
	delete(c.unorderedBit, name)
	delete(c.consumerFloor, name)

	// An unordered consumer with no ack-tracking bit cannot be told apart from
	// itself: every entry looks unacked. Decrementing them all would evict
	// entries other consumers still owe an ack on, which loses their UPDATEs.
	// Leave them to the gap safety valve instead; that is a delayed buffer
	// return, not a dropped route.
	if isUnordered && bit == 0 {
		if owed {
			reportMissingAckTracking(name)
			cacheLogger().Warn("unordered consumer unregistered without ack tracking; "+
				"its entries wait for the safety valve", "code", codeDoctorBGPCacheAckTracking, "fix", fixCachePressure, "plugin", name)
		}
		return
	}

	// Collect entries to process (cannot modify seqmap during iteration).
	type entryRef struct {
		id    uint64
		entry *cacheEntry
	}
	// Walk from this consumer's own watermark. Both branches take every entry
	// above it, and only the watermark differs: an unordered consumer's acks
	// move pluginLastAck, so its registration point is kept apart in
	// consumerFloor.
	from := lastAck
	if isUnordered {
		from = floor
	}
	var refs []entryRef
	c.entries.Since(from+1, func(id uint64, _ uint64, e *cacheEntry) bool {
		refs = append(refs, entryRef{id, e})
		return true
	})

	// Process collected entries
	for _, r := range refs {
		if isUnordered {
			acked := r.entry.ackedUnordered&bit != 0
			// Free the bit for the next consumer that takes it, so a stale set
			// bit cannot make that consumer skip an entry it does owe.
			r.entry.ackedUnordered &^= bit
			if acked {
				continue // Already acked per-entry; decrementing again evicts it early.
			}
		}
		if r.entry.pending {
			// Entry not yet activated — record as early ack so Activate()
			// applies a reduced consumer count (prevents stuck entries
			// when a plugin disconnects between delivery and activation).
			r.entry.earlyAckCount++
			continue
		}
		if r.entry.pendingConsumers > 0 {
			r.entry.pendingConsumers--
		}
		if r.entry.totalConsumers() <= 0 {
			c.evictLocked(r.id, r.entry)
		}
	}
}
