// Design: docs/architecture/plugin/rib-storage-design.md — iterator pipeline for RIB show commands
// Design: docs/architecture/api/commands.md — unified show rib route row layout and nested BGP attributes
// Overview: rib_pipeline.go — the show pipeline whose received rows carry the best fact
// Related: rib_bestchange.go — bestPrevStore, the recorded winners read here
package rib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// bestFact is what a row can say about whether its path won the election.
// The zero value is unknown, so a source that never asked (or an unrecorded
// election) emits no `best` attribute.
type bestFact uint8

const (
	bestFactUnknown bestFact = iota // not asked, unrecorded election, or unkeyable NLRI
	bestFactBest                    // the recorded winner of its route
	bestFactNotBest                 // another path won, none is recorded, or the path never competes
)

// selectionState is what a row can say about its core `selected` key. The zero
// value is false (unselected); selectionUnknown writes JSON null (C-13).
type selectionState uint8

const (
	selectionNotSelected selectionState = iota // not selected by BGP
	selectionSelected                          // winner or multipath sibling
	selectionUnknown                           // selection could not be recorded or route has no key
)

// rowKeyBest names the member, under a received row's `attributes`, that says
// the path won the election. The looking glass reads it as birdwatcher's
// `primary`.
const rowKeyBest = "best"

// The hidden-reason values of the six exclusions the decision process makes
// (C-4 of spec-show-rib-5-bgp-rib). The inject answer names
// reasonNextHopUnresolvable too, so the operator reads the reason the row
// carries.
const (
	reasonValidationIneligible = "validation-ineligible"
	reasonImportPolicyDenied   = "import-policy-denied"
	reasonSRv6SIDInvalid       = "srv6-sid-invalid"
	reasonNextHopSelf          = "next-hop-self"
	reasonNextHopUnresolvable  = "next-hop-unresolvable"
	reasonSRv6SIDUnresolvable  = "srv6-sid-unresolvable"
)

// hiddenReason is why the decision process does not admit a stored path, the
// row's core `hidden-reason` (C-4 of spec-show-rib-5-bgp-rib). The zero value
// is an admitted path, whose row writes `hidden` false and `hidden-reason`
// null. The set is closed: only bgp-rib produces it.
type hiddenReason uint8

const (
	hiddenReasonNone                 hiddenReason = iota // admitted
	hiddenReasonValidationIneligible                     // receive gate (RPKI, ASPA, FlowSpec validation)
	hiddenReasonImportPolicyDenied                       // RFC 8212 Section 3
	hiddenReasonSRv6SIDInvalid                           // RFC 9252 Section 7
	hiddenReasonNextHopSelf                              // RFC 4271 Section 5.1.3
	hiddenReasonNextHopUnresolvable                      // RFC 4271 Section 9.1.2
	hiddenReasonSRv6SIDUnresolvable                      // RFC 9252 Sections 5 and 6
)

// keyword is the hidden-reason value the row writes. ok is false for the
// admitted path, which writes none.
func (h hiddenReason) keyword() (string, bool) {
	switch h {
	case hiddenReasonValidationIneligible:
		return reasonValidationIneligible, true
	case hiddenReasonImportPolicyDenied:
		return reasonImportPolicyDenied, true
	case hiddenReasonSRv6SIDInvalid:
		return reasonSRv6SIDInvalid, true
	case hiddenReasonNextHopSelf:
		return reasonNextHopSelf, true
	case hiddenReasonNextHopUnresolvable:
		return reasonNextHopUnresolvable, true
	case hiddenReasonSRv6SIDUnresolvable:
		return reasonSRv6SIDUnresolvable, true
	case hiddenReasonNone:
		return "", false
	}
	panic("BUG: hiddenReason outside its set")
}

// recordedMember is one member of a recorded selection (winner or multipath
// sibling) resolved from bestPrevStore and bestPathInterner.
type recordedMember struct {
	owner   uint64
	peer    string
	pathID  uint32
	addPath bool
	route   string // non-CIDR wire route without path ID; empty for CIDR
}

// recordedSelection is the snapshot of one route's recorded selection read
// under a single hold of its bestPrev shard read lock.
type recordedSelection struct {
	recorded   bool
	unrecorded bool
	winner     recordedMember
	siblings   []recordedMember
}

