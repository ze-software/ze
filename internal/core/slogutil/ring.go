// Design: docs/architecture/diagnostics/production-diagnostics.md -- diag-7 structured log query
// Related: syslog.go -- per-target pending cursors and chronological flush
// Related: system_config.go -- buffer max-entries and max-memory configuration

package slogutil

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultLogRingCapacity   = 512
	defaultFaultRingCapacity = 256
	attrOperationID          = "operation-id"
	logEntryFixedBytes       = 128
	subRingInitialAlloc      = 64

	// DefaultBufferMaxEntries is the default total record cap for the shared
	// in-memory log ring and pending-syslog buffer (`system log buffer max-entries`).
	DefaultBufferMaxEntries = 4096
	// MinBufferMaxEntries is the lower bound of `system log buffer max-entries`.
	MinBufferMaxEntries = 64
	// MaxBufferMaxEntries is the upper bound of `system log buffer max-entries`.
	MaxBufferMaxEntries = 1048576

	// DefaultBufferMaxMemory is the default approximate byte budget (8 MiB) for
	// the shared log ring and pending-syslog buffer (`system log buffer max-memory`).
	DefaultBufferMaxMemory = 8388608
	// MinBufferMaxMemory is the lower bound of `system log buffer max-memory`.
	MinBufferMaxMemory = 65536
	// MaxBufferMaxMemory is the upper bound of `system log buffer max-memory`.
	MaxBufferMaxMemory = 268435456
)

// ErrUnknownSyslogTarget is returned when a pending query names a syslog
// collector target that is not registered with the log ring.
var ErrUnknownSyslogTarget = errors.New("unknown syslog target")

// LogEntry is one record in the log ring buffer.
type LogEntry struct {
	// Seq is the monotonic ring sequence assigned when the entry is recorded.
	Seq       uint64 `json:"-"`
	Timestamp time.Time
	// Level is the name levelString writes (debug, info, warn, error), the
	// same spelling ListLevels reports and an operator types in a level word.
	Level     string
	Component string
	OpID      string `json:"operation-id,omitempty"`
	Message   string
	// attributes is immutable JSON, captured before caller-owned values can
	// change. Snapshots and syslog targets share it without duplicating data.
	attributes string
}

// Attributes decodes this entry's structured fields for a query. The result
// belongs to the caller; changing it cannot change this or later snapshots.
func (e LogEntry) Attributes() (map[string]any, error) {
	if e.attributes == "" {
		return map[string]any{}, nil // An entry logged with no fields has none to decode.
	}
	var record struct {
		Attributes map[string]any `json:"attributes"`
	}
	decoder := json.NewDecoder(strings.NewReader(e.attributes))
	decoder.UseNumber()
	if err := decoder.Decode(&record); err != nil {
		return nil, fmt.Errorf("decode log attributes: %w", err)
	}
	return record.Attributes, nil
}

// approxBytes estimates the retained heap footprint of this entry in bytes.
func (e LogEntry) approxBytes() uint64 {
	return logEntryFixedBytes +
		uint64(len(e.Level)) +
		uint64(len(e.Component)) +
		uint64(len(e.OpID)) +
		uint64(len(e.Message)) +
		uint64(len(e.attributes))
}

// logRingSlot pairs a monotonic ring sequence number and byte accounting with
// its LogEntry so general and fault sub-rings merge cleanly.
type logRingSlot struct {
	seq   uint64
	bytes uint64
	entry LogEntry
}

// logSubRing is a bounded circular deque of sequenced log entries.
// NOT safe for concurrent use; callers MUST hold LogRing.mu.
type logSubRing struct {
	records []logRingSlot
	head    int // index of oldest slot
	count   int
	maxCap  int // fixed sub-ring cap when > 0 (legacy fixed-capacity mode)
}

// syslogTargetCursor tracks pending-delivery state for one syslog collector.
// NOT safe for concurrent use; callers MUST hold LogRing.mu.
type syslogTargetCursor struct {
	cursor  uint64 // highest Seq successfully flushed to this target
	dropped uint64 // retained entries with Seq > cursor evicted before flush
}

