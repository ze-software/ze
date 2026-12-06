// Design: docs/architecture/doctor-and-health-checks.md -- actual cache consumers still owing acknowledgement.
package reactor

import (
	"maps"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// cacheRecipientIndex is protected by the cache mutex. Normal delivery adds
// or clears a bit in the existing entry. Beyond 64 registered consumers the
// additional consumers own sparse pages, one word for 64 message IDs.
type cacheRecipientIndex struct {
	bits  map[string]uint64
	used  uint64
	extra map[string]map[uint64]uint64
}

type cacheEviction struct {
	at    time.Time
	id    uint64
	names []string
}

func (idx *cacheRecipientIndex) register(name string) {
	if idx.used != ^uint64(0) {
		if idx.bits == nil {
			idx.bits = make(map[string]uint64)
		}
		mask := uint64(1) << bits.TrailingZeros64(^idx.used)
		idx.used |= mask
		idx.bits[name] = mask
		return
	}
	if idx.extra == nil {
		idx.extra = make(map[string]map[uint64]uint64)
	}
	idx.extra[name] = make(map[uint64]uint64)
}

func updateRecipientPage(page map[uint64]uint64, id uint64, present bool) {
	key, mask := id>>6, uint64(1)<<(id&63)
	if present {
		page[key] |= mask
	} else if word := page[key] &^ mask; word == 0 {
		delete(page, key)
	} else {
		page[key] = word
	}
}

func (idx *cacheRecipientIndex) mark(e *cacheEntry, id uint64, name string, present bool) {
	if bit := idx.bits[name]; bit != 0 {
		if present {
			e.owedNames |= bit
		} else {
			e.owedNames &^= bit
		}
	} else if page := idx.extra[name]; page != nil {
		updateRecipientPage(page, id, present)
	}
}

func (idx *cacheRecipientIndex) forgetOverflow(id uint64) {
	for _, page := range idx.extra {
		updateRecipientPage(page, id, false)
	}
}

func (c *RecentUpdateCache) reserveRecipientLocked(e *cacheEntry, id uint64, name string) {
	if id <= c.consumerFloor[name] {
		return
	}
	if _, unordered := c.unorderedBit[name]; !unordered && id <= c.pluginLastAck[name] {
		return
	}
	c.recipients.mark(e, id, name, true)
}

// NoteCacheDelivery reserves this name before the dispatcher hands the event
// to its handler. A refused delivery clears the reservation before Activate.
// A doctor reader never sees reservations before delivery has finished.
func (c *RecentUpdateCache) NoteCacheDelivery(id uint64, name string, present bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries.Get(id)
	if !ok {
		return
	}
	if e.aborted {
		return
	}
	if !e.pending {
		return
	}
	if present {
		c.reserveRecipientLocked(e, id, name)
		return
	}
	c.recipients.mark(e, id, name, false)
}

// NoteCacheDeliveries reserves every eligible name for each retained UPDATE in
// ids under a single cache mutex acquisition, matching repeated
// NoteCacheDelivery(id, name, true) calls without per-consumer lock contention.
func (c *RecentUpdateCache) NoteCacheDeliveries(ids []uint64, names []string) {
	if len(ids) == 0 {
		return
	}
	if len(names) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		e, ok := c.entries.Get(id)
		if !ok {
			continue
		}
		if e.aborted {
			continue
		}
		if !e.pending {
			continue
		}
		for _, name := range names {
			c.reserveRecipientLocked(e, id, name)
		}
	}
}

// SameCacheTracker reports whether other refers to this exact cache instance
// without performing a potentially panicking interface equality check on
// non-comparable test doubles.
func (c *RecentUpdateCache) SameCacheTracker(other types.CacheDeliveryTracker) bool {
	o, ok := other.(*RecentUpdateCache)
	return ok && o == c
}

func (c *RecentUpdateCache) unregisterCacheRecipient(name string) bool {
	idx := &c.recipients
	bit := idx.bits[name]
	if bit == 0 {
		owed := len(idx.extra[name]) != 0
		delete(idx.extra, name)
		return owed
	}
	var owed bool
	// Clear every occurrence before lending this bit to a new registration.
	c.entries.Range(func(_ uint64, _ uint64, e *cacheEntry) bool {
		owed = owed || e.owedNames&bit != 0
		e.owedNames &^= bit
		return true
	})
	delete(idx.bits, name)
	idx.used &^= bit
	return owed
}

func (c *RecentUpdateCache) owedCacheNames(id uint64, e *cacheEntry) []string {
	var names []string
	if e.owedNames != 0 {
		for name, bit := range c.recipients.bits {
			if e.owedNames&bit != 0 {
				names = append(names, name)
			}
		}
	}
	for name, page := range c.recipients.extra {
		if page[id>>6]&(uint64(1)<<(id&63)) != 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// pressureFinding combines occupancy, current named debt and a recent forced
// eviction. Age alone never accuses a process holding no pending plugin ack:
// a retain belongs to its caller and has no implied plugin identity.
func (c *RecentUpdateCache) pressureFinding() (diagnostic.Diagnostic, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entries, limit := c.entries.Len(), c.maxEntries
	now := c.clock.Now()
	pressure := limit > 0 && entries > limit
	evicted := !c.lastEviction.at.IsZero() && now.Sub(c.lastEviction.at) <= c.safetyValve
	var debt uint64
	var overflows map[string]bool
	c.entries.Range(func(id uint64, _ uint64, entry *cacheEntry) bool {
		if entry.pending {
			return true
		}
		if entry.aborted {
			return true
		}
		if entry.pendingConsumers == 0 {
			return true
		}
		if !pressure && !evicted && now.Sub(entry.retainedAt) < c.safetyValve {
			return true
		}
		debt |= entry.owedNames
		for name, page := range c.recipients.extra {
			if page[id>>6]&(uint64(1)<<(id&63)) != 0 {
				if overflows == nil {
					overflows = make(map[string]bool)
				}
				overflows[name] = true
			}
		}
		return true
	})
	if !pressure && !evicted && debt == 0 && len(overflows) == 0 {
		return diagnostic.Diagnostic{}, false
	}
	names := slices.Collect(maps.Keys(overflows))
	for name, bit := range c.recipients.bits {
		if debt&bit != 0 {
			names = append(names, name)
		}
	}
	message := "The recent BGP UPDATE cache holds " + strconv.Itoa(entries) + " entries. Soft limit: " + strconv.Itoa(limit) + "."
	if len(names) > 0 {
		slices.Sort(names)
		message += " Pending acknowledgements: " + strings.Join(names, ", ") + "."
	}
	if evicted {
		message += " Last forced eviction: UPDATE " + textbuf.StringUint(c.lastEviction.id) + " at " + c.lastEviction.at.UTC().Format(time.RFC3339) + "."
		if len(c.lastEviction.names) > 0 {
			message += " Consumers still owing that UPDATE: " + strings.Join(c.lastEviction.names, ", ") + "."
		}
	}
	return liveDiagnostic(codeDoctorBGPCachePressure, diagnostic.SeverityWarning, message, fixCachePressure), true
}

func (c *RecentUpdateCache) ackTrackingFindings() []diagnostic.Diagnostic {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var rows []diagnostic.Diagnostic
	for name, slot := range c.unorderedBit {
		if slot == 0 {
			rows = append(rows, liveDiagnostic(codeDoctorBGPCacheAckTracking, diagnostic.SeverityWarning,
				"Unordered cache consumer "+name+" has no acknowledgement tracking slot. On unregister, retained UPDATEs must wait for the safety valve.", fixCachePressure))
		}
	}
	return rows
}
