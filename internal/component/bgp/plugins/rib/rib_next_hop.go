// Design: docs/architecture/route-selection.md -- next-hop admission before ranking
// Related: rib_commands.go, rib_remote.go -- both candidate gathers and transports
// RFC: standards/rfc/short/rfc4271.md -- Sections 9.1.2 and 9.1.2.1
// RFC: standards/rfc/short/rfc9252.md -- Sections 5 and 6 SRv6 Service SID resolvability before best-path
package rib

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// nextHopMetricTimeout bounds one engine response while admission holds peerMu.
// A missing reply must leave the path ineligible rather than stall every election.
const nextHopMetricTimeout = 5 * time.Second

// candidateNextHopResolved excludes paths before the Phase 2 ranking. Families
// without an address next hop do not acquire a forwarding requirement here.
// looped says that an unresolved next hop resolves through itself.
func (r *RIBManager) candidateNextHopResolved(fam family.Family, prefix netip.Prefix, c *Candidate) (resolved, looped bool) {
	nextHop := entryNextHopAddr(fam, c.entry)
	isEBGP := r.protocolType(c) == routeaction.ProtocolEBGP
	distance := r.nextHopDistance(fam, prefix, nextHop, isEBGP, c.MED, c.AIGP, c.HasAIGP)
	return distance.Resolved, distance.RecursionLoop
}

// candidateSRv6SIDResolved evaluates SRv6 Service SID resolvability before
// Phase 2 BGP best-path selection on the reconstructed merged Service SID.
//
// RFC 9252 Section 5: "Therefore, the ingress PE MUST perform a resolvability
// check for the SRv6 Service SID before considering the received prefix for the
// BGP best path computation. The resolvability is evaluated as per [RFC4271]."
// Section 6 repeats this requirement verbatim for EVPN over SRv6. Section 5
// also allows local policy to ignore the resolvability verdict when an
// alternate steering mechanism reaches the egress PE (srv6-sid-resolvability).
//
// resolved is true when the route carries no valid SRv6 Service SID, when
// local policy ignores SRv6 SID resolvability for this peer/family, or when the
// merged SID resolves in the Loc-RIB. It is false when the merged SID is
// unresolvable and the path MUST be excluded from candidacy; looped then says
// that the SID resolves through itself.
//
// Caller MUST hold peerMu.RLock (for peerGroupName lookup).
func (r *RIBManager) candidateSRv6SIDResolved(fam family.Family, prefix netip.Prefix, nlri []byte, c *Candidate) (sid netip.Addr, resolved, looped bool) {
	if !c.entry.GetBundle().HasOtherAttrs() {
		return netip.Addr{}, true, false
	}
	var sp storedPath
	if prefix.IsValid() {
		sp = storedPath{pfx: prefix, pathID: c.PathID, addPath: c.AddPath, byPrefix: true}
	} else {
		sp = storedPath{nlri: nlri, pathID: c.PathID, addPath: c.AddPath}
	}
	sid = entrySRv6SID(fam, sp, c.entry)
	if !sid.IsValid() {
		return netip.Addr{}, true, false
	}
	if r.srv6SIDResolvabilityIgnoredLocked(c.storeOwner, c.PeerAddr, fam) {
		return sid, true, false
	}
	isEBGP := r.protocolType(c) == routeaction.ProtocolEBGP
	distance := r.nextHopDistance(fam, prefix, sid, isEBGP, c.MED, c.AIGP, c.HasAIGP)
	return sid, distance.Resolved, distance.RecursionLoop
}

// logNextHopLoops writes one warning for each path that became excluded because
// its next hop resolves through itself. looped is what
// unresolvedNextHopTracker.reconcileRoute returned, so a path that stays excluded
// for this reason is not logged again.
//
// RFC 4271 Section 9.1.2.1: "Whenever a BGP speaker identifies a route that fails
// the resolvability check because of mutual recursion, an error message SHOULD be
// logged."
func logNextHopLoops(fam family.Family, looped []unresolvedCandidate) {
	for i := range looped {
		logger().Warn("route excluded from best-path: its next hop resolves through itself",
			"code", codeDoctorBGPNextHopUnresolvable,
			"peer", looped[i].peerAddr,
			"prefix", looped[i].displayPrefix,
			"family", fam.String(),
			"next-hop", looped[i].nextHop,
			"rfc", "RFC 4271 Section 9.1.2.1",
			"why", "the routes that lead to this next hop point back to it, so none of them names an exit",
			"action", "route not installed; another path to this prefix is used if one exists",
			"fix", "ze show rib")
	}
}