// LogRing is a severity-split bounded circular buffer of log entries backing
// both `show log recent` and pending multi-host syslog delivery.
// Debug and info records rotate in general while warn and error records rotate
// in faults so high-volume info bursts cannot evict earlier faults prematurely.
// Safe for concurrent use.
type LogRing struct {
	mu         sync.Mutex
	seq        uint64
	maxEntries int    // total cap across general + faults (0 = legacy fixed sub-ring caps)
	maxMemory  uint64 // approximate byte budget across general + faults (0 = unlimited)
	totalBytes uint64
	general    logSubRing
	faults     logSubRing
	targets    map[string]*syslogTargetCursor
	onAppend   func()
}

func (s *logSubRing) pushBack(slot logRingSlot) (evicted logRingSlot, didEvict bool) {
	if s.maxCap > 0 {
		if s.count == s.maxCap {
			evicted = s.records[s.head]
			s.records[s.head] = slot
			s.head = (s.head + 1) % len(s.records)
			return evicted, true
		}
	}
	if s.count == len(s.records) {
		s.grow()
	}
	tail := (s.head + s.count) % len(s.records)
	s.records[tail] = slot
	s.count++
	return logRingSlot{}, false
}

func (s *logSubRing) grow() {
	newCap := len(s.records) * 2
	if newCap == 0 {
		newCap = subRingInitialAlloc
	}
	if s.maxCap > 0 {
		if newCap > s.maxCap {
			newCap = s.maxCap
		}
	}
	next := make([]logRingSlot, newCap)
	for i := range s.count {
		next[i] = s.records[(s.head+i)%len(s.records)]
	}
	s.records = next
	s.head = 0
}

func (s *logSubRing) popOldest() (logRingSlot, bool) {
	if s.count == 0 {
		return logRingSlot{}, false
	}
	slot := s.records[s.head]
	s.records[s.head] = logRingSlot{}
	s.head = (s.head + 1) % len(s.records)
	s.count--
	return slot, true
}

func (s *logSubRing) atNewest(offset int) logRingSlot {
	idx := (s.head + s.count - 1 - offset) % len(s.records)
	return s.records[idx]
}

func (s *logSubRing) atOldest(offset int) logRingSlot {
	idx := (s.head + offset) % len(s.records)
	return s.records[idx]
}

func isFaultLevel(level string) bool {
	if level == levelWarn {
		return true
	}
	return level == levelError
}

// newLogRing creates a severity-split ring with the given general capacity.
// Capacities smaller than defaultLogRingCapacity apply to both sub-rings so
// small test rings retain exact capacity semantics; larger capacities use
// defaultFaultRingCapacity for warn/error entries.
func newLogRing(capacity int) *LogRing {
	if capacity <= 0 {
		capacity = defaultLogRingCapacity
	}
	faultCap := defaultFaultRingCapacity
	if capacity < defaultLogRingCapacity {
		faultCap = capacity
	}
	return &LogRing{
		general: logSubRing{records: make([]logRingSlot, capacity), maxCap: capacity},
		faults:  logSubRing{records: make([]logRingSlot, faultCap), maxCap: faultCap},
	}
}

// newBoundedLogRing creates a severity-split ring governed by total maxEntries
// and approximate maxMemory byte bounds. Non-fault entries always rotate out
// before fault entries when either bound is exceeded.
func newBoundedLogRing(maxEntries int, maxMemory uint64) *LogRing {
	if maxEntries <= 0 {
		maxEntries = DefaultBufferMaxEntries
	}
	if maxMemory == 0 {
		maxMemory = DefaultBufferMaxMemory
	}
	return &LogRing{
		maxEntries: maxEntries,
		maxMemory:  maxMemory,
	}
}