// markBestFacts sets Best, selected, and ecmpPaths on each buffered received
// row from the recorded elections, for every address family: CIDR prefixes and
// non-CIDR route keys from bestPrevStore under one hold of the owning shard's
// read lock, and FlowSpec rules from the immutable flowSpecState snapshot with
// no lock (C-13, C-14).
//
// A route whose election could not be recorded (interner full) or whose wire
// NLRI yields no route key carries selectionUnknown (JSON null), ecmpPaths 0
// (JSON null), and bestFactUnknown (no `attributes.best`).
//
// Caller MUST hold no lock: selectionFactOf takes a bestPrev shard lock, and
// elections take that lock before peerMu and the PeerRIB lock, so a caller
// holding either would invert the order. Sources call it after their walk has
// given the PeerRIB lock back.
func (r *RIBManager) markBestFacts(items []RouteItem) {
	for i := range items {
		item := &items[i]
		if ribevents.IsFlowSpec(item.Family) {
			if item.nativeDestination == "" {
				item.Best = bestFactUnknown
				item.selected = selectionUnknown
				item.ecmpPaths = 0
				continue
			}
			item.Best, item.selected = r.flowSpecSelectionFact(item)
			item.ecmpPaths = 0
			continue
		}
		if storage.IsCIDRFamily(item.Family) {
			if !item.route.IsValid() {
				item.Best = bestFactUnknown
				item.selected = selectionUnknown
				item.ecmpPaths = 0
				continue
			}
			item.Best, item.selected, item.ecmpPaths = r.selectionFactOf(
				item.Family, true, item.route, "", item.Peer, item.storeOwner, item.pathID, item.addPath,
			)
			continue
		}
		if item.nativeDestination == "" {
			item.Best = bestFactUnknown
			item.selected = selectionUnknown
			item.ecmpPaths = 0
			continue
		}
		item.Best, item.selected, item.ecmpPaths = r.selectionFactOf(
			item.Family, false, netip.Prefix{}, item.nativeDestination, item.Peer, item.storeOwner, item.pathID, item.addPath,
		)
	}
}

// flowSpecSelectionFact compares a received FlowSpec row against the immutable
// flowSpecState.best snapshot without taking any lock (C-13).
func (r *RIBManager) flowSpecSelectionFact(item *RouteItem) (bestFact, selectionState) {
	state := r.flowSpec.Load()
	if state == nil {
		return bestFactNotBest, selectionNotSelected
	}
	winner := state.best[flowSpecRule{family: item.Family, nlri: item.nativeDestination}]
	if winner == nil {
		return bestFactNotBest, selectionNotSelected
	}
	if winner.storeOwner != item.storeOwner {
		return bestFactNotBest, selectionNotSelected
	}
	if winner.key.PeerOwner != item.InEntry.SourcePeerOwner() {
		return bestFactNotBest, selectionNotSelected
	}
	if winner.key.ConnectionID != item.InEntry.SourceConnectionID() {
		return bestFactNotBest, selectionNotSelected
	}
	if winner.addPath != item.addPath {
		return bestFactNotBest, selectionNotSelected
	}
	if item.addPath && winner.key.PathID != item.pathID {
		return bestFactNotBest, selectionNotSelected
	}
	return bestFactBest, selectionSelected
}

