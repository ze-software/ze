// Design: docs/architecture/plugin/rib-storage-design.md — RIB storage internals

package storage

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/family"
)

// PeerRIB is the Adj-RIB-In for one peer.
// Each peer has its own RIB with per-attribute-type deduplication.
// Routes are stored individually with RouteEntry containing per-attr handles.
type PeerRIB struct {
	peerAddr string
	// peerAddress is immutable display/selection metadata of an IP-based
	// store. Composite protocol names keep the invalid, unrecorded value.
	// It is never a configured Peer owner or a source-session receipt.
	peerAddress netip.Addr
	metricName  string // NameInMetrics
	mu          sync.RWMutex
	families    map[family.Family]*FamilyRIB
	addPath     map[family.Family]bool // ADD-PATH negotiated per family

	// policyDeniedThrough is the source-policy epoch at or below which an
	// applied import denial makes this peer's routes ineligible. Zero is no
	// denial, which is a guard: rpc.SourcePolicyInput.Validate refuses a zero
	// captured epoch, so no denial can be recorded as zero.
	policyDeniedThrough atomic.Uint64
}

// NewAddressPeerRIB captures a concrete address once at an IP input boundary.
// Invalid input returns no store. The owner MUST call Release when the store
// is no longer needed. Retained route snapshots own independent references
// that their holders MUST release separately.
func NewAddressPeerRIB(address netip.Addr) (*PeerRIB, error) {
	if !address.IsValid() {
		return nil, errors.New("RIB source address is invalid; supply a concrete IP address")
	}
	routes := NewPeerRIB(address.String())
	routes.peerAddress = address
	return routes, nil
}

// PeerAddress returns this store's original typed display metadata, never an
// address parsed from a protocol name. Invalid means no IP observation was
// recorded by the generic constructor. It is immutable and safe concurrently.
func (r *PeerRIB) PeerAddress() netip.Addr { return r.peerAddress }

// NameInMetrics sets the name that the metrics have for this peer, empty for one
// that the configuration does not have. It MUST be called before the store is
// shared, because nothing guards the name.
func (r *PeerRIB) NameInMetrics(name string) { r.metricName = name }

// MetricName answers the name of NameInMetrics.
func (r *PeerRIB) MetricName() string { return r.metricName }

// NewPeerRIB creates a new PeerRIB for the given peer.
func NewPeerRIB(peerAddr string) *PeerRIB {
	return &PeerRIB{
		peerAddr: peerAddr,
		families: make(map[family.Family]*FamilyRIB),
		addPath:  make(map[family.Family]bool),
	}
}

// IsAddPath returns whether ADD-PATH is configured for a family.
//
// It takes this type's read lock, so it MUST NOT be called from inside an
// Iterate or Modify callback, which run with that lock already held. A Go
// RWMutex is not reentrant: a writer arriving between the two acquisitions
// blocks the second one, and the iteration then waits for a lock the writer
// cannot get because the iteration still holds the first. Read the flags before
// the walk starts, with AddPathFamilies.
func (r *PeerRIB) IsAddPath(fam family.Family) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.addPath[fam]
}

// AddPathFamilies reports the ADD-PATH state of every family this RIB has been
// told about, as a copy the caller owns.
//
// It exists so a walk can read the flags BEFORE it starts iterating. Reading
// them one at a time from inside the iteration is the deadlock IsAddPath names,
// and it is reachable from a show command running beside a withdrawal.
func (r *PeerRIB) AddPathFamilies() map[family.Family]bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	families := make(map[family.Family]bool, len(r.addPath))
	maps.Copy(families, r.addPath)
	return families
}

// SetAddPath configures ADD-PATH for a family.
// Must be called before inserting routes for that family.
func (r *PeerRIB) SetAddPath(fam family.Family, enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addPath[fam] = enabled
}

// Insert adds an NLRI with its attributes to the RIB.
// Creates the family RIB if it doesn't exist.
// The route is stored with no change time and so has no age
// (FamilyRIB.Insert); a caller that holds the reading of the message it is
// storing calls InsertAt. It reports whether the route is stored.
func (r *PeerRIB) Insert(fam family.Family, attrBytes, nlriBytes []byte) bool {
	return r.InsertAt(fam, attrBytes, nlriBytes, RouteTimeUnrecorded) == nil
}