// Configure updates total entry and memory bounds on the ring and immediately
// rotates excess entries (oldest non-fault first, then oldest fault).
// Safe for concurrent use.
func (r *LogRing) Configure(maxEntries int, maxMemory uint64) {
	if maxEntries <= 0 {
		maxEntries = DefaultBufferMaxEntries
	}
	if maxMemory == 0 {
		maxMemory = DefaultBufferMaxMemory
	}
	r.mu.Lock()
	r.maxEntries = maxEntries
	r.maxMemory = maxMemory
	r.general.maxCap = 0
	r.faults.maxCap = 0
	r.evictToBoundsLocked(0)
	r.mu.Unlock()
}

// setOnAppend registers a non-blocking callback invoked after each append.
func (r *LogRing) setOnAppend(fn func()) {
	r.mu.Lock()
	r.onAppend = fn
	r.mu.Unlock()
}

func (r *LogRing) append(entry LogEntry) uint64 {
	r.mu.Lock()
	r.seq++
	entry.Seq = r.seq
	sz := entry.approxBytes()
	slot := logRingSlot{seq: r.seq, bytes: sz, entry: entry}

	if r.maxEntries == 0 && r.maxMemory == 0 {
		var evicted logRingSlot
		var didEvict bool
		if isFaultLevel(entry.Level) {
			evicted, didEvict = r.faults.pushBack(slot)
		} else {
			evicted, didEvict = r.general.pushBack(slot)
		}
		r.totalBytes += sz
		if didEvict {
			r.onEvictedLocked(evicted)
		}
	} else {
		if isFaultLevel(entry.Level) {
			_, _ = r.faults.pushBack(slot)
		} else {
			_, _ = r.general.pushBack(slot)
		}
		r.totalBytes += sz
		r.evictToBoundsLocked(slot.seq)
	}

	seq := r.seq
	notify := r.onAppend
	r.mu.Unlock()

	if notify != nil {
		notify()
	}
	return seq
}

func (r *LogRing) overLimitsLocked() bool {
	totalCount := r.general.count + r.faults.count
	if r.maxEntries > 0 {
		if totalCount > r.maxEntries {
			return true
		}
	}
	if r.maxMemory > 0 {
		if r.totalBytes > r.maxMemory {
			return true
		}
	}
	return false
}

// evictToBoundsLocked enforces maxEntries and maxMemory, evicting oldest
// non-fault entries before oldest fault entries. keepSeq preserves the just-
// inserted fault when a single entry exceeds maxMemory on its own.
func (r *LogRing) evictToBoundsLocked(keepSeq uint64) {
	for r.overLimitsLocked() {
		if r.general.count > 0 {
			evicted, ok := r.general.popOldest()
			if ok {
				r.onEvictedLocked(evicted)
				continue
			}
		}
		if r.faults.count > 1 {
			evicted, ok := r.faults.popOldest()
			if ok {
				r.onEvictedLocked(evicted)
				continue
			}
		}
		if r.faults.count == 1 && keepSeq == 0 {
			evicted, ok := r.faults.popOldest()
			if ok {
				r.onEvictedLocked(evicted)
				continue
			}
		}
		if r.faults.count == 1 && r.faults.atOldest(0).seq != keepSeq {
			evicted, ok := r.faults.popOldest()
			if ok {
				r.onEvictedLocked(evicted)
				continue
			}
		}
		break
	}
}

func (r *LogRing) onEvictedLocked(evicted logRingSlot) {
	if r.totalBytes >= evicted.bytes {
		r.totalBytes -= evicted.bytes
	} else {
		r.totalBytes = 0
	}
	for _, state := range r.targets {
		if evicted.seq > state.cursor {
			state.dropped++
		}
	}
}

// registerSyslogTarget registers a pending-delivery cursor for target if not
// already present. Existing cursor and dropped counts are preserved across
// reloads. Safe for concurrent use.
func (r *LogRing) registerSyslogTarget(target string) {
	if target == "" {
		return
	}
	r.mu.Lock()
	if r.targets == nil {
		r.targets = make(map[string]*syslogTargetCursor)
	}
	if _, exists := r.targets[target]; !exists {
		r.targets[target] = &syslogTargetCursor{}
	}
	r.mu.Unlock()
}