// logSRv6SIDLoops is logNextHopLoops for the SRv6 Service SID of a path. RFC 9252
// Section 5 evaluates that SID by RFC 4271, whose Section 9.1.2.1 asks for the log.
func logSRv6SIDLoops(fam family.Family, looped []unresolvedCandidate) {
	for i := range looped {
		logger().Warn("route excluded from best-path: its SRv6 Service SID resolves through itself",
			"code", codeDoctorBGPSRv6SIDUnresolvable,
			"peer", looped[i].peerAddr,
			"prefix", looped[i].displayPrefix,
			"family", fam.String(),
			"srv6-sid", looped[i].nextHop,
			"rfc", "RFC 9252 Section 5, RFC 4271 Section 9.1.2.1",
			"why", "the routes that lead to this SID point back to it, so none of them names an exit",
			"action", "route not installed; another path to this prefix is used if one exists",
			"fix", "ze show rib")
	}
}

// incSRv6UnresolvableExclusions increments the Prometheus exclusion counter for
// fam when a metrics registry is wired.
func (r *RIBManager) incSRv6UnresolvableExclusions(fam family.Family) {
	m := metricsPtr.Load()
	if m == nil {
		return
	}
	m.srv6SIDUnresolvableExclusions.With(fam.String()).Inc()
}

// nextHopResolved reports whether nextHopDistance resolves the next hop.
func (r *RIBManager) nextHopResolved(fam family.Family, prefix netip.Prefix, nextHop netip.Addr, isEBGP bool, med uint32, aigp uint64, hasAIGP bool) bool {
	return r.nextHopDistance(fam, prefix, nextHop, isEBGP, med, aigp, hasAIGP).Resolved
}

// nextHopDistance evaluates RFC 4271 Section 9.1.2 next-hop resolvability
// (including prospective self-capture for CIDR routes) using the active
// internal Loc-RIB or forked metric RPC transport. A route with no address next
// hop answers resolved. An unresolved answer says whether the next hop resolves
// through itself.
func (r *RIBManager) nextHopDistance(fam family.Family, prefix netip.Prefix, nextHop netip.Addr, isEBGP bool, med uint32, aigp uint64, hasAIGP bool) igpcost.Distance {
	if !nextHop.IsValid() {
		return igpcost.Distance{Resolved: true}
	}
	// A non-CIDR family does not enter the shared prefix-keyed Loc-RIB, so it
	// cannot change this routing table. Its address next hop still must resolve.
	if !prefix.IsValid() {
		return r.igpDistance(nextHop)
	}
	locFam, locInst := bgpLocRIBTarget(fam)
	// These are the policy/rank fields mirrorToLocRIB offers. Labels and the
	// forwarding handle neither rank paths nor change next-hop resolvability.
	path := locrib.Path{
		Source: bgpProtocolID, Instance: locInst,
		NextHop: nextHop, IsBGP: true,
		IsEBGP: isEBGP,
		Metric: med, AIGP: aigp, AIGPPresent: hasAIGP,
	}
	// RFC 4271 Section 9.1.2: "If the NEXT_HOP attribute of a BGP route depicts
	// an address that is not resolvable, or if it would become unresolvable if
	// the route was installed in the routing table, the BGP route MUST be
	// excluded from the Phase 2 decision function."
	if remote := r.forkRIB; remote != nil {
		return remote.prospectiveDistance(locFam, prefix, path)
	}
	return igpcost.ResolveProspective(r.locRIB.Load(), nextHop, locFam, prefix, path)
}

// nextHopResolvedCached evaluates next-hop resolvability from in-memory remote
// caches without issuing engine RPCs. An uncached entry returns false
// (fail-closed) while route-metrics lookups are failing.
func (r *RIBManager) nextHopResolvedCached(fam family.Family, prefix netip.Prefix, nextHop netip.Addr, isEBGP bool, med uint32, aigp uint64, hasAIGP bool) bool {
	if !nextHop.IsValid() {
		return true
	}
	remote := r.forkRIB
	if remote == nil {
		return r.nextHopResolved(fam, prefix, nextHop, isEBGP, med, aigp, hasAIGP)
	}
	if !prefix.IsValid() {
		return remote.igpDistanceCached(nextHop).Resolved
	}
	locFam, locInst := bgpLocRIBTarget(fam)
	path := locrib.Path{
		Source: bgpProtocolID, Instance: locInst,
		NextHop: nextHop, IsBGP: true,
		IsEBGP: isEBGP,
		Metric: med, AIGP: aigp, AIGPPresent: hasAIGP,
	}
	return remote.prospectiveDistanceCached(locFam, prefix, path).Resolved
}

