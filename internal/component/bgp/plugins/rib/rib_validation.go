// Design: docs/architecture/plugin/rib-storage-design.md -- validation and route selection
// RFC: standards/rfc/short/draft-ietf-sidrops-aspa-verification.md -- Section 5.7 mitigation policy
package rib

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/store"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// validationEligible reads the receive gate for this exact stored generation.
// Only CIDR families have the prefix identity used by validation decisions.
func (r *RIBManager) validationEligible(peer netip.Addr, peerOwner, connectionID uint64, routes *storage.PeerRIB, fam family.Family, wire []byte, msgID uint64) bool {
	if ribevents.IsFlowSpec(fam) {
		key, ok := flowSpecKey(peer, peerOwner, connectionID, fam, wire, routes.IsAddPath(fam))
		key.NetworkInstance = r.networkInstance
		return ok && r.flowSpecEligible(key, msgID)
	}
	if !ribevents.ValidationEnabled() || !storage.IsCIDRFamily(fam) {
		return true
	}
	pathID, prefix, ok := parsePrevKey(fam, wire, routes.IsAddPath(fam))
	if !ok {
		return false
	}
	return ribevents.RouteEligible(ribevents.ValidationRoute{
		NetworkInstance: r.networkInstance, Peer: peer, PeerOwner: peerOwner, ConnectionID: connectionID, Family: fam, Prefix: prefix, PathID: pathID,
	}, msgID)
}

// dispatchText handles one event delivered as text: an enveloped
// bgp-rib/validation-change or bgp-rib/validation-gate from the receive
// store, a replay request on either hop, a gate-query, or a BGP event. Safe for the SDK's one event goroutine only.
func (r *RIBManager) dispatchText(jsonStr string) {
	routes, matched, err := ribevents.DecodeValidationChange(jsonStr)
	if err != nil {
		msg := textbuf.New().Str("bgp-rib: validation-change event refused: ").Err(err).String()
		reportErr := raiseTransientIssue(r.issues, diagnostic.CodeDoctorInternalDefect, "validation-change", msg, fixShowErrors)
		logger().Warn("bgp-rib: validation-change refused",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err, issuequeue.Outcome(reportErr))
		return
	}
	if matched {
		r.validationChanged(routes)
		return
	}
	gate, matched, err := ribevents.DecodeValidationGate(jsonStr)
	if err != nil {
		msg := textbuf.New().Str("bgp-rib: validation-gate event refused: ").Err(err).String()
		reportErr := raiseTransientIssue(r.issues, diagnostic.CodeDoctorInternalDefect, "validation-gate", msg, fixShowErrors)
		logger().Warn("bgp-rib: validation-gate refused",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err, issuequeue.Outcome(reportErr))
		return
	}
	if matched {
		ribevents.NoteValidationGate(gate)
		r.gateState.setGateQueryErr("")
		return
	}
	if r.dispatchReplayRequest(jsonStr) {
		return
	}
	if ribevents.IsGateQuery(jsonStr) {
		if err := r.announceFlowSpecGate(); err != nil {
			logger().Error("bgp-rib: flowspec-gate not announced again: a reader that subscribed late reads no FlowSpec rule",
				"code", codeDoctorBGPRIBGateUnannounced, "fix", r.advertiseRepair(), "error", err)
		}
		return
	}
	handledDeferral, deferErr := r.handleSelectionDeferralText(jsonStr)
	if deferErr != nil {
		logger().Warn("bgp-rib: selection-deferral event ignored", "code", codeDoctorBGPSelectedOutput, "error", deferErr)
	}
	if handledDeferral {
		return
	}
	event, err := parseEvent([]byte(jsonStr))
	if err != nil {
		msg := textbuf.New().Str("bgp-rib: failed to parse BGP event JSON: ").Err(err).String()
		reportErr := raiseTransientIssue(r.issues, diagnostic.CodeDoctorInternalDefect, "event-parse", msg, fixShowErrors)
		logger().Warn("parse error",
			"code", diagnostic.CodeDoctorInternalDefect, "error", err,
			"line", jsonStr[:min(100, len(jsonStr))], issuequeue.Outcome(reportErr))
		return // Don't fail on parse errors
	}
	r.dispatch(event)
}

// validationChanged reruns the same selection and Loc-RIB publication used by
// received UPDATEs. Recovery therefore needs no new UPDATE from the neighbor.
func (r *RIBManager) validationChanged(changes []ribevents.ValidationRoute) {
	// FlowSpec notifications already came from this RIB's reconciliation.
	// Unicast validation changes must also reauthorize every dependent rule.
	revalidate := false
	pass := r.beginAggregateReselection()
	defer pass.end()
	defer func() {
		if revalidate {
			r.reconcileFlowSpecs()
		}
	}()
	for _, key := range changes {
		if key.Family.SAFI == family.SAFIUnicast || key.Family.SAFI == family.SAFIVPN {
			revalidate = true
		}
		if !key.Prefix.IsValid() {
			continue
		}
		r.peerMu.RLock()
		peer := r.bgpPeers[key.PeerOwner]
		addPath := peer != nil && peer.IsAddPath(key.Family)
		r.peerMu.RUnlock()
		var buf [21]byte
		off := 0
		if addPath {
			binary.BigEndian.PutUint32(buf[:4], key.PathID)
			off = 4
		}
		wire := store.PrefixToNLRIInto(key.Prefix, buf[off:])
		wire = buf[:off+len(wire)]
		change, changed := r.electRoute(key.Family, wire, addPath, false, nil, pass)
		if changed {
			r.publishBestChanges([]bestChangeEntry{change}, key.Family)
		}
	}
}