// syncSyslogTargets ensures the ring tracks exactly the named syslog targets,
// preserving existing cursors for retained targets and removing retired ones.
// Safe for concurrent use.
func (r *LogRing) syncSyslogTargets(targets []string) {
	r.mu.Lock()
	if len(targets) == 0 {
		r.targets = nil
		r.mu.Unlock()
		return
	}
	keep := make(map[string]bool, len(targets))
	if r.targets == nil {
		r.targets = make(map[string]*syslogTargetCursor, len(targets))
	}
	for _, target := range targets {
		if target == "" {
			continue
		}
		keep[target] = true
		if _, exists := r.targets[target]; !exists {
			r.targets[target] = &syslogTargetCursor{}
		}
	}
	for existing := range r.targets {
		if !keep[existing] {
			delete(r.targets, existing)
		}
	}
	r.mu.Unlock()
}

// SyslogTargets returns all registered syslog target names sorted ascending.
// Safe for concurrent use.
func (r *LogRing) SyslogTargets() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.targets) == 0 {
		return nil
	}
	out := make([]string, 0, len(r.targets))
	for name := range r.targets {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// resolveTargetKeyLocked matches an exact target name or an unambiguous
// host-without-port prefix (e.g. "192.0.2.100" matching "192.0.2.100:514").
func (r *LogRing) resolveTargetKeyLocked(target string) (*syslogTargetCursor, bool) {
	if state, ok := r.targets[target]; ok {
		return state, true
	}
	prefix := target + ":"
	bracketPrefix := "[" + target + "]:"
	var matchedState *syslogTargetCursor
	for key, state := range r.targets {
		if strings.HasPrefix(key, prefix) || strings.HasPrefix(key, bracketPrefix) {
			if matchedState != nil {
				return nil, false
			}
			matchedState = state
		}
	}
	if matchedState == nil {
		return nil, false
	}
	return matchedState, true
}

// PendingFor returns retained entries with Seq greater than target's flushed
// cursor in chronological order (oldest first). Limit <= 0 returns all.
// ok is false when target is not registered with this ring.
// Safe for concurrent use.
func (r *LogRing) PendingFor(target string, limit int) ([]LogEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, ok := r.resolveTargetKeyLocked(target)
	if !ok {
		return nil, false
	}
	return mergeSubRingsOldestAfter(&r.general, &r.faults, state.cursor, limit), true
}

// AdvanceCursor records that target has successfully flushed entries up through
// seq. Safe for concurrent use.
func (r *LogRing) AdvanceCursor(target string, seq uint64) {
	r.mu.Lock()
	if state, ok := r.resolveTargetKeyLocked(target); ok {
		if seq > state.cursor {
			state.cursor = seq
		}
	}
	r.mu.Unlock()
}

// targetStats reports the current retained pending count and evicted dropped
// count for target. Safe for concurrent use.
func (r *LogRing) targetStats(target string) (pendingCount int, droppedCount uint64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state, found := r.resolveTargetKeyLocked(target)
	if !found {
		return 0, 0, false
	}
	return countAfter(&r.general, state.cursor) + countAfter(&r.faults, state.cursor), state.dropped, true
}

// AllTargetsStats reports aggregate pending and dropped counts across every
// registered syslog target, plus the number of registered targets.
// Safe for concurrent use.
func (r *LogRing) AllTargetsStats() (pendingCount int, droppedCount uint64, targetCount int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	targetCount = len(r.targets)
	if targetCount == 0 {
		return 0, 0, 0
	}
	minCursor, totalDropped := r.aggregateTargetBoundsLocked()
	pendingCount = countAfter(&r.general, minCursor) + countAfter(&r.faults, minCursor)
	return pendingCount, totalDropped, targetCount
}

func (r *LogRing) aggregateTargetBoundsLocked() (minCursor, totalDropped uint64) {
	first := true
	for _, state := range r.targets {
		if first || state.cursor < minCursor {
			minCursor = state.cursor
			first = false
		}
		totalDropped += state.dropped
	}
	return minCursor, totalDropped
}

// PendingSnapshot returns pending syslog entries newest-first, filtered by
// level, component, operation ID, and optional target, together with the
// pending and dropped counts for that target (or across all targets when target
// is empty). Safe for concurrent use.
func (r *LogRing) PendingSnapshot(limit int, level, component, opID, target string) (
	entries []LogEntry,
	pendingCount int,
	droppedCount uint64,
	err error,
) {
	if component != "" {
		component = CanonicalSubsystemName(component)
	}
	normalizedLevel := ""
	if level != "" {
		lvl, ok := parseLevel(level)
		if !ok {
			return nil, 0, 0, fmt.Errorf("invalid level %q (valid: %s)", level, textbuf.Join(validLevelNames, ", "))
		}
		normalizedLevel = levelString(lvl)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var cutoff uint64
	if target == "" {
		if len(r.targets) == 0 {
			return []LogEntry{}, 0, 0, nil
		}
		cutoff, droppedCount = r.aggregateTargetBoundsLocked()
	} else {
		state, ok := r.resolveTargetKeyLocked(target)
		if !ok {
			return nil, 0, 0, fmt.Errorf("%w: %s", ErrUnknownSyslogTarget, target)
		}
		cutoff = state.cursor
		droppedCount = state.dropped
	}

	pendingCount = countAfter(&r.general, cutoff) + countAfter(&r.faults, cutoff)
	if normalizedLevel != "" {
		if isFaultLevel(normalizedLevel) {
			entries = collectSubRingAfter(&r.faults, cutoff, limit, normalizedLevel, component, opID)
		} else {
			entries = collectSubRingAfter(&r.general, cutoff, limit, normalizedLevel, component, opID)
		}
		return entries, pendingCount, droppedCount, nil
	}
	entries = mergeSubRingsAfter(&r.general, &r.faults, cutoff, limit, component, opID)
	return entries, pendingCount, droppedCount, nil
}

// approxBytes reports the ring's current approximate retained byte footprint.
// Safe for concurrent use.
func (r *LogRing) approxBytes() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.totalBytes
}

// Len reports the total number of entries currently held across both sub-rings.
// Safe for concurrent use.
func (r *LogRing) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.general.count + r.faults.count
}