// selectionFactOf reads the recorded winner, multipath sibling set, and
// unrecorded flag for one route under a single hold of its shard read lock,
// allocating nothing (C-13, C-14).
func (r *RIBManager) selectionFactOf(
	fam family.Family, cidr bool, pfx netip.Prefix, routeKey string,
	peer string, peerOwner uint64, pathID uint32, addPath bool,
) (bestFact, selectionState, int) {
	fs := r.bestPrev.familyShards(fam, false)
	if fs == nil {
		return bestFactNotBest, selectionNotSelected, 0
	}
	var sh *bestPrevShard
	if cidr {
		sh = fs.shardFor(pfx)
	} else {
		sh = fs.shardForNLRI([]byte(routeKey))
	}
	sh.mu.RLock()
	defer sh.mu.RUnlock()

	if sh.store.isUnrecorded(pfx, routeKey) {
		return bestFactUnknown, selectionUnknown, 0
	}
	var prev bestPrevRecord
	var recorded bool
	if cidr {
		prev, _, recorded = sh.store.lookup(pfx, nil)
	} else {
		prev, _, recorded = sh.store.lookup(netip.Prefix{}, []byte(routeKey))
	}
	if !recorded {
		return bestFactNotBest, selectionNotSelected, 0
	}

	var cidrSibs []bestPrevSibling
	var opaqueSibs []opaqueBestPrevSibling
	sibCount := 0
	if cidr {
		cidrSibs = sh.store.cidrSiblings(pfx)
		sibCount = len(cidrSibs)
	} else if sh.store.opaqueSiblings != nil {
		opaqueSibs = sh.store.opaqueSiblings[routeKey]
		sibCount = len(opaqueSibs)
	}
	ecmpPaths := 0
	if sibCount > 0 {
		ecmpPaths = 1 + sibCount
	}

	// The record holds its peer slots while the shard read lock is held, so no
	// slot can be reused under this read.
	if r.memberMatches(prev.rec.peerIdx(), prev.pathID, prev.addPath, peer, peerOwner, pathID, addPath) {
		return bestFactBest, selectionSelected, ecmpPaths
	}
	if cidr {
		for _, s := range cidrSibs {
			if r.memberMatches(s.peerIdx, s.pathID, s.addPath, peer, peerOwner, pathID, addPath) {
				return bestFactNotBest, selectionSelected, ecmpPaths
			}
		}
	} else {
		for _, s := range opaqueSibs {
			if r.memberMatches(s.peerIdx, s.pathID, s.addPath, peer, peerOwner, pathID, addPath) {
				return bestFactNotBest, selectionSelected, ecmpPaths
			}
		}
	}
	return bestFactNotBest, selectionNotSelected, 0
}

// memberMatches reports whether a recorded peer slot and path identity match
// the row being annotated. Caller MUST hold the owning shard's read lock.
func (r *RIBManager) memberMatches(
	slotIdx uint16, recPathID uint32, recAddPath bool,
	peer string, peerOwner uint64, pathID uint32, addPath bool,
) bool {
	if recAddPath != addPath {
		return false
	}
	if addPath && recPathID != pathID {
		return false
	}
	if r.bestPathInterner.peerAt(slotIdx) != peer {
		return false
	}
	return r.bestPathInterner.ownerAt(slotIdx) == peerOwner
}

// lookupRecordedSelection reads the full recorded selection (winner, siblings,
// or unrecorded mark) of one non-FlowSpec route under a single hold of its
// shard read lock. Caller MUST NOT hold peerMu or any PeerRIB lock (R-14).
func (r *RIBManager) lookupRecordedSelection(fam family.Family, cidr bool, pfx netip.Prefix, routeKey string) recordedSelection {
	fs := r.bestPrev.familyShards(fam, false)
	if fs == nil {
		return recordedSelection{}
	}
	var sh *bestPrevShard
	if cidr {
		sh = fs.shardFor(pfx)
	} else {
		sh = fs.shardForNLRI([]byte(routeKey))
	}
	sh.mu.RLock()
	defer sh.mu.RUnlock()

	if sh.store.isUnrecorded(pfx, routeKey) {
		return recordedSelection{unrecorded: true}
	}
	var prev bestPrevRecord
	var prevRoute string
	var recorded bool
	if cidr {
		prev, prevRoute, recorded = sh.store.lookup(pfx, nil)
	} else {
		prev, prevRoute, recorded = sh.store.lookup(netip.Prefix{}, []byte(routeKey))
	}
	if recorded {
		sel := recordedSelection{
			recorded: true,
			winner: recordedMember{
				owner:   r.bestPathInterner.ownerAt(prev.rec.peerIdx()),
				peer:    r.bestPathInterner.peerAt(prev.rec.peerIdx()),
				pathID:  prev.pathID,
				addPath: prev.addPath,
				route:   prevRoute,
			},
		}
		if cidr {
			sibs := sh.store.cidrSiblings(pfx)
			if len(sibs) > 0 {
				sel.siblings = make([]recordedMember, len(sibs))
				for i, s := range sibs {
					sel.siblings[i] = recordedMember{
						owner:   r.bestPathInterner.ownerAt(s.peerIdx),
						peer:    r.bestPathInterner.peerAt(s.peerIdx),
						pathID:  s.pathID,
						addPath: s.addPath,
					}
				}
			}
			return sel
		}
		if sh.store.opaqueSiblings != nil {
			sibs := sh.store.opaqueSiblings[routeKey]
			if len(sibs) > 0 {
				sel.siblings = make([]recordedMember, len(sibs))
				for i, s := range sibs {
					sel.siblings[i] = recordedMember{
						owner:   r.bestPathInterner.ownerAt(s.peerIdx),
						peer:    r.bestPathInterner.peerAt(s.peerIdx),
						pathID:  s.pathID,
						addPath: s.addPath,
						route:   s.route,
					}
				}
			}
		}
		return sel
	}
	return recordedSelection{}
}

