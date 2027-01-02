// Design: docs/architecture/route-selection.md -- next-hop admission visibility and runtime doctor checks
// Related: rib.go, rib_next_hop.go, rib_remote.go, doctor_codes.go -- runtime doctor wiring and next-hop admission
package rib

import (
	"cmp"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	unresolvedNextHopDoctorName         = "bgp-rib-unresolved-next-hop"
	unresolvedSRv6SIDDoctorName         = "bgp-rib-unresolved-srv6-sid"
	nextHopMetricsDoctorName            = "bgp-rib-next-hop-metrics"
	unresolvedNextHopDoctorFix          = "ze show rib bgp | match next-hop-unresolvable"
	unresolvedSRv6SIDDoctorFix          = "ze show rib bgp | match srv6-sid-unresolvable"
	doctorSeverityWarning               = "warning"
	maxTrackedUnresolvedNextHops        = 4096
	maxUnresolvedDoctorSamples          = 5
	overflowSeenWords                   = 64
	overflowSeenMask             uint64 = overflowSeenWords*64 - 1
	fnvOffset64                  uint64 = 14695981039346656037
	fnvPrime64                   uint64 = 1099511628211
)

// unresolvedRouteKey identifies one route (CIDR prefix or non-CIDR route key)
// in the bounded unresolved-next-hop tracker.
type unresolvedRouteKey struct {
	fam    family.Family
	prefix netip.Prefix
	opaque string
}

// unresolvedEntryKey identifies one excluded path for a route by its owning
// source and ADD-PATH path identifier so same-address peer sessions stay
// isolated on purge.
type unresolvedEntryKey struct {
	route    unresolvedRouteKey
	owner    uint64
	peerAddr string
	pathID   uint32
	addPath  bool
}

// unresolvedEntryValue stores the operator-facing prefix and next hop for one
// tracked unresolved path. looped records that the next hop leads back to this
// router, so a route that stays excluded for that reason is reported once.
type unresolvedEntryValue struct {
	displayPrefix string
	nextHop       netip.Addr
	looped        bool
}

// unresolvedCandidate carries one forwarding candidate excluded by
// candidateNextHopResolved into unresolvedNextHopTracker.reconcileRoute.
// When displayPrefix is empty on a CIDR route, reconcileRoute formats
// route.prefix lazily only if the entry is stored within the tracker cap.
// looped means the next hop leads back to this router: it resolves through itself,
// or it is an address of this router (every candidate of selfExcludedNextHops).
type unresolvedCandidate struct {
	owner         uint64
	peerAddr      string
	pathID        uint32
	addPath       bool
	displayPrefix string
	nextHop       netip.Addr
	looped        bool
}

// unresolvedSample is a sortable snapshot entry formatted for doctor output.
type unresolvedSample struct {
	displayPrefix string
	nextHop       netip.Addr
	looped        bool
	peerAddr      string
	owner         uint64
	pathID        uint32
}

// unresolvedNextHopTracker records BGP routes currently excluded from Phase 2
// best-path selection by an unresolvable next hop.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex: callers may take it
// while holding peerMu or a bestPrev shard lock, and methods on this tracker
// NEVER acquire peerMu, remote.mu, a shard lock, or perform SDK/engine calls.
// Memory is strictly bounded to maxTrackedUnresolvedNextHops individual entries;
// exclusions beyond the cap are counted per peer owner using a fixed 4096-bit
// deduplication filter (512 bytes) so repeated re-announcements of an
// overflowed route do not inflate the count without growing entries.
type unresolvedNextHopTracker struct {
	total          atomic.Int64
	overflow       atomic.Int64
	mu             sync.Mutex
	entries        map[unresolvedEntryKey]unresolvedEntryValue
	byRoute        map[unresolvedRouteKey][]unresolvedEntryKey
	overflowByPeer map[bestPeer]int
	overflowOther  int
	overflowTotal  int
	overflowSeen   [overflowSeenWords]uint64
}