// InsertAt is Insert for a caller that holds changedAt, the route clock
// reading of the message being stored. The reading is written on a route this
// call stores new or replaces, and an equal re-announcement keeps the stored
// one. An error says that the announced route is not stored
// (FamilyRIB.InsertAt).
func (r *PeerRIB) InsertAt(fam family.Family, attrBytes, nlriBytes []byte, changedAt RouteTime) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib := r.getOrCreateFamily(fam)
	return rib.InsertAt(attrBytes, nlriBytes, changedAt)
}

// InsertEntry adds an NLRI using a pre-parsed RouteEntry.
// The caller parsed attributes once via ParseRouteEntry and reuses the same
// entry for each NLRI in the UPDATE. InsertEntry takes its own reference
// via AddRef internally. entry.ChangedAt is the reading of the message, kept
// or stored as FamilyRIB.InsertEntry states. An error says that the announced
// route is not stored (FamilyRIB.InsertAt).
func (r *PeerRIB) InsertEntry(fam family.Family, entry RouteEntry, fp uint64, attrLen uint32, nlriBytes []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib := r.getOrCreateFamily(fam)
	return rib.InsertEntry(nlriBytes, entry, fp, attrLen)
}

// Remove removes the path an NLRI in announcement framing names, the form
// Iterate hands back (FamilyRIB.Remove). Returns true if the path existed.
func (r *PeerRIB) Remove(fam family.Family, nlriBytes []byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib, exists := r.families[fam]
	if !exists {
		return false
	}
	return rib.Remove(nlriBytes)
}

// RemoveFamilyMatching selects and removes paths under the same storage lock as
// InsertEntry. match borrows the current entry. For each successful removal,
// removed receives owned NLRI bytes, the removed message ID and ADD-PATH state.
// Neither callback may call a PeerRIB method or publish/dispatch external work.
func (r *PeerRIB) RemoveFamilyMatching(fam family.Family, match func(RouteEntry) bool, removed func([]byte, uint64, bool)) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib := r.families[fam]
	if rib == nil {
		return 0
	}
	type selectedRoute struct {
		nlri    []byte
		message uint64
	}
	var selected []selectedRoute
	rib.IterateEntry(func(raw []byte, entry RouteEntry) bool {
		if match(entry) {
			selected = append(selected, selectedRoute{nlri: slices.Clone(raw), message: entry.MsgID})
		}
		return true
	})
	count := 0
	for _, route := range selected {
		if rib.Remove(route.nlri) {
			count++
			removed(route.nlri, route.message, rib.addPath)
		}
	}
	return count
}

// Withdraw removes the path an NLRI split from a received withdrawal names
// (FamilyRIB.Withdraw). Returns true if the path existed.
func (r *PeerRIB) Withdraw(fam family.Family, nlriBytes []byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib, exists := r.families[fam]
	if !exists {
		return false
	}
	return rib.Withdraw(nlriBytes)
}

// Lookup finds the RouteEntry for an NLRI.
// Returns (entry, true) if found, (zero RouteEntry, false) otherwise.
// The returned entry is a copy, and its attribute references are NOT retained: they
// stay live only while this RIB still holds the route. A caller that
// dereferences them after this returns MUST use LookupRetained instead.
func (r *PeerRIB) Lookup(fam family.Family, nlriBytes []byte) (RouteEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists {
		return RouteEntry{}, false
	}
	return rib.lookupEntry(nlriBytes)
}

// AppendPrefixPathsRetained appends every path this peer holds for pfx to dst,
// retaining its entry and label handles under the storage lock. It reports
// whether the family is stored with ADD-PATH, which says how each
// path's own NLRI key is formed: the path identifier then the prefix, or the
// prefix alone.
//
// Best-path selection asks by prefix, never by another session's wire key. A key
// carries the sender's ADD-PATH framing, and a peer stored the other way would
// read it as a different prefix: four path-id octets parse as a zero-length
// prefix, which turned a non-ADD-PATH peer's default route into a candidate for
// an ADD-PATH prefix.
//
// The caller MUST Release each appended PrefixPath after its last read, or
// transfer both Entry and Labels to another owner. Existing elements of dst are
// unchanged. Retention follows LookupRetained: peerMu does not protect handles
// from UPDATE mutations under this storage lock.
func (r *PeerRIB) AppendPrefixPathsRetained(fam family.Family, pfx netip.Prefix, dst []PrefixPath) ([]PrefixPath, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists {
		return dst, false
	}
	return rib.appendPrefixPathsRetained(pfx, dst), rib.addPath
}