// receivedFamilyAttrs restores the next hop split out of raw.attributes by JSON.
// RFC 4760 Section 3, Network Address of Next Hop: "A variable-length field that
// contains the Network Address of the next router on the path to the destination system."
// The existing writer supplies AFI(2), SAFI(1), NH-length(1), next hop, reserved(1).
// No NLRI is duplicated here: the route storage receives it separately.
func receivedFamilyAttrs(event *Event, fam family.Family, raw []byte) ([]byte, error) {
	nextHop := sentFamilyNextHop(event, fam)
	if nextHop == "" {
		return raw, nil
	}
	addr, err := netip.ParseAddr(nextHop)
	if err != nil {
		return nil, fmt.Errorf("received next hop: %w", err)
	}
	if fam == family.IPv4Unicast && addr.Is4() {
		return raw, nil
	}
	iter := attribute.NewAttrIterator(raw)
	for code, _, _, ok := iter.Next(); ok; code, _, _, ok = iter.Next() {
		if code == attribute.AttrMPReachNLRI {
			return raw, nil
		}
	}
	// RFC 4760 Section 3: preserve the family's advertised next-hop address.
	mp := attribute.NewMPReachNLRI(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI), []netip.Addr{addr}, nil)
	if err := mp.ValidateNextHops(); err != nil {
		return nil, fmt.Errorf("received MP next hop: %w", err)
	}
	// JSON separated these fields; one family-local buffer reunites them before
	// the existing attribute pools take ownership of their values.
	attrs := make([]byte, len(raw)+3+mp.Len())
	copy(attrs, raw)
	attribute.WriteAttrTo(mp, attrs, len(raw))
	return attrs, nil
}

// reconcileReceived runs after the JSON receive path releases peerMu, matching
// the structured path's best-path publication for both adds and withdrawals.
func (r *RIBManager) reconcileReceived(event *Event) {
	peer := event.GetPeerAddress()
	// An aggregate waits for the last election of the UPDATE, as on the
	// structured path (handleReceivedStructured).
	pass := r.beginAggregateReselection()
	defer pass.end()
	for _, fam := range event.RawWithdrawnFamilies() {
		if r.selectionDefer.isDeferred(fam) {
			continue
		}
		withdrawn, err := event.GetRawWithdrawnBytes(fam)
		// handleReceivedPool logged the family and stored nothing from it, so
		// there is nothing to reconcile.
		if err != nil {
			continue
		}
		r.reconcileReceivedNLRIs(peer, fam, withdrawn, event.AddPath[fam], true, pass)
	}
	for _, fam := range event.RawNLRIFamilies() {
		if r.selectionDefer.isDeferred(fam) {
			continue
		}
		nlri, err := event.GetRawNLRIBytes(fam)
		// handleReceivedPool logged the family and stored nothing from it.
		if err != nil {
			continue
		}
		r.reconcileReceivedNLRIs(peer, fam, nlri, event.AddPath[fam], false, pass)
	}
}

// reconcileReceivedNLRIs preserves the native action through framing and identity.
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field MUST be ignored."
// Native layout after an optional four-byte ADD-PATH identifier:
//
//	Offset  0          1..3                 4..
//	        Length     Compatibility       Prefix (VPN includes its RD)
//
// Announcements instead carry a label stack. Registered keys strip those fields
// for CIDR elections; opaque elections retain their native NLRI and action.
// pass collects the aggregates the elections reach (electRoute).
func (r *RIBManager) reconcileReceivedNLRIs(peer string, fam family.Family, data []byte, addPath, withdraw bool, pass *aggregateReselection) {
	if !nlrisplit.Supported(fam) {
		return
	}
	split := nlrisplit.Split
	op := nlriOpAnnounce
	if withdraw {
		split = nlrisplit.SplitWithdrawn
		op = nlriOpWithdrawal
	}
	prefixes, err := split(fam, data, addPath)
	if err != nil {
		r.noteNLRISplitFailure(peer, fam, op, err, len(prefixes))
	}
	cidr := nlrisplit.KeysByCIDR(fam)
	for _, wire := range prefixes {
		electionAddPath := addPath
		if cidr {
			raw, ok := routeKeyOf(wire, addPath)
			if !ok {
				continue
			}
			var scratch [nlrisplit.PrefixKeyScratchSize]byte
			// RFC 8277 Section 2.4: the Compatibility value does not identify a route.
			wire, err = nlrisplit.RouteCIDR(fam, raw, scratch[:], withdraw)
			if err != nil {
				continue
			}
			// The election spans all path identifiers of the normalized prefix.
			electionAddPath = false
		}
		// RFC 8277 Section 2.4: opaque route keys still need withdrawal context.
		change, changed := r.electRoute(fam, wire, electionAddPath, withdraw, nil, pass)
		if changed {
			r.publishBestChanges([]bestChangeEntry{change}, fam)
		}
	}
}