// hasOverflow reports whether any route exclusion is currently recorded beyond
// maxTrackedUnresolvedNextHops. Lock-free fast path for withdrawal cleanup.
func (t *unresolvedNextHopTracker) hasOverflow() bool {
	return t.overflow.Load() != 0
}

// reconcilePrefixRoute replaces the tracked unresolved set for a CIDR route. It
// returns the exclusions that reconcileRoute found to be newly looped.
func (t *unresolvedNextHopTracker) reconcilePrefixRoute(fam family.Family, prefix netip.Prefix, excluded []unresolvedCandidate) []unresolvedCandidate {
	if len(excluded) == 0 {
		if t.total.Load() == 0 {
			return nil
		}
	}
	return t.reconcileRoute(unresolvedRouteKey{fam: fam, prefix: prefix}, excluded)
}

// reconcileOpaqueRoute replaces the tracked unresolved set for a non-CIDR route.
// It returns the exclusions that reconcileRoute found to be newly looped.
func (t *unresolvedNextHopTracker) reconcileOpaqueRoute(fam family.Family, routeKey []byte, excluded []unresolvedCandidate) []unresolvedCandidate {
	if len(excluded) == 0 {
		if t.total.Load() == 0 {
			return nil
		}
	}
	return t.reconcileRoute(unresolvedRouteKey{fam: fam, opaque: string(routeKey)}, excluded)
}

// reconcileRoute replaces the tracked unresolved set of one route. It returns the
// exclusions that are looped now and were not at the last call, each with its
// displayPrefix set, so the caller logs each one once. It allocates for them alone.
// An exclusion beyond maxTrackedUnresolvedNextHops is not remembered, so it is
// never returned: it would come back on every best-path run.
func (t *unresolvedNextHopTracker) reconcileRoute(route unresolvedRouteKey, excluded []unresolvedCandidate) []unresolvedCandidate {
	t.mu.Lock()
	defer t.mu.Unlock()

	oldKeys := t.byRoute[route]
	if len(excluded) == 0 {
		if len(oldKeys) == 0 {
			return nil
		}
		for _, k := range oldKeys {
			delete(t.entries, k)
		}
		delete(t.byRoute, route)
		t.syncTotalLocked()
		return nil
	}

	var newLoops []unresolvedCandidate

	// Remove paths of this route that resolved or were withdrawn before
	// inserting replacements so a route changing next hop or peer reuses its
	// own tracker slot rather than overflowing unnecessarily.
	for _, oldKey := range oldKeys {
		if !containsExcludedKey(excluded, route, oldKey) {
			delete(t.entries, oldKey)
		}
	}

	if t.entries == nil {
		t.entries = make(map[unresolvedEntryKey]unresolvedEntryValue)
	}
	if t.byRoute == nil {
		t.byRoute = make(map[unresolvedRouteKey][]unresolvedEntryKey)
	}

	var newKeys []unresolvedEntryKey
	var prefixDisplay string
	for _, ex := range excluded {
		k := unresolvedEntryKey{
			route:    route,
			owner:    ex.owner,
			peerAddr: ex.peerAddr,
			pathID:   ex.pathID,
			addPath:  ex.addPath,
		}
		existing, exists := t.entries[k]
		canTrack := exists
		if !canTrack {
			canTrack = len(t.entries) < maxTrackedUnresolvedNextHops
		}
		if canTrack {
			if newKeys == nil {
				if cap(oldKeys) >= len(excluded) {
					clear(oldKeys[:cap(oldKeys)])
					newKeys = oldKeys[:0]
				} else {
					newKeys = make([]unresolvedEntryKey, 0, len(excluded))
				}
			}
			displayPrefix := ex.displayPrefix
			if displayPrefix == "" && exists {
				displayPrefix = existing.displayPrefix
			}
			if displayPrefix == "" && route.prefix.IsValid() {
				if prefixDisplay == "" {
					prefixDisplay = route.prefix.String()
				}
				displayPrefix = prefixDisplay
			}
			t.entries[k] = unresolvedEntryValue{
				displayPrefix: displayPrefix,
				nextHop:       ex.nextHop,
				looped:        ex.looped,
			}
			newKeys = append(newKeys, k)
			// A new entry has the zero existing value, so it is never known here.
			known := existing.looped && existing.nextHop == ex.nextHop
			if ex.looped && !known {
				ex.displayPrefix = displayPrefix
				newLoops = append(newLoops, ex)
			}
			continue
		}
		t.recordOverflowLocked(k)
	}

	if len(newKeys) == 0 {
		if len(oldKeys) != 0 {
			delete(t.byRoute, route)
		}
	} else {
		t.byRoute[route] = newKeys
	}
	t.syncTotalLocked()
	return newLoops
}