// AppendKeyPathsRetained appends every path this peer holds for a non-CIDR
// route to dst, retaining its entry under the storage lock. It reports whether
// the family uses ADD-PATH: the path identifier then the key, or the key alone.
// key carries no path identifier.
//
// key is a RouteKey result. Best-path selection asks every peer by the route key, never by another
// session's wire NLRI, for the reason AppendPrefixPathsRetained states: the four path-id
// octets of an ADD-PATH key would keep a route from ever meeting the same route
// held by a session without ADD-PATH.
//
// The caller MUST Release each appended PrefixPath after its last read, or
// transfer its handles to another owner. Existing elements of dst are unchanged.
func (r *PeerRIB) AppendKeyPathsRetained(fam family.Family, key []byte, dst []PrefixPath) ([]PrefixPath, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists {
		return dst, false
	}
	return rib.appendKeyPathsRetained(key, dst), rib.addPath
}

// LookupRetained finds the RouteEntry for an NLRI and takes a reference to its
// attribute references before this lock is given back, so the caller MAY dereference
// those handles afterwards.
//
// The caller MUST call Release on the returned entry, exactly once, whatever it
// does with it. An unreleased entry holds pool slots for the life of the
// process, so the acquisition and the release belong in one function with the
// release deferred.
//
// It exists because Lookup's copy is safe to HOLD and unsafe to READ once the
// lock is gone. Remove releases an entry's handles under this lock alone
// (FamilyRIB.Remove), and the table gives the position of a value that nothing
// references to another value once no marked read can see it (package attrtable).
// So a reader that holds neither a reference nor a mark after the lock is given
// back can read another route's attributes rather than an error, and
// no lock outside this type prevents it: RIBManager.peerMu protects the
// peer-keyed maps and not the routes inside a PeerRIB.
//
// This is the read for a walk that must not hold a lock across a socket write.
func (r *PeerRIB) LookupRetained(fam family.Family, nlriBytes []byte) (RouteEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists {
		return RouteEntry{}, false
	}
	entry, found := rib.lookupEntry(nlriBytes)
	if !found {
		return RouteEntry{}, false
	}
	if err := entry.AddRef(); err != nil {
		// The pool is shut down or the handle is already dead. Reporting no
		// entry is what the caller can act on; handing back one whose handles
		// nothing retains would be the read this method exists to refuse.
		return RouteEntry{}, false
	}
	return entry, true
}

// Len returns the total number of NLRIs across all families.
func (r *PeerRIB) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	total := 0
	for _, rib := range r.families {
		total += rib.Len()
	}
	return total
}

// FamilyLen returns the number of NLRIs for a specific family.
func (r *PeerRIB) FamilyLen(fam family.Family) int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists {
		return 0
	}
	return rib.Len()
}

// DestinationLen reports one count per route identity in each address
// family. A zero family selects all families.
func (r *PeerRIB) DestinationLen(fam family.Family) int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if fam != (family.Family{}) {
		if table := r.families[fam]; table != nil {
			return table.DestinationLen()
		}
		return 0
	}
	total := 0
	for _, table := range r.families {
		total += table.DestinationLen()
	}
	return total
}

// Iterate calls fn for each NLRI with its family and RouteEntry.
// Stops if fn returns false.
//
// fn runs with this type's read lock held, so it MUST NOT call a method that
// takes that lock again: IsAddPath states the deadlock the second acquisition
// reaches.
func (r *PeerRIB) Iterate(fn func(fam family.Family, nlriBytes []byte, entry RouteEntry) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for fam, rib := range r.families {
		shouldContinue := true
		rib.IterateEntry(func(nlriBytes []byte, entry RouteEntry) bool {
			shouldContinue = fn(fam, nlriBytes, entry)
			return shouldContinue
		})
		if !shouldContinue {
			return
		}
	}
}

// sortedFamiliesMax sizes the stack buffer IterateSorted orders families in.
// Typical BGP/BMP peers carry a handful of families (IPv4/IPv6 unicast,
// multicast, labeled, FlowSpec); a peer with more still works at one allocation.
const sortedFamiliesMax = 8

// IterateSorted is like Iterate but families are visited in family order and
// CIDR families are visited in sorted prefix order. Use for user-facing output;
// Iterate for internal processing.
//
// fn runs with this type's read lock held, and owes it the same obligation
// Iterate states.
func (r *PeerRIB) IterateSorted(fn func(fam family.Family, nlriBytes []byte, entry RouteEntry) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var buf [sortedFamiliesMax]family.Family
	families := buf[:0]
	for fam := range r.families {
		families = append(families, fam)
	}
	slices.SortFunc(families, compareFamilies)

	for _, fam := range families {
		rib := r.families[fam]
		shouldContinue := true
		rib.iterateEntrySorted(func(nlriBytes []byte, entry RouteEntry) bool {
			shouldContinue = fn(fam, nlriBytes, entry)
			return shouldContinue
		})
		if !shouldContinue {
			return
		}
	}
}