// replaySourceRefused answers which copies in familyRoutes validation has
// since rejected at their source, asking the receive gate once for the whole
// family (ribevents.RouteEligibleBatch), so a gate owner in another process is
// asked once per ribevents.EligibilityBatchMax copies rather than once per
// route. A locally injected route has no source peer and is never refused. A
// nil set refuses none. Caller MUST hold r.peerMu.
func (r *RIBManager) replaySourceRefused(fam family.Family, familyRoutes ribOutFamilyView) map[ribOutKey]struct{} {
	if !ribevents.ValidationEnabled() {
		return nil
	}
	var refused map[ribOutKey]struct{}
	keys := make([]ribOutKey, 0, familyRoutes.Len())
	queries := make([]ribevents.EligibilityQuery, 0, familyRoutes.Len())
	familyRoutes.Range(func(key ribOutKey, entry ribOutEntry) bool {
		if !key.Prefix.IsValid() {
			return true
		}
		if entry.SourcePeer == "" {
			return true
		}
		peer, err := netip.ParseAddr(entry.SourcePeer)
		if err != nil {
			refused = refuseReplay(refused, key)
			return true
		}
		keys = append(keys, key)
		queries = append(queries, ribevents.EligibilityQuery{Route: ribevents.ValidationRoute{
			NetworkInstance: r.networkInstance, Peer: peer, PeerOwner: entry.SourceOwner, ConnectionID: entry.SourceConnectionID, Family: fam, Prefix: key.Prefix, PathID: key.PathID,
		}})
		return true
	})
	answers := make([]bool, len(queries))
	ribevents.RouteEligibleBatch(queries, answers)
	for i, eligible := range answers {
		if !eligible {
			refused = refuseReplay(refused, keys[i])
		}
	}
	return refused
}

// refuseReplay adds key to refused, making the set on first use.
func refuseReplay(refused map[ribOutKey]struct{}, key ribOutKey) map[ribOutKey]struct{} {
	if refused == nil {
		refused = make(map[ribOutKey]struct{})
	}
	refused[key] = struct{}{}
	return refused
}

// candidateGate holds one selection's receive-gate questions, one per
// candidate, so the gate is asked once for the whole selection
// (ribevents.RouteEligibleBatch) rather than once per path. The slices keep
// their capacity in candidateGatePool, so a selection allocates nothing once
// warm. Not safe for concurrent use: one selection owns a gate at a time.
type candidateGate struct {
	queries []ribevents.EligibilityQuery
	answers []bool
}

var candidateGatePool = sync.Pool{New: func() any { return new(candidateGate) }}

// acquireCandidateGate takes a gate from the pool. The caller MUST hand it
// back with releaseCandidateGate.
func acquireCandidateGate() *candidateGate {
	gate, ok := candidateGatePool.Get().(*candidateGate)
	if !ok {
		gate = new(candidateGate)
	}
	return gate
}

// releaseCandidateGate returns gate to the pool. It MUST follow
// acquireCandidateGate, once.
func releaseCandidateGate(gate *candidateGate) {
	clear(gate.queries)
	gate.queries = gate.queries[:0]
	gate.answers = gate.answers[:0]
	candidateGatePool.Put(gate)
}

// filter asks the gate about every queued question, where queries[i] names
// candidates[i], and returns the eligible candidates in order, releasing the
// others (releaseCandidates).
func (g *candidateGate) filter(candidates []*Candidate) []*Candidate {
	if len(g.queries) == 0 {
		return candidates
	}
	g.answers = slices.Grow(g.answers[:0], len(g.queries))[:len(g.queries)]
	ribevents.RouteEligibleBatch(g.queries, g.answers)
	kept := candidates[:0]
	for i, c := range candidates {
		if g.answers[i] {
			kept = append(kept, c)
			continue
		}
		releaseCandidates(candidates[i : i+1])
	}
	clear(candidates[len(kept):])
	return kept
}

// dropIneligible removes from items every one the receive gate refuses,
// asking it once for all of them (ribevents.RouteEligibleBatch), so a gate
// owner in another process answers one command per
// ribevents.EligibilityBatchMax questions: queries[i] names items[asked[i]],
// and asked is ascending. An item no query names is kept. The order of the
// kept items is unchanged.
func dropIneligible[T any](items []T, asked []int, queries []ribevents.EligibilityQuery) []T {
	if len(queries) == 0 {
		return items
	}
	answers := make([]bool, len(queries))
	ribevents.RouteEligibleBatch(queries, answers)
	kept := items[:0]
	next := 0
	for i := range items {
		if next < len(asked) && asked[next] == i {
			eligible := answers[next]
			next++
			if !eligible {
				continue
			}
		}
		kept = append(kept, items[i])
	}
	clear(items[len(kept):])
	return kept
}