func (t *unresolvedNextHopTracker) recordOverflowLocked(k unresolvedEntryKey) {
	bit := hashUnresolvedEntryKey(k) & overflowSeenMask
	word := bit >> 6
	mask := uint64(1) << (bit & 63)
	if t.overflowSeen[word]&mask != 0 {
		return
	}
	t.overflowSeen[word] |= mask

	peer := bestPeer{owner: k.owner, address: k.peerAddr}
	if t.overflowByPeer == nil {
		t.overflowByPeer = make(map[bestPeer]int)
	}
	if _, exists := t.overflowByPeer[peer]; exists {
		t.overflowByPeer[peer]++
		t.overflowTotal++
		return
	}
	if len(t.overflowByPeer) < maxTrackedUnresolvedNextHops {
		t.overflowByPeer[peer] = 1
		t.overflowTotal++
		return
	}
	t.overflowOther++
	t.overflowTotal++
}

// purgeByOwner removes all tracked and overflow entries belonging to peer.
// Same-address sibling BGP owners remain isolated because non-zero owners match
// strictly by owner ID.
func (t *unresolvedNextHopTracker) purgeByOwner(peer bestPeer) {
	if t.total.Load() == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	for k := range t.entries {
		if !entryMatchesOwner(k, peer) {
			continue
		}
		delete(t.entries, k)
		t.removeKeyFromRouteIndexLocked(k)
	}
	for p, n := range t.overflowByPeer {
		if !peerMatchesOwner(p, peer) {
			continue
		}
		t.overflowTotal -= n
		delete(t.overflowByPeer, p)
	}
	if len(t.entries) == 0 {
		if len(t.overflowByPeer) == 0 {
			t.overflowOther = 0
			t.overflowTotal = 0
		}
	}
	if t.overflowTotal == 0 {
		t.overflowSeen = [overflowSeenWords]uint64{}
	}
	t.syncTotalLocked()
}

// purgeByPeerAddr removes all tracked and overflow entries matching peerAddr
// across every owner (BGP and manual).
func (t *unresolvedNextHopTracker) purgeByPeerAddr(peerAddr string) {
	if t.total.Load() == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	for k := range t.entries {
		if k.peerAddr != peerAddr {
			continue
		}
		delete(t.entries, k)
		t.removeKeyFromRouteIndexLocked(k)
	}
	for p, n := range t.overflowByPeer {
		if p.address != peerAddr {
			continue
		}
		t.overflowTotal -= n
		delete(t.overflowByPeer, p)
	}
	if len(t.entries) == 0 {
		if len(t.overflowByPeer) == 0 {
			t.overflowOther = 0
			t.overflowTotal = 0
		}
	}
	if t.overflowTotal == 0 {
		t.overflowSeen = [overflowSeenWords]uint64{}
	}
	t.syncTotalLocked()
}

// clearAll removes every tracked entry and overflow counter when no BGP peer or
// manual BGP table remains in the RIB.
func (t *unresolvedNextHopTracker) clearAll() {
	if t.total.Load() == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	clear(t.entries)
	clear(t.byRoute)
	clear(t.overflowByPeer)
	t.overflowOther = 0
	t.overflowTotal = 0
	t.overflowSeen = [overflowSeenWords]uint64{}
	t.syncTotalLocked()
}