// IterateFamily calls fn for each NLRI in a specific family.
// Stops if fn returns false.
func (r *PeerRIB) IterateFamily(fam family.Family, fn func(nlriBytes []byte, entry RouteEntry) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists {
		return
	}
	rib.IterateEntry(fn)
}

// IterateFamilySorted is like IterateFamily but in sorted prefix order.
func (r *PeerRIB) IterateFamilySorted(fam family.Family, fn func(nlriBytes []byte, entry RouteEntry) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists {
		return
	}
	rib.iterateEntrySorted(fn)
}

// coveringFamiliesMax sizes the stack buffer IterateCovering and IterateExact
// order families in. Three CIDR families hold an address of one IP version
// (unicast, multicast, labeled unicast, IsCIDRFamily), so the buffer never
// grows on this RIB; a larger set still works and costs one allocation.
const coveringFamiliesMax = 4

// IterateCovering calls fn for every stored path whose prefix contains addr,
// the most specific prefix first across all of this peer's families, with
// every ADD-PATH path of each prefix. Two families holding a prefix of the
// same length answer it in family order. Stops if fn returns false.
//
// The order is one order for the peer, not one per family, because that is
// what the looking glass and the CLI reference promise: a peer holding
// 10.0.0.0/8 as unicast and 10.1.0.0/16 as multicast answers the /16 first,
// and a default route comes last whatever its family.
//
// It reads only the trie entries on the path to addr, never the whole table,
// which is what lets a looking glass on a full table answer an address lookup.
// With one family, that family's trie walk (FamilyRIB.iterateCovering) already
// yields the order. With several, each prefix length from the longest down is
// asked of each family (FamilyRIB.iterateExact): a length names the one prefix
// of it that contains addr, so the read is bounded by 33 or 129 lengths per
// family, never by the table size. Families with no prefixes (the non-CIDR
// ones) and families of the other IP version contribute nothing.
//
// fn runs with this type's read lock held, and owes it the same obligation
// Iterate states.
func (r *PeerRIB) IterateCovering(addr netip.Addr, fn func(fam family.Family, nlriBytes []byte, entry RouteEntry) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var buf [coveringFamiliesMax]family.Family
	families := r.appendAddressFamilies(buf[:0], addr)
	if len(families) == 1 {
		fam := families[0]
		r.families[fam].iterateCovering(addr, func(nlriBytes []byte, entry RouteEntry) bool {
			return fn(fam, nlriBytes, entry)
		})
		return
	}
	// An invalid address contains no prefix, as store.Store.Covering answers
	// for the one-family case: an empty answer, not a lookup of the zero prefix.
	if !addr.IsValid() {
		return
	}
	// A route prefix carries no zone, so the lengths are asked of the address
	// without one. Bounded by the address length: bits runs from 32 or 128 down
	// to 0.
	host := addr.WithZone("")
	for bits := host.BitLen(); bits >= 0; bits-- {
		pfx := netip.PrefixFrom(host, bits).Masked()
		for _, fam := range families {
			keepGoing := r.families[fam].iterateExact(pfx, func(nlriBytes []byte, entry RouteEntry) bool {
				return fn(fam, nlriBytes, entry)
			})
			if !keepGoing {
				return
			}
		}
	}
}

// IterateExact calls fn for every stored path whose prefix is pfx itself:
// family by family in family order, with every ADD-PATH path of the prefix.
// Stops if fn returns false. pfx MUST be masked (pfx == pfx.Masked()), as the
// store keys its entries by the masked prefix and an unmasked one names none.
//
// It reads one trie entry per family (FamilyRIB.iterateExact), never the whole
// table and never a longer prefix that shares pfx's leading text, which is what
// the `prefix` text filter cannot promise. Families with no prefixes (the
// non-CIDR ones) and families of the other IP version contribute nothing.
//
// fn runs with this type's read lock held, and owes it the same obligation
// Iterate states.
func (r *PeerRIB) IterateExact(pfx netip.Prefix, fn func(fam family.Family, nlriBytes []byte, entry RouteEntry) bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var buf [coveringFamiliesMax]family.Family
	for _, fam := range r.appendAddressFamilies(buf[:0], pfx.Addr()) {
		keepGoing := r.families[fam].iterateExact(pfx, func(nlriBytes []byte, entry RouteEntry) bool {
			return fn(fam, nlriBytes, entry)
		})
		if !keepGoing {
			return
		}
	}
}