// Reset clears retained entries, byte counters, sequence numbers, and syslog
// target cursors. Only for use in tests.
func (r *LogRing) Reset() {
	r.mu.Lock()
	r.seq = 0
	r.totalBytes = 0
	r.general.records = nil
	r.general.head = 0
	r.general.count = 0
	r.faults.records = nil
	r.faults.head = 0
	r.faults.count = 0
	r.targets = nil
	r.mu.Unlock()
}

// Recent returns the newest entries at every level and component, newest
// first. Limit <= 0 returns all.
func (r *LogRing) Recent(limit int) []LogEntry {
	return r.collect(limit, "", "", "")
}

// Snapshot returns log entries newest-first, filtered by level and component.
// Empty strings mean no filter. Limit <= 0 returns all. The level is a word
// parseLevel accepts, in any case, so `err` and `error` both select the
// entries stored as error. A word that names no level is refused, because an
// empty answer would read as an empty ring.
func (r *LogRing) Snapshot(limit int, level, component string) ([]LogEntry, error) {
	return r.SnapshotWithOp(limit, level, component, "")
}

// SnapshotWithOp returns log entries newest-first, filtered by level,
// component, and operation correlation ID. Empty strings mean no filter.
// Limit <= 0 returns all. When opID is empty, the result matches Snapshot.
func (r *LogRing) SnapshotWithOp(limit int, level, component, opID string) ([]LogEntry, error) {
	if component != "" {
		component = CanonicalSubsystemName(component)
	}
	if level == "" {
		return r.collect(limit, "", component, opID), nil
	}
	lvl, ok := parseLevel(level)
	if !ok {
		return nil, fmt.Errorf("invalid level %q (valid: %s)", level, textbuf.Join(validLevelNames, ", "))
	}
	return r.collect(limit, levelString(lvl), component, opID), nil
}