// clearOverflow resets overflow counters at the start of a full-table
// reselection while keeping tracked entries intact so concurrent doctor reads
// never flicker empty mid-scan.
func (t *unresolvedNextHopTracker) clearOverflow() {
	if t.overflow.Load() == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.overflowTotal == 0 {
		return
	}
	clear(t.overflowByPeer)
	t.overflowOther = 0
	t.overflowTotal = 0
	t.overflowSeen = [overflowSeenWords]uint64{}
	t.syncTotalLocked()
}

// tracksLoop reports whether the injected path of prefix under peerAddr is
// recorded as excluded because nextHop resolves through itself. reconcileRoute
// returned such a path once, so its warning is already in the log. Only the
// manual owner, 0, answers for an injected path: a path the peer itself sent can
// name the same prefix and next hop, and its warning is not this one.
func (t *unresolvedNextHopTracker) tracksLoop(fam family.Family, prefix netip.Prefix, peerAddr string, nextHop netip.Addr) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, k := range t.byRoute[unresolvedRouteKey{fam: fam, prefix: prefix}] {
		if k.owner != 0 {
			continue
		}
		if k.peerAddr != peerAddr {
			continue
		}
		entry := t.entries[k]
		if entry.looped && entry.nextHop == nextHop {
			return true
		}
	}
	return false
}

func (t *unresolvedNextHopTracker) snapshot() ([]unresolvedSample, int) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.entries) == 0 {
		if t.overflowTotal == 0 {
			return nil, 0
		}
	}
	samples := make([]unresolvedSample, 0, len(t.entries))
	for k, v := range t.entries {
		samples = append(samples, unresolvedSample{
			displayPrefix: v.displayPrefix,
			nextHop:       v.nextHop,
			looped:        v.looped,
			peerAddr:      k.peerAddr,
			owner:         k.owner,
			pathID:        k.pathID,
		})
	}
	return samples, t.overflowTotal
}

// peerExclusionSummary aggregates tracked and overflow exclusions for one peer
// so runtimeHealthDoctorCheck can emit one warning per peer naming peer,
// prefix count, and next hop(s).
type peerExclusionSummary struct {
	peerAddr   string
	count      int
	nextHops   []netip.Addr
	overflowed bool
}

func (t *unresolvedNextHopTracker) snapshotByPeer() ([]peerExclusionSummary, int) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.entries) == 0 {
		if t.overflowTotal == 0 {
			return nil, 0
		}
	}

	type peerAcc struct {
		count      int
		nextHops   []netip.Addr
		overflowed bool
	}
	byPeer := make(map[string]*peerAcc)
	getAcc := func(addr string) *peerAcc {
		if addr == "" {
			addr = unknownPeerLabel
		}
		acc := byPeer[addr]
		if acc == nil {
			acc = &peerAcc{}
			byPeer[addr] = acc
		}
		return acc
	}

	for k, v := range t.entries {
		acc := getAcc(k.peerAddr)
		acc.count++
		if v.nextHop.IsValid() && !slices.Contains(acc.nextHops, v.nextHop) {
			acc.nextHops = append(acc.nextHops, v.nextHop)
		}
	}
	for p, n := range t.overflowByPeer {
		if n <= 0 {
			continue
		}
		acc := getAcc(p.address)
		acc.count += n
		acc.overflowed = true
	}

	out := make([]peerExclusionSummary, 0, len(byPeer))
	for addr, acc := range byPeer {
		slices.SortFunc(acc.nextHops, func(a, b netip.Addr) int {
			return a.Compare(b)
		})
		if len(acc.nextHops) > maxUnresolvedDoctorSamples {
			acc.nextHops = acc.nextHops[:maxUnresolvedDoctorSamples]
		}
		out = append(out, peerExclusionSummary{
			peerAddr:   addr,
			count:      acc.count,
			nextHops:   acc.nextHops,
			overflowed: acc.overflowed,
		})
	}
	slices.SortFunc(out, func(a, b peerExclusionSummary) int {
		return cmp.Compare(a.peerAddr, b.peerAddr)
	})
	return out, t.overflowOther
}