// markHiddenFacts marks buffered received rows excluded from BGP best-path
// selection with the exact reason from the election's admission checks (C-4):
// receive-gate validation ineligibility, RFC 8212 import policy denial,
// RFC 9252 Section 7 invalid SRv6 SID, RFC 4271 Section 5.1.3 self NEXT_HOP,
// RFC 4271 Section 9.1.2 unresolvable next hop, and RFC 9252 Sections 5 and 6
// unresolvable SRv6 Service SID.
//
// Caller MUST hold no lock: ownerClassAndGroup reads peerMeta once under
// peerMu.RLock, receive-gate queries batch over ribevents.RouteEligibleBatch,
// and forwarding admission reads Loc-RIB or forked metric cache/RPC. Selected
// paths (winner and multipath siblings) passed admission and are never hidden.
func (r *RIBManager) markHiddenFacts(owner uint64, peerRIB *storage.PeerRIB, items []RouteItem) {
	if len(items) == 0 {
		return
	}
	isEBGP, groupName := r.ownerClassAndGroup(owner)
	selfNextHops := r.selfNextHops.Load()
	var peerAddr netip.Addr
	if peerRIB != nil {
		peerAddr = peerRIB.PeerAddress()
	}

	// Batch CIDR receive-gate eligibility questions in fixed-cap chunks of
	// EligibilityBatchMax so a full-table peer buffer never allocates O(N)
	// scratch slices, marking ineligible items directly per chunk.
	if owner != 0 && ribevents.ValidationEnabled() {
		var queries []ribevents.EligibilityQuery
		var indices []int
		var answers []bool
		flush := func() {
			if len(queries) == 0 {
				return
			}
			answers = answers[:len(queries)]
			ribevents.RouteEligibleBatch(queries, answers)
			for qi, eligible := range answers {
				if !eligible {
					items[indices[qi]].hidden = hiddenReasonValidationIneligible
				}
			}
			queries = queries[:0]
			indices = indices[:0]
		}
		for i := range items {
			item := &items[i]
			if !item.HasInEntry {
				continue
			}
			if item.selected == selectionSelected {
				continue
			}
			if !storage.IsCIDRFamily(item.Family) {
				continue
			}
			if !item.route.IsValid() {
				continue
			}
			if queries == nil {
				chunkCap := min(len(items), ribevents.EligibilityBatchMax)
				queries = make([]ribevents.EligibilityQuery, 0, chunkCap)
				indices = make([]int, 0, chunkCap)
				answers = make([]bool, chunkCap)
			}
			indices = append(indices, i)
			queries = append(queries, ribevents.EligibilityQuery{
				Route: ribevents.ValidationRoute{
					NetworkInstance: r.networkInstance,
					Peer:            peerAddr,
					PeerOwner:       item.InEntry.SourcePeerOwner(),
					ConnectionID:    item.InEntry.SourceConnectionID(),
					Family:          item.Family,
					Prefix:          item.route,
					PathID:          item.pathID,
				},
				MsgID: item.InEntry.MsgID,
			})
			if len(queries) == ribevents.EligibilityBatchMax {
				flush()
			}
		}
		flush()
	}

	for i := range items {
		item := &items[i]
		if !item.HasInEntry {
			continue
		}
		if item.selected == selectionSelected {
			continue
		}
		if item.hidden != hiddenReasonNone {
			continue
		}
		// 1. Receive gate: FlowSpec authorization (CIDR was checked in chunks above).
		if owner != 0 && ribevents.IsFlowSpec(item.Family) {
			if !r.flowSpecItemEligible(peerAddr, item) {
				item.hidden = hiddenReasonValidationIneligible
				continue
			}
		}
		// 2-4. Store-level candidacy exclusions from the election's own function:
		// import-policy-denied, srv6-sid-invalid, next-hop-self.
		if reason, _ := r.candidateAdmissionExclusion(item.Family, peerRIB, item.InEntry, selfNextHops); reason != hiddenReasonNone {
			item.hidden = reason
			continue
		}
		// 5-6. Forwarding admission: next-hop-unresolvable, srv6-sid-unresolvable.
		if !r.entryNextHopResolvedForShow(item.Family, item.route, isEBGP, item.InEntry) {
			item.hidden = hiddenReasonNextHopUnresolvable
			continue
		}
		if !r.entrySRv6SIDResolvedForShow(item.Family, item.route, item.rawNLRI, item.addPath, item.Peer, groupName, isEBGP, item.InEntry) {
			item.hidden = hiddenReasonSRv6SIDUnresolvable
		}
	}
}