// collect walks the matching sub-ring(s) newest-first and keeps entries whose
// level name, component, and operation ID equal the non-empty filters.
// Limit <= 0 keeps all.
func (r *LogRing) collect(limit int, level, component, opID string) []LogEntry {
	r.mu.Lock()
	defer r.mu.Unlock()

	if level != "" {
		if isFaultLevel(level) {
			return collectSubRingAfter(&r.faults, 0, limit, level, component, opID)
		}
		return collectSubRingAfter(&r.general, 0, limit, level, component, opID)
	}
	return mergeSubRingsAfter(&r.general, &r.faults, 0, limit, component, opID)
}

func countAfter(sub *logSubRing, minSeq uint64) int {
	if sub.count == 0 {
		return 0
	}
	if minSeq == 0 {
		return sub.count
	}
	n := 0
	for i := range sub.count {
		if sub.atNewest(i).seq <= minSeq {
			break
		}
		n++
	}
	return n
}

func collectSubRingAfter(sub *logSubRing, minSeq uint64, limit int, level, component, opID string) []LogEntry {
	if sub.count == 0 {
		return []LogEntry{}
	}
	capHint := sub.count
	if limit > 0 {
		capHint = min(limit, sub.count)
	}
	out := make([]LogEntry, 0, capHint)
	for i := range sub.count {
		slot := sub.atNewest(i)
		if slot.seq <= minSeq {
			break
		}
		rec := slot.entry
		if rec.Level != level {
			continue
		}
		if component != "" {
			if rec.Component != component {
				continue
			}
		}
		if opID != "" {
			if rec.OpID != opID {
				continue
			}
		}
		out = append(out, rec)
		if limit > 0 {
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func mergeSubRingsAfter(general, faults *logSubRing, minSeq uint64, limit int, component, opID string) []LogEntry {
	total := general.count + faults.count
	if total == 0 {
		return []LogEntry{}
	}
	capHint := total
	if limit > 0 {
		capHint = min(limit, total)
	}
	out := make([]LogEntry, 0, capHint)
	gi, fi := 0, 0
	for gi < general.count || fi < faults.count {
		var slot logRingSlot
		switch {
		case gi >= general.count:
			slot = faults.atNewest(fi)
			fi++
		case fi >= faults.count:
			slot = general.atNewest(gi)
			gi++
		case faults.atNewest(fi).seq > general.atNewest(gi).seq:
			slot = faults.atNewest(fi)
			fi++
		default:
			slot = general.atNewest(gi)
			gi++
		}
		if slot.seq <= minSeq {
			break
		}
		if component != "" {
			if slot.entry.Component != component {
				continue
			}
		}
		if opID != "" {
			if slot.entry.OpID != opID {
				continue
			}
		}
		out = append(out, slot.entry)
		if limit > 0 {
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func mergeSubRingsOldestAfter(general, faults *logSubRing, minSeq uint64, limit int) []LogEntry {
	total := general.count + faults.count
	if total == 0 {
		return []LogEntry{}
	}
	capHint := total
	if limit > 0 {
		capHint = min(limit, total)
	}
	out := make([]LogEntry, 0, capHint)
	gi, fi := 0, 0
	for gi < general.count && general.atOldest(gi).seq <= minSeq {
		gi++
	}
	for fi < faults.count && faults.atOldest(fi).seq <= minSeq {
		fi++
	}
	for gi < general.count || fi < faults.count {
		var slot logRingSlot
		switch {
		case gi >= general.count:
			slot = faults.atOldest(fi)
			fi++
		case fi >= faults.count:
			slot = general.atOldest(gi)
			gi++
		case faults.atOldest(fi).seq < general.atOldest(gi).seq:
			slot = faults.atOldest(fi)
			fi++
		default:
			slot = general.atOldest(gi)
			gi++
		}
		out = append(out, slot.entry)
		if limit > 0 {
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// ringHandler is a slog.Handler that tees log records to a LogRing
// in addition to an inner handler.
type ringHandler struct {
	inner        slog.Handler
	ring         *LogRing
	fields       slog.Handler
	capture      *logAttributeCapture
	component    string
	hasComponent bool
	opID         string
	hasOpID      bool
}

func newRingHandler(inner slog.Handler, ring *LogRing) *ringHandler {
	capture := &logAttributeCapture{}
	// Keep standard slog group and scalar encoding. Caller callbacks have
	// already been resolved by snapshotLogRecord/snapshotLogAttrs.
	fields := slog.NewJSONHandler(capture, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 {
				return slog.Attr{}
			}
			return attr
		},
	}).WithGroup("attributes")
	return &ringHandler{inner: inner, ring: ring, fields: fields, capture: capture}
}

// Enabled delegates to the inner handler. The ring only captures entries
// at or above the subsystem's configured level. Lowering a subsystem's
// level via `log set <subsystem> debug` will cause debug entries to
// appear in subsequent `show log recent` output.
func (h *ringHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *ringHandler) Handle(ctx context.Context, r slog.Record) error { //nolint:gocritic // slog.Handler interface requires value receiver for Record
	r = snapshotLogRecord(r)
	component := h.component
	if component == "" {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == subsystemAttrKey {
				component = a.Value.Resolve().String()
				return false
			}
			return true
		})
	}

	opID := opid.From(ctx)
	recordOpID, hasRecordOpID := findOperationIDAttr(r)
	if opID == "" {
		if recordOpID == "" {
			opID = h.opID
		} else {
			opID = recordOpID
		}
	}
	if opID != "" {
		if !hasRecordOpID {
			if !h.hasOpID {
				r = r.Clone()
				r.AddAttrs(slog.String(attrOperationID, opID))
			}
		}
	}

	attributes, err := h.capture.encode(ctx, h.fields, r)
	if err != nil {
		return err
	}

	h.ring.append(LogEntry{
		Timestamp:  r.Time,
		Level:      levelString(r.Level),
		Component:  component,
		OpID:       opID,
		Message:    r.Message,
		attributes: attributes,
	})

	return h.inner.Handle(ctx, r)
}

func findOperationIDAttr(r slog.Record) (string, bool) { //nolint:gocritic // slog records are passed by value
	var (
		found string
		ok    bool
	)
	r.Attrs(func(a slog.Attr) bool {
		if a.Key != attrOperationID {
			return true
		}
		found = a.Value.Resolve().String()
		ok = true
		return false
	})
	return found, ok
}

func (h *ringHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	attrs = snapshotLogAttrs(attrs)
	component, hasComponent := h.component, h.hasComponent
	if !hasComponent {
		for _, attr := range attrs {
			if attr.Key == subsystemAttrKey {
				component, hasComponent = attr.Value.Resolve().String(), true
				break
			}
		}
	}
	opID, hasOpID := h.opID, h.hasOpID
	for _, attr := range attrs {
		if attr.Key != attrOperationID {
			continue
		}
		val := attr.Value.Resolve().String()
		hasOpID = true
		if val != "" {
			opID = val
		}
	}
	return &ringHandler{
		inner:        h.inner.WithAttrs(attrs),
		ring:         h.ring,
		fields:       h.fields.WithAttrs(attrs),
		capture:      h.capture,
		component:    component,
		hasComponent: hasComponent,
		opID:         opID,
		hasOpID:      hasOpID,
	}
}

func (h *ringHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &ringHandler{
		inner:        h.inner.WithGroup(name),
		ring:         h.ring,
		fields:       h.fields.WithGroup(name),
		capture:      h.capture,
		component:    h.component,
		hasComponent: h.hasComponent,
		opID:         h.opID,
		hasOpID:      h.hasOpID,
	}
}

// snapshotLogRecord MUST resolve caller callbacks before a capture lock is
// held. Both the ring and text backend then receive the same frozen values.
func snapshotLogRecord(record slog.Record) slog.Record { //nolint:gocritic // slog records are passed by value.
	if record.NumAttrs() == 0 {
		return record
	}
	frozen := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		frozen.AddAttrs(snapshotLogAttr(attr))
		return true
	})
	return frozen
}

func snapshotLogAttrs(attrs []slog.Attr) []slog.Attr {
	frozen := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		frozen[i] = snapshotLogAttr(attr)
	}
	return frozen
}

func snapshotLogAttr(attr slog.Attr) slog.Attr {
	attr.Value = attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return attr
	}
	// Only groups and arbitrary values can alias caller state; Resolve removed LogValuer and every scalar kind is already a value.
	//exhaustive:ignore
	switch attr.Value.Kind() {
	case slog.KindGroup:
		children := snapshotLogAttrs(attr.Value.Group())
		attr.Value = slog.GroupValue(children...)
	case slog.KindAny:
		// Preserve TextHandler's TextAppender/TextMarshaler/Stringer
		// presentation, including redaction. Reflecting the original object
		// into JSON could reveal fields its text representation hides.
		text, present := snapshotLogAny(attr.Value)
		if !present {
			return slog.Attr{}
		}
		attr.Value = slog.StringValue(text)
	}
	return attr
}

// opaqueLogFormatter is borrowed exclusively, so caller formatting may itself
// log without waiting for a lock held by the outer record.
type opaqueLogFormatter struct {
	handler *slog.TextHandler
	encoded string
}

var opaqueLogFormatters = sync.Pool{New: func() any {
	formatter := &opaqueLogFormatter{}
	formatter.handler = slog.NewTextHandler(formatter, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			if attr.Key != "value" {
				return slog.Attr{}
			}
			return attr
		},
	})
	return formatter
}}