func (t *unresolvedNextHopTracker) removeKeyFromRouteIndexLocked(k unresolvedEntryKey) {
	keys := t.byRoute[k.route]
	for i := range keys {
		if keys[i] != k {
			continue
		}
		last := len(keys) - 1
		keys[i] = keys[last]
		keys = keys[:last]
		if len(keys) == 0 {
			delete(t.byRoute, k.route)
			return
		}
		t.byRoute[k.route] = keys
		return
	}
}

func (t *unresolvedNextHopTracker) syncTotalLocked() {
	t.overflow.Store(int64(t.overflowTotal))
	t.total.Store(int64(len(t.entries) + t.overflowTotal))
}

func hashMixByte(h uint64, b byte) uint64 {
	return (h ^ uint64(b)) * fnvPrime64
}

func hashMixUint64(h, v uint64) uint64 {
	for range 8 {
		h = hashMixByte(h, byte(v))
		v >>= 8
	}
	return h
}

func hashMixString(h uint64, s string) uint64 {
	for i := range len(s) {
		h = hashMixByte(h, s[i])
	}
	return hashMixByte(h, 0xff)
}

func hashUnresolvedEntryKey(k unresolvedEntryKey) uint64 {
	h := fnvOffset64
	h = hashMixUint64(h, uint64(k.route.fam.AFI)<<8|uint64(k.route.fam.SAFI))
	if k.route.prefix.IsValid() {
		addr := k.route.prefix.Addr()
		if addr.Is4() {
			for _, octet := range addr.As4() {
				h = hashMixByte(h, octet)
			}
		} else {
			for _, octet := range addr.As16() {
				h = hashMixByte(h, octet)
			}
		}
		if bits := k.route.prefix.Bits(); bits >= 0 && bits <= 128 {
			h = hashMixByte(h, byte(bits))
		}
	}
	h = hashMixString(h, k.route.opaque)
	h = hashMixUint64(h, k.owner)
	h = hashMixString(h, k.peerAddr)
	h = hashMixUint64(h, uint64(k.pathID))
	if k.addPath {
		h = hashMixByte(h, 1)
	} else {
		h = hashMixByte(h, 0)
	}
	// SplitMix64 finalizer spreads adjacent prefixes across the 4096-bit index.
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	h ^= h >> 31
	return h
}

func containsExcludedKey(excluded []unresolvedCandidate, route unresolvedRouteKey, k unresolvedEntryKey) bool {
	if k.route != route {
		return false
	}
	for _, ex := range excluded {
		if ex.owner != k.owner {
			continue
		}
		if ex.peerAddr != k.peerAddr {
			continue
		}
		if ex.pathID != k.pathID {
			continue
		}
		if ex.addPath != k.addPath {
			continue
		}
		return true
	}
	return false
}

func entryMatchesOwner(k unresolvedEntryKey, peer bestPeer) bool {
	if peer.owner != 0 {
		return k.owner == peer.owner
	}
	if k.owner != 0 {
		return false
	}
	return k.peerAddr == peer.address
}

func peerMatchesOwner(candidate, target bestPeer) bool {
	if target.owner != 0 {
		return candidate.owner == target.owner
	}
	if candidate.owner != 0 {
		return false
	}
	return candidate.address == target.address
}

func compareUnresolvedSamples(a, b unresolvedSample) int {
	if c := cmp.Compare(a.displayPrefix, b.displayPrefix); c != 0 {
		return c
	}
	if c := a.nextHop.Compare(b.nextHop); c != 0 {
		return c
	}
	if c := cmp.Compare(a.peerAddr, b.peerAddr); c != 0 {
		return c
	}
	if c := cmp.Compare(a.owner, b.owner); c != 0 {
		return c
	}
	return cmp.Compare(a.pathID, b.pathID)
}