// ownerClassAndGroup reads the eBGP classification and enclosing peer-group
// name for owner in one peerMu.RLock acquisition. Caller MUST NOT hold peerMu.
func (r *RIBManager) ownerClassAndGroup(owner uint64) (bool, string) {
	if owner == 0 {
		return true, ""
	}
	r.peerMu.RLock()
	meta := r.peerMeta[owner]
	isEBGP := true
	groupName := ""
	if meta != nil {
		if meta.LocalASN != 0 {
			isEBGP = meta.PeerASN != meta.LocalASN
		}
		groupName = meta.GroupName
	}
	r.peerMu.RUnlock()
	return isEBGP, groupName
}

// entryNextHopResolvedWithClass evaluates forwarding next-hop admission for one
// retained Adj-RIB-In entry using the same prospective resolver as
// candidateNextHopResolved.
func (r *RIBManager) entryNextHopResolvedWithClass(fam family.Family, prefix netip.Prefix, isEBGP bool, entry storage.RouteEntry) bool {
	return r.entryNextHopResolved(fam, prefix, isEBGP, entry, false)
}

// entryNextHopResolvedCached evaluates forwarding next-hop admission for one
// retained Adj-RIB-In entry from in-memory caches only, without issuing engine
// RPCs.
func (r *RIBManager) entryNextHopResolvedCached(fam family.Family, prefix netip.Prefix, isEBGP bool, entry storage.RouteEntry) bool {
	return r.entryNextHopResolved(fam, prefix, isEBGP, entry, true)
}

func (r *RIBManager) entryNextHopResolved(fam family.Family, prefix netip.Prefix, isEBGP bool, entry storage.RouteEntry, cacheOnly bool) bool {
	nextHop := entryNextHopAddr(fam, entry)
	if !nextHop.IsValid() {
		return true
	}
	var med uint32
	b := entry.GetBundle()
	if b.HasMED() {
		if data, err := pool.MED.Get(b.MED); err == nil {
			if v, ok := formatUint32Attr(data); ok {
				med = v
			}
		}
	}
	aigp, hasAIGP := entryAIGP(entry)
	if cacheOnly {
		return r.nextHopResolvedCached(fam, prefix, nextHop, isEBGP, med, aigp, hasAIGP)
	}
	return r.nextHopResolved(fam, prefix, nextHop, isEBGP, med, aigp, hasAIGP)
}

// entrySRv6SIDResolvedWithClass evaluates forwarding SRv6 Service SID admission
// for one retained Adj-RIB-In entry using the same merged-SID extraction,
// local-policy bypass, and prospective resolver as candidateSRv6SIDResolved.
func (r *RIBManager) entrySRv6SIDResolvedWithClass(fam family.Family, prefix netip.Prefix, nlri []byte, addPath bool, peerAddr, groupName string, isEBGP bool, entry storage.RouteEntry) bool {
	return r.entrySRv6SIDResolved(fam, prefix, nlri, addPath, peerAddr, groupName, isEBGP, entry, false)
}

// entrySRv6SIDResolvedCached evaluates forwarding SRv6 Service SID admission
// for one retained Adj-RIB-In entry from in-memory caches only, without
// issuing engine RPCs.
func (r *RIBManager) entrySRv6SIDResolvedCached(fam family.Family, prefix netip.Prefix, nlri []byte, addPath bool, peerAddr, groupName string, isEBGP bool, entry storage.RouteEntry) bool {
	return r.entrySRv6SIDResolved(fam, prefix, nlri, addPath, peerAddr, groupName, isEBGP, entry, true)
}