// appendAddressFamilies appends to dst, in family order, this peer's CIDR
// families of addr's IP version: the families IterateCovering and IterateExact
// read. The families map yields in a different order on every run, and a
// streamed answer cannot sort its rows afterwards, so the few families that can
// answer are put in order first. Caller MUST hold r.mu.
func (r *PeerRIB) appendAddressFamilies(dst []family.Family, addr netip.Addr) []family.Family {
	start := len(dst)
	for fam, rib := range r.families {
		if !rib.cidr {
			continue
		}
		if familyHoldsAddress(fam, addr) {
			dst = append(dst, fam)
		}
	}
	slices.SortFunc(dst[start:], compareFamilies)
	return dst
}

// compareFamilies orders two families as family.FamilyLess does, in the form
// slices.SortFunc takes.
func compareFamilies(a, b family.Family) int {
	if family.FamilyLess(a, b) {
		return -1
	}
	if family.FamilyLess(b, a) {
		return 1
	}
	return 0
}

// ModifyFamilyEntry calls fn with a pointer to the entry for the given NLRI in the given family.
// fn may mutate the entry. Returns false if the NLRI does not exist.
func (r *PeerRIB) ModifyFamilyEntry(fam family.Family, nlriBytes []byte, fn func(entry *RouteEntry)) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib, exists := r.families[fam]
	if !exists {
		return false
	}
	return rib.modifyEntry(nlriBytes, fn)
}

// ModifyFamilyAll calls fn with a pointer to each entry in the given family.
// fn may mutate entries.
func (r *PeerRIB) ModifyFamilyAll(fam family.Family, fn func(entry *RouteEntry)) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if rib, exists := r.families[fam]; exists {
		rib.ModifyAll(fn)
	}
}

// ModifyFamilyAllKeyed calls fn with the NLRI key and a pointer to each entry.
func (r *PeerRIB) ModifyFamilyAllKeyed(fam family.Family, fn func(nlriBytes []byte, entry *RouteEntry)) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if rib, exists := r.families[fam]; exists {
		rib.ModifyAllKeyed(fn)
	}
}

// RetainFamilies releases all routes in families outside the supplied set.
// It changes the existing inventory atomically; it does not store another
// retention set. An empty set removes every family.
func (r *PeerRIB) RetainFamilies(families []family.Family) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for fam, rib := range r.families {
		if slices.Contains(families, fam) {
			continue
		}
		rib.Release()
		delete(r.families, fam)
	}
}

// Clear removes all routes from the RIB, releasing all attribute references.
func (r *PeerRIB) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, rib := range r.families {
		rib.Release()
	}
	r.families = make(map[family.Family]*FamilyRIB)
}

// Release frees the store's pool references and clears the RIB.
// The owner MUST call it when the store is no longer needed. Retained route
// snapshots keep their own references, which their holders MUST release separately.
func (r *PeerRIB) Release() {
	r.Clear()
}

// PeerAddr returns the peer address.
func (r *PeerRIB) PeerAddr() string {
	return r.peerAddr
}

// Families returns the list of families with routes.
func (r *PeerRIB) Families() []family.Family {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]family.Family, 0, len(r.families))
	for fam := range r.families {
		result = append(result, fam)
	}
	return result
}

// MarkFamilyStale marks all routes in a specific family at the given stale level.
// No-op if the family doesn't exist.
// RFC 7313 Section 4: "When a BGP speaker receives a BoRR message from a peer,
// it MUST mark all the routes with the given Address Family Identifier and
// Subsequent Address Family Identifier, <AFI, SAFI> [RFC2918], from that peer
// as stale."
func (r *PeerRIB) MarkFamilyStale(fam family.Family, level uint8) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if rib, exists := r.families[fam]; exists {
		rib.MarkStale(level)
	}
}

// markFamilyStale marks all routes in a specific family at the given stale level.
// No-op if the family doesn't exist.
func (r *PeerRIB) markFamilyStale(fam family.Family, level uint8) {
	r.MarkFamilyStale(fam, level)
}