// unresolvedNextHopDoctorDeclaration declares the runtime doctor check that
// reports BGP routes currently excluded from Phase 2 by an unresolved next hop.
func unresolvedNextHopDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  unresolvedNextHopDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPNextHopUnresolvable},
	}
}

// unresolvedSRv6SIDDoctorDeclaration declares the runtime doctor check that
// reports BGP routes currently excluded from Phase 2 by an unresolvable SRv6
// Service SID (RFC 9252 Sections 5 and 6).
func unresolvedSRv6SIDDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  unresolvedSRv6SIDDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPSRv6SIDUnresolvable},
	}
}

// nextHopMetricsDoctorDeclaration declares the runtime doctor check that
// reports an active engine route-metrics lookup failure in forked placement.
func nextHopMetricsDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  nextHopMetricsDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPNextHopMetrics},
	}
}

// purgeUnresolvedByOwner purges tracked and overflow entries for peer across
// the next-hop, SRv6 Service SID, and next-hop-self exclusion trackers.
func (r *RIBManager) purgeUnresolvedByOwner(peer bestPeer) {
	r.unresolvedNextHops.purgeByOwner(peer)
	r.unresolvedSRv6SIDs.purgeByOwner(peer)
	r.selfExcludedNextHops.purgeByOwner(peer)
}

// purgeUnresolvedByPeerAddr purges tracked and overflow entries matching
// peerAddr across the next-hop, SRv6 Service SID, and next-hop-self trackers.
func (r *RIBManager) purgeUnresolvedByPeerAddr(peerAddr string) {
	r.unresolvedNextHops.purgeByPeerAddr(peerAddr)
	r.unresolvedSRv6SIDs.purgeByPeerAddr(peerAddr)
	r.selfExcludedNextHops.purgeByPeerAddr(peerAddr)
}

// clearAllUnresolved clears all exclusion trackers when no BGP routes remain.
func (r *RIBManager) clearAllUnresolved() {
	r.unresolvedNextHops.clearAll()
	r.unresolvedSRv6SIDs.clearAll()
	r.selfExcludedNextHops.clearAll()
}

// clearUnresolvedOverflow resets overflow counters on all exclusion trackers
// before a full-table reselection scan.
func (r *RIBManager) clearUnresolvedOverflow() {
	r.unresolvedNextHops.clearOverflow()
	r.unresolvedSRv6SIDs.clearOverflow()
	r.selfExcludedNextHops.clearOverflow()
}

// hasAnyUnresolved reports whether any exclusion tracker holds entries.
func (r *RIBManager) hasAnyUnresolved() bool {
	if r.unresolvedNextHops.total.Load() != 0 {
		return true
	}
	if r.unresolvedSRv6SIDs.total.Load() != 0 {
		return true
	}
	return r.selfExcludedNextHops.total.Load() != 0
}

// hasAnyUnresolvedOverflow reports whether any exclusion tracker currently
// has overflow beyond maxTrackedUnresolvedNextHops.
func (r *RIBManager) hasAnyUnresolvedOverflow() bool {
	if r.unresolvedNextHops.hasOverflow() {
		return true
	}
	if r.unresolvedSRv6SIDs.hasOverflow() {
		return true
	}
	return r.selfExcludedNextHops.hasOverflow()
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for this RIB.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (r *RIBManager) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case advertiseDoctorName:
		return r.advertiseDoctorCheck(name)
	case unresolvedNextHopDoctorName:
		return r.unresolvedNextHopDoctorCheck(), nil
	case unresolvedSRv6SIDDoctorName:
		return r.unresolvedSRv6SIDDoctorCheck(), nil
	case nextHopMetricsDoctorName:
		return r.nextHopMetricsDoctorCheck(), nil
	case receivedDropDoctorName:
		return r.receivedDropDoctorCheck(), nil
	case runtimeHealthDoctorName:
		return r.runtimeHealthDoctorCheck(), nil
	case aggregateSuppressedDoctorName:
		return r.aggregateSuppressedDoctorCheck(), nil
	case l3vpnLabelDoctorName:
		return r.l3vpnLabelDoctorCheck(), nil
	default:
		return nil, opererr.New("The BGP RIB has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by this BGP RIB.", "ze show doctor")
	}
}