func (r *RIBManager) entrySRv6SIDResolved(fam family.Family, prefix netip.Prefix, nlri []byte, addPath bool, peerAddr, groupName string, isEBGP bool, entry storage.RouteEntry, cacheOnly bool) bool {
	b := entry.GetBundle()
	if !b.HasOtherAttrs() {
		return true
	}
	var sp storedPath
	if prefix.IsValid() {
		sp = storedPath{pfx: prefix, addPath: addPath, byPrefix: true}
	} else {
		sp = storedPath{nlri: nlri, addPath: addPath}
	}
	sid := entrySRv6SID(fam, sp, entry)
	if !sid.IsValid() {
		return true
	}
	if r.srv6SIDResolvabilityIgnoredWithGroup(peerAddr, groupName, fam) {
		return true
	}
	var med uint32
	if b.HasMED() {
		if data, err := pool.MED.Get(b.MED); err == nil {
			if v, ok := formatUint32Attr(data); ok {
				med = v
			}
		}
	}
	aigp, hasAIGP := entryAIGP(entry)
	if cacheOnly {
		return r.nextHopResolvedCached(fam, prefix, sid, isEBGP, med, aigp, hasAIGP)
	}
	return r.nextHopResolved(fam, prefix, sid, isEBGP, med, aigp, hasAIGP)
}

// prospectiveMetricKey includes every varying field of the offer above. A route
// is not interchangeable with another route using the same next hop: either
// destination could capture the other's resolution chain when installed. The one
// exception is sharedDistanceLocked.
type prospectiveMetricKey struct {
	fam      family.Family
	prefix   netip.Prefix
	instance uint32
	nextHop  netip.Addr
	metric   uint32
	aigp     uint64
	hasAIGP  bool
	external bool
}

// prospectiveDistanceCached reads the last cached prospective distance for
// (fam, prefix, path) without issuing an engine RPC. A cache miss returns the
// zero unresolved Distance (fail-closed) so show commands never stall on a
// failing route-metrics RPC.
func (remote *remoteRIB) prospectiveDistanceCached(fam family.Family, prefix netip.Prefix, path locrib.Path) igpcost.Distance {
	key := prospectiveMetricKey{fam: fam, prefix: prefix, instance: path.Instance, nextHop: path.NextHop,
		metric: path.Metric, aigp: path.AIGP, hasAIGP: path.AIGPPresent, external: path.IsEBGP}
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if distance, found := remote.prospective[key]; found {
		return distance
	}
	distance, _ := remote.sharedDistanceLocked(prefix, path.NextHop)
	return distance
}

// prospectiveDistance answers whether path resolves once it is installed for
// prefix. The routes a batch holds back count: when one of them can change the
// answer, they are sent and the engine is asked again.
func (remote *remoteRIB) prospectiveDistance(fam family.Family, prefix netip.Prefix, path locrib.Path) igpcost.Distance {
	key := prospectiveMetricKey{fam: fam, prefix: prefix, instance: path.Instance, nextHop: path.NextHop,
		metric: path.Metric, aigp: path.AIGP, hasAIGP: path.AIGPPresent, external: path.IsEBGP}
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if distance, found := remote.prospective[key]; found {
		return distance
	}
	if distance, shared := remote.sharedDistanceLocked(prefix, path.NextHop); shared {
		return distance
	}
	distance, answered := remote.askProspectiveLocked(fam, prefix, path)
	// refuse-by-default: guards candidateNextHopResolved -- Resolved=false excludes the candidate; the failed lookup is recorded, reported and not cached.
	if !answered {
		return igpcost.Distance{}
	}
	if remote.unsentMattersLocked(distance, path.NextHop) {
		remote.mu.Unlock()
		remote.sendRoutes()
		remote.mu.Lock()
		distance, answered = remote.askProspectiveLocked(fam, prefix, path)
		// refuse-by-default: guards candidateNextHopResolved -- the second question failed like the first can.
		if !answered {
			return igpcost.Distance{}
		}
	}
	remote.keepProspectiveLocked(key, distance)
	if !prefix.Contains(path.NextHop.Unmap()) {
		remote.shareDistanceLocked(path.NextHop, distance)
	}
	return distance
}

// sharedMetricKey is the key in prospective of the answer that holds for every
// prefix that does not cover nextHop (sharedDistanceLocked). It names no prefix, and
// the key of a route always does.
func sharedMetricKey(nextHop netip.Addr) prospectiveMetricKey {
	return prospectiveMetricKey{nextHop: nextHop}
}

// keepProspectiveLocked caches one answer until the next routing revision.
// Caller MUST hold remote.mu.
func (remote *remoteRIB) keepProspectiveLocked(key prospectiveMetricKey, distance igpcost.Distance) {
	if remote.prospective == nil {
		remote.prospective = make(map[prospectiveMetricKey]igpcost.Distance)
	}
	if len(remote.prospective) >= rpc.RouteMetricsAddressMax {
		clear(remote.prospective)
	}
	remote.prospective[key] = distance
}

