// Design: docs/architecture/plugin/rib-storage-design.md -- ASPA route tracker for re-validation
// Overview: rpki.go -- plugin tracking routes for ASPA re-validation on cache change
// Related: aspa_cache.go -- cache whose changes trigger re-validation
package rpki

import (
	"slices"
	"sync"
)

// rpkiSource records the original UPDATE actor, never selecting authority.
// Its zero value names an unowned observation. Nonzero actor fields are copied
// from the received event; neither an address nor a later callback supplies one.
// A stored key is immutable for its whole received lifetime.
type rpkiSource struct {
	owner      uint64
	connection uint64
}

// routeKey identifies one original actor's received path. Reconnects and
// same-address siblings are distinct even when their native path IDs are zero.
type routeKey struct {
	source   rpkiSource
	peerAddr string
	family   string
	prefix   string
	pathID   uint32
}

// trackedRoute holds the data needed for ASPA re-validation.
type trackedRoute struct {
	key      routeKey
	peerName string
	// peerGroup is the group the source session belongs to, empty for a standalone
	// peer. Re-validation re-dispatches a decision with no UPDATE in hand, and
	// buildDecisions resolves a session created from a listen-range group by its
	// group's name. Not part of routeKey: it identifies the SESSION's config,
	// never the route.
	peerGroup string
	peerASN   uint32
	msgID     uint64
	path      []uint32 // owned copy of normalized AS_PATH
	aspaState uint8
	mode      aspaMode
	noLLGR    bool
	retained  bool
	// neighbor re-applies the neighbor-AS step on every re-validation: a
	// route that failed it stays Invalid whatever the cache later holds.
	neighbor aspaNeighbor
}

// maxTrackedRoutes bounds tracker memory.
const maxTrackedRoutes = 1_000_000

// aSPATracker tracks active routes with their normalized AS_PATH for ASPA re-validation.
// Maintains a reverse index (customer-AS -> route keys) for efficient re-validation
// when ASPA cache data changes.
type aSPATracker struct {
	routes       map[routeKey]*trackedRoute
	reverseIndex map[uint32]map[routeKey]struct{}
	// maxEntries overrides maxTrackedRoutes when positive (for unit tests).
	maxEntries int
	// overflowed is true once a route was dropped at capacity; cleared by clear.
	overflowed bool
	mu         sync.Mutex
}

func (t *aSPATracker) limit() int {
	if t.maxEntries > 0 {
		return t.maxEntries
	}
	return maxTrackedRoutes
}

// overflowStatus reports whether the ASPA route tracker dropped routes at
// capacity, along with its current size and limit. Safe for concurrent use.
func (t *aSPATracker) overflowStatus() (full bool, size, limit int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overflowed, len(t.routes), t.limit()
}

// newASPATracker creates an empty route tracker.
func newASPATracker() *aSPATracker {
	return &aSPATracker{
		routes:       make(map[routeKey]*trackedRoute),
		reverseIndex: make(map[uint32]map[routeKey]struct{}),
	}
}

// Track adds or updates a tracked route. Stores an owned copy of the path.
// The path slice MUST NOT be retained from WireUpdate buffers.
func (t *aSPATracker) Track(rt trackedRoute) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if existing, ok := t.routes[rt.key]; ok {
		if rt.msgID != 0 && existing.msgID > rt.msgID {
			return
		}
		t.removeFromIndexLocked(existing)
	} else if len(t.routes) >= t.limit() {
		t.overflowed = true
		logger().Warn("aspa: tracker full, dropping route",
			"code", codeDoctorRPKITableFull,
			"peer", rt.key.peerAddr, "family", rt.key.family, "prefix", rt.key.prefix,
			"size", len(t.routes), "limit", t.limit())
		return
	}

	rt.path = slices.Clone(rt.path)
	t.routes[rt.key] = &rt
	t.addToIndexLocked(&rt)
}

// Remove deletes a withdrawal's generation, never a newer config snapshot.
func (t *aSPATracker) Remove(key routeKey, msgID uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	existing, ok := t.routes[key]
	if !ok || (msgID != 0 && existing.msgID > msgID) {
		return
	}
	t.removeFromIndexLocked(existing)
	delete(t.routes, key)
}

// removeOwner is terminal Peer removal, not a physical DOWN wildcard.
// The caller MUST supply the original nonzero owner from the removed event.
func (t *aSPATracker) removeOwner(owner uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, route := range t.routes {
		if key.source.owner != owner {
			continue
		}
		t.removeFromIndexLocked(route)
		delete(t.routes, key)
	}
}

func (t *aSPATracker) clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	clear(t.routes)
	clear(t.reverseIndex)
	t.overflowed = false
}

// revalidate re-verifies routes affected by ASPA cache changes.
// Returns routes whose ASPA state changed (for event emission).
func (t *aSPATracker) revalidate(cache *aSPACache, changedCustomers []uint32) []trackedRoute {
	t.mu.Lock()
	defer t.mu.Unlock()

	affected := make(map[routeKey]struct{})
	for _, customerAS := range changedCustomers {
		if keys, ok := t.reverseIndex[customerAS]; ok {
			for k := range keys {
				affected[k] = struct{}{}
			}
		}
	}

	var changed []trackedRoute
	for key := range affected {
		rt, ok := t.routes[key]
		if !ok {
			continue
		}
		newState := rt.neighbor.verify(verifyASPAPath(cache, rt.path, rt.mode), rt.path)
		if newState != rt.aspaState {
			rt.aspaState = newState
			changed = append(changed, *rt)
		}
	}

	return changed
}

// Count returns the number of tracked routes.
func (t *aSPATracker) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.routes)
}

// addToIndexLocked adds a route to the reverse index for all ASNs in its path.
func (t *aSPATracker) addToIndexLocked(rt *trackedRoute) {
	for _, asn := range rt.path {
		if t.reverseIndex[asn] == nil {
			t.reverseIndex[asn] = make(map[routeKey]struct{})
		}
		t.reverseIndex[asn][rt.key] = struct{}{}
	}
}

// removeFromIndexLocked removes a route from the reverse index.
func (t *aSPATracker) removeFromIndexLocked(rt *trackedRoute) {
	for _, asn := range rt.path {
		if keys, ok := t.reverseIndex[asn]; ok {
			delete(keys, rt.key)
			if len(keys) == 0 {
				delete(t.reverseIndex, asn)
			}
		}
	}
}