func (f *opaqueLogFormatter) Write(p []byte) (int, error) {
	f.encoded = string(p)
	return len(p), nil
}

func snapshotLogAny(value slog.Value) (text string, present bool) {
	// The borrowed formatter MUST stay exclusive until its output is detached.
	formatter, ok := opaqueLogFormatters.Get().(*opaqueLogFormatter)
	if !ok {
		panic("BUG: opaqueLogFormatters holds a value its New never makes")
	}
	record := slog.NewRecord(time.Time{}, slog.LevelInfo, "", 0)
	record.AddAttrs(slog.Attr{Key: "value", Value: value})
	// TextHandler encodes formatting failures in the value. Its only returned
	// error is from Write, and this owned sink always succeeds.
	_ = formatter.handler.Handle(context.Background(), record)
	encoded := formatter.encoded
	formatter.encoded = ""
	// Put MUST follow detaching the output and clearing the reusable sink.
	opaqueLogFormatters.Put(formatter)
	// TextHandler omits some values, including nil and empty *slog.Source.
	// Preserve that omission rather than inventing an empty string field.
	if encoded == "\n" {
		return "", false
	}
	encoded = encoded[len("value=") : len(encoded)-1]
	if len(encoded) >= 2 && encoded[0] == '"' {
		encoded = unquoteValue(encoded[1 : len(encoded)-1])
	}
	return encoded, true
}

// logAttributeCapture owns the JSON handler's one-write-per-record output.
// Derived handlers share this sink, so encode MUST hold mu across Handle and
// taking the result. Write MUST only be called by that protected Handle.
type logAttributeCapture struct {
	mu      sync.Mutex
	encoded string
}

func (c *logAttributeCapture) encode(ctx context.Context, handler slog.Handler, record slog.Record) (string, error) { //nolint:gocritic // slog.Handler takes Record by value.
	c.mu.Lock()
	defer c.mu.Unlock()
	err := handler.Handle(ctx, record)
	encoded := c.encoded
	c.encoded = ""
	return encoded, err
}

func (c *logAttributeCapture) Write(p []byte) (int, error) {
	// The formatter reuses its bytes. This single retained copy makes every
	// ring entry independent without decoding or allocating maps on the log path.
	c.encoded = string(p)
	return len(p), nil
}

// globalLogRing is the singleton log ring for CLI queries and pending syslog delivery.
var globalLogRing = newBoundedLogRing(DefaultBufferMaxEntries, DefaultBufferMaxMemory)

// GlobalLogRing returns the global log ring buffer.
func GlobalLogRing() *LogRing {
	return globalLogRing
}