// askProspectiveLocked sends one next-hop question to the engine. answered is
// false when the engine did not answer, and the caller MUST then exclude the
// path. Caller MUST hold remote.mu.
func (remote *remoteRIB) askProspectiveLocked(fam family.Family, prefix netip.Prefix, path locrib.Path) (distance igpcost.Distance, answered bool) {
	ctx, cancel := context.WithTimeout(remote.ctx, nextHopMetricTimeout)
	defer cancel()
	tableID := remote.tableNumber()
	out, err := remote.client.RouteMetricsProspectiveInInstance(ctx, remote.networkInstance, tableID, []string{path.NextHop.String()}, []rpc.RouteInstallEntry{{
		Protocol: protocolNameBGP, AFI: uint16(fam.AFI), SAFI: uint8(fam.SAFI), Prefix: prefix.String(),
		// Zero for a learned route. An aggregate's discard sets it, and that
		// path's Instance tells its cached answers from a learned route's.
		RouteType:      uint8(path.RouteType),
		LocalAggregate: path.LocalAggregate,
		Instance:       path.Instance, TableID: tableID,
		NextHop: path.NextHop.String(), IsBGP: true, IsEBGP: path.IsEBGP,
		Metric: path.Metric, AIGP: path.AIGP, AIGPPresent: path.AIGPPresent,
	}})
	// refuse-by-default: guards candidateNextHopResolved -- Resolved=false excludes the candidate; the failed lookup is recorded, reported and not cached.
	if err != nil {
		remote.retryOwed = true
		if remote.noteMetricFailure(true) {
			logger().Error(remoteMetricProblem, "code", codeRemoteMetricFailure, "next-hop", path.NextHop, "prefix", prefix, "error", err)
		}
		return igpcost.Distance{}, false
	}
	remote.noteMetricFailure(false)
	return remoteDistance(out.Distances[0]), true
}

func remoteDistance(d rpc.RouteMetric) igpcost.Distance {
	return igpcost.Distance{Cost: d.Cost, Resolved: d.Resolved, Recursive: d.Recursive, MissingAIGP: d.MissingAIGP, RecursionLoop: d.RecursionLoop}
}

// decidedByFirstRoute reports whether the route that covers the next hop decided
// the answer alone, or the lack of one. The lookup then read no other address,
// so only a route that covers the next hop can change it.
func decidedByFirstRoute(distance igpcost.Distance) bool {
	return !distance.Recursive && !distance.RecursionLoop
}

// sharedDistanceLocked answers for a route from what the engine said about another
// route with the same next hop. That is the same answer when the first route the
// lookup met decided it (shareDistanceLocked keeps no other) and prefix does not
// cover the next hop: installing the route then changes nothing the lookup reads.
// So a table that shares one next hop asks once, not once for each prefix.
// Caller MUST hold remote.mu.
func (remote *remoteRIB) sharedDistanceLocked(prefix netip.Prefix, nextHop netip.Addr) (igpcost.Distance, bool) {
	if prefix.Contains(nextHop.Unmap()) {
		return igpcost.Distance{}, false
	}
	distance, known := remote.prospective[sharedMetricKey(nextHop)]
	if !known {
		return igpcost.Distance{}, false
	}
	return distance, true
}

// shareDistanceLocked keeps an answer for sharedDistanceLocked, unless a route
// the engine lacks can change it. Caller MUST hold remote.mu.
func (remote *remoteRIB) shareDistanceLocked(nextHop netip.Addr, distance igpcost.Distance) {
	if !decidedByFirstRoute(distance) {
		return
	}
	if remote.unsentMattersLocked(distance, nextHop) {
		return
	}
	remote.keepProspectiveLocked(sharedMetricKey(nextHop), distance)
	remote.indexHostLocked(nextHop)
}

// unsentMattersLocked reports whether a route the engine was not sent yet can
// change its answer about nextHop. An answer that followed more than one route
// does not name them, so any such route can. Caller MUST hold remote.mu.
func (remote *remoteRIB) unsentMattersLocked(distance igpcost.Distance, nextHop netip.Addr) bool {
	if len(remote.unsent) == 0 {
		return false
	}
	if !decidedByFirstRoute(distance) {
		return true
	}
	nextHop = nextHop.Unmap()
	return slices.ContainsFunc(remote.unsent, func(prefix netip.Prefix) bool { return prefix.Contains(nextHop) })
}