// flowSpecItemEligible checks FlowSpec validation eligibility for one buffered
// received row using the same key rules as flowSpecKey and validationEligible.
func (r *RIBManager) flowSpecItemEligible(peerAddr netip.Addr, item *RouteItem) bool {
	if item.InEntry.SourcePeerOwner() == 0 {
		return false
	}
	if item.InEntry.SourceConnectionID() == 0 {
		return false
	}
	if item.nativeDestination == "" {
		return false
	}
	key := ribevents.ValidationRoute{
		NetworkInstance: r.networkInstance,
		Peer:            peerAddr,
		PeerOwner:       item.InEntry.SourcePeerOwner(),
		ConnectionID:    item.InEntry.SourceConnectionID(),
		Family:          item.Family,
		PathID:          item.pathID,
		NLRI:            item.nativeDestination,
	}
	return r.flowSpecEligible(key, item.InEntry.MsgID)
}

// entryNextHopResolvedForShow evaluates forwarding next-hop admission for one
// retained Adj-RIB-In row during show rib bgp. When forked route-metrics
// lookups are actively failing, it reads only cached results (fail-closed on
// miss) so show rib bgp returns promptly without issuing blocking per-row RPCs
// or starving runRemoteMetrics recovery probes.
func (r *RIBManager) entryNextHopResolvedForShow(fam family.Family, prefix netip.Prefix, isEBGP bool, entry storage.RouteEntry) bool {
	if r.forkRIB != nil {
		if r.forkRIB.metricFailureActive() {
			return r.entryNextHopResolvedCached(fam, prefix, isEBGP, entry)
		}
	}
	return r.entryNextHopResolvedWithClass(fam, prefix, isEBGP, entry)
}

// entrySRv6SIDResolvedForShow evaluates forwarding SRv6 Service SID admission
// for one retained Adj-RIB-In row during show rib bgp. When forked
// route-metrics lookups are actively failing, it reads only cached results
// (fail-closed on miss) without issuing blocking per-row RPCs.
func (r *RIBManager) entrySRv6SIDResolvedForShow(fam family.Family, prefix netip.Prefix, nlri []byte, addPath bool, peerAddr, groupName string, isEBGP bool, entry storage.RouteEntry) bool {
	if r.forkRIB != nil {
		if r.forkRIB.metricFailureActive() {
			return r.entrySRv6SIDResolvedCached(fam, prefix, nlri, addPath, peerAddr, groupName, isEBGP, entry)
		}
	}
	return r.entrySRv6SIDResolvedWithClass(fam, prefix, nlri, addPath, peerAddr, groupName, isEBGP, entry)
}

// receivedRouteIdentity reads the prefix and path identifier a received CIDR
// route is recorded under. ok is false for a non-CIDR family or NLRI that
// does not parse.
func receivedRouteIdentity(fam family.Family, nlriBytes []byte, addPath bool) (pfx netip.Prefix, pathID uint32, ok bool) {
	if !storage.IsCIDRFamily(fam) {
		return netip.Prefix{}, 0, false
	}
	pathID, pfx, ok = parsePrevKey(fam, nlriBytes, addPath)
	return pfx, pathID, ok
}

// writeBestFact puts a known best fact on a received row. An unknown one
// writes nothing: a reader then knows the RIB could not say, which `false`
// would hide.
func writeBestFact(row map[string]any, fact bestFact) {
	switch fact {
	case bestFactBest:
		row[rowKeyBest] = true
	case bestFactNotBest:
		row[rowKeyBest] = false
	case bestFactUnknown:
	}
}