// MarkAllStale marks all routes across all families at the given stale level.
func (r *PeerRIB) MarkAllStale(level uint8) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, rib := range r.families {
		rib.MarkStale(level)
	}
}

// PurgeFamilyStale deletes stale routes for a specific family.
// Returns the number of routes purged. No-op if family doesn't exist.
// RFC 4724 Section 4.2: purge stale routes on EOR receipt per family.
func (r *PeerRIB) PurgeFamilyStale(fam family.Family) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib, exists := r.families[fam]
	// refuse-by-default: guards PurgeAllStale -- an absent family holds zero stale routes
	if !exists {
		return 0
	}
	return rib.PurgeStale()
}

// PurgeAllStale deletes all stale routes across all families.
// Returns the total number of routes purged.
func (r *PeerRIB) PurgeAllStale() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	total := 0
	for _, rib := range r.families {
		total += rib.PurgeStale()
	}
	return total
}

// StaleCount returns the total number of stale routes across all families.
func (r *PeerRIB) StaleCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	total := 0
	for _, rib := range r.families {
		total += rib.StaleCount()
	}
	return total
}

// SetLabelsIfRouteExists stores MPLS labels as side-data for a CIDR NLRI
// (label-stripped), on the path the NLRI's path id names under ADD-PATH.
// Returns false if the family does not exist, is not labeled, the NLRI bytes
// are malformed, or under ADD-PATH the path is not stored: the caller then
// still owns ref and releases it.
func (r *PeerRIB) SetLabelsIfRouteExists(fam family.Family, nlriBytes []byte, ref pool.LabelsRef) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	rib, exists := r.families[fam]
	if !exists || !rib.isLabeled() {
		return false
	}
	pathID, pfx, ok := rib.parseNLRIKey(nlriBytes)
	if !ok {
		return false
	}
	return rib.SetLabels(pathID, pfx, ref)
}

// LookupLabels returns the reference to the MPLS label stack of a CIDR NLRI, of
// the path the NLRI's path id names under ADD-PATH. It names none for a path
// without labels and for one that is not stored.
func (r *PeerRIB) LookupLabels(fam family.Family, nlriBytes []byte) pool.LabelsRef {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rib, exists := r.families[fam]
	if !exists || !rib.isLabeled() {
		return pool.LabelsRef{}
	}
	pathID, pfx, ok := rib.parseNLRIKey(nlriBytes)
	if ok {
		return rib.LookupLabels(pathID, pfx)
	}
	return pool.LabelsRef{}
}

// getOrCreateFamily returns the FamilyRIB, creating if needed.
// Caller must hold write lock.
func (r *PeerRIB) getOrCreateFamily(fam family.Family) *FamilyRIB {
	rib, exists := r.families[fam]
	if !exists {
		addPath := r.addPath[fam]
		rib = newFamilyRIB(fam, addPath)
		r.families[fam] = rib
	}
	return rib
}

// DenySourcePolicyThrough marks every route stored with a source-policy epoch
// at or below epoch ineligible, in place: no route moves or is copied. The
// bound only rises, so a stale transaction cannot lower a later denial.
// Callers MUST serialize writers (bgp-rib holds peerMu); readers need no lock.
//
// RFC 8212 Section 3: "Routes contained in an Adj-RIB-In associated with an
// EBGP peer SHALL NOT be considered eligible in the Decision Process if no
// explicit Import Policy has been applied."
func (r *PeerRIB) DenySourcePolicyThrough(epoch uint64) {
	if epoch > r.policyDeniedThrough.Load() {
		r.policyDeniedThrough.Store(epoch)
	}
}

// SourcePolicyDeniedThrough is the current denial bound, zero for none. Safe
// for concurrent use.
func (r *PeerRIB) SourcePolicyDeniedThrough() uint64 { return r.policyDeniedThrough.Load() }

// RestoreSourcePolicyDenial puts back the bound an aborted apply raised from,
// previous, which SourcePolicyDeniedThrough read before that apply: the bound
// an earlier finalized transaction left stays, zero when there was none.
// Callers MUST serialize writers.
func (r *PeerRIB) RestoreSourcePolicyDenial(previous uint64) { r.policyDeniedThrough.Store(previous) }

// SourcePolicyEligible reports whether a route stored with epoch may enter the
// decision process. Safe for concurrent use.
//
// RFC 8212 Section 3.
func (r *PeerRIB) SourcePolicyEligible(epoch uint64) bool {
	bound := r.policyDeniedThrough.Load()
	return bound == 0 || epoch > bound
}