// unresolvedNextHopDoctorCheck reports BGP routes currently excluded from
// Phase 2 best-path selection by an unresolved next hop.
func (r *RIBManager) unresolvedNextHopDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return formatUnresolvedDoctorCheck(
		&r.unresolvedNextHops,
		codeDoctorBGPNextHopUnresolvable,
		unresolvedNextHopDoctorFix,
		" BGP route is excluded from best-path selection because its next hop is unresolvable",
		" BGP routes are excluded from best-path selection because their next hops are unresolvable",
		" via ",
		" (this next hop resolves through itself)",
	)
}

// unresolvedSRv6SIDDoctorCheck reports BGP routes currently excluded from
// Phase 2 best-path selection by an unresolvable SRv6 Service SID.
func (r *RIBManager) unresolvedSRv6SIDDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return formatUnresolvedDoctorCheck(
		&r.unresolvedSRv6SIDs,
		codeDoctorBGPSRv6SIDUnresolvable,
		unresolvedSRv6SIDDoctorFix,
		" BGP route is excluded from best-path selection because its SRv6 Service SID is unresolvable",
		" BGP routes are excluded from best-path selection because their SRv6 Service SIDs are unresolvable",
		" via SRv6 SID ",
		" (this SID resolves through itself)",
	)
}

// formatUnresolvedDoctorCheck writes one finding for tracker. loopLabel follows
// each sample whose next hop resolves through itself.
func formatUnresolvedDoctorCheck(tracker *unresolvedNextHopTracker, code, fix, singular, plural, viaLabel, loopLabel string) []rpc.DoctorCheckDiagnostic {
	samples, overflow := tracker.snapshot()
	total := len(samples) + overflow
	if total == 0 {
		return nil
	}

	slices.SortFunc(samples, compareUnresolvedSamples)

	var tb textbuf.Buffer
	tb.Int(int64(total))
	if total == 1 {
		tb.Str(singular)
	} else {
		tb.Str(plural)
	}
	sampleCount := min(len(samples), maxUnresolvedDoctorSamples)
	if sampleCount > 0 {
		if overflow > 0 {
			tb.Str(" (tracking cap ").Int(maxTrackedUnresolvedNextHops).Str(" reached)")
		}
		tb.Str(": ")
		for i := range sampleCount {
			if i > 0 {
				tb.Str(", ")
			}
			tb.Str(samples[i].displayPrefix).Str(viaLabel).Str(samples[i].nextHop.String())
			if samples[i].looped {
				tb.Str(loopLabel)
			}
		}
		remaining := total - sampleCount
		if remaining > 0 {
			tb.Str(" (+").Int(int64(remaining)).Str(" more)")
		}
		tb.Byte('.')
	} else {
		tb.Str(" (beyond the ").Int(maxTrackedUnresolvedNextHops).Str("-entry sample cap).")
	}

	return []rpc.DoctorCheckDiagnostic{{
		Code:     code,
		Severity: doctorSeverityWarning,
		Message:  tb.String(),
		Fix:      fix,
	}}
}

// nextHopMetricsDoctorCheck reports an active engine route-metrics failure in
// forked placement so show doctor reads live state directly.
func (r *RIBManager) nextHopMetricsDoctorCheck() []rpc.DoctorCheckDiagnostic {
	if !r.forkRIB.metricFailureActive() {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorBGPNextHopMetrics,
		Severity: doctorSeverityWarning,
		Message:  remoteMetricProblem,
		Fix:      remoteMetricFix,
	}}
}
