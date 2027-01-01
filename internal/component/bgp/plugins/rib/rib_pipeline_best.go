// Design: docs/architecture/plugin/rib-storage-design.md — best-path pipeline for show rib bgp | best,
//
//	and the retained read that lets its walk write with no lock held
//
// Design: docs/architecture/api/commands.md — unified show rib route row layout and nested BGP attributes
//
// Overview: rib.go — RIB plugin core types and event handlers
// Related: rib_pipeline.go — iterator pipeline for show commands (scope, filters, terminals)
// Related: rib_commands.go — command handling and JSON responses
// Related: bestpath.go — best-path selection (gatherCandidatesLocked, SelectBest)
package rib

import (
	"encoding/binary"
	"encoding/json"
	"iter"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/store"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// --- Best-path source ---

// bestEntry is one best-path result: the item a consumer reads, and where its
// pool entry is re-resolved when the item is pulled.
//
// The two are apart because the item travels and the reference does not. A
// RouteItem that carried a live attribute reference from construction to the row that
// writes it would be reading attributes nothing kept alive, since a route
// removed in between releases its handles under the storage lock alone
// (PeerRIB.LookupRetained).
type bestEntry struct {
	item            RouteItem
	peerRIB         *storage.PeerRIB // the winning peer's RIB, nil when it has gone
	nlri            []byte           // the key of the winning route inside that RIB
	leakedFromTable uint32           // non-zero when winning path is in vrfLeaks
}

// bestFault names one route whose best-path election could not be recorded
// because the best-path interner table was full (C-13, AC-20). `| best`
// answers a rejected row for each such route rather than silently omitting it.
type bestFault struct {
	fam    family.Family
	prefix string
}

// json encodes the rejected row carrying the doctor code logged when the
// election could not be recorded.
func (f bestFault) json() string {
	var tb textbuf.Buffer
	tb.Str(`{"code":`).Quoted(codeDoctorBGPBestChangeUntracked).
		Str(`,"family":`).Quoted(f.fam.String()).
		Str(`,"prefix":`).Quoted(f.prefix).
		Str(`,"message":"best-path election could not be recorded because the best-path interner table is full"}`)
	return tb.String()
}

// matchesStages reports whether f survives any family or prefix filter on the
// `| best` line so an unrelated unrecorded route is not reported under a
// narrowed query.
func (f bestFault) matchesStages(stages []pipelineStage) bool {
	for i := range stages {
		switch stages[i].kind {
		case rowKeyFamily:
			if f.fam != stages[i].family {
				return false
			}
		case rowKeyPrefix:
			if !strings.HasPrefix(f.prefix, stages[i].arg) {
				return false
			}
		}
	}
	return true
}

// bestSource iterates over the recorded best-path selections (winner and any
// recorded multipath siblings per route).
//
// Construction takes and releases peerMu around the peer-map reads and reads
// each route's recorded selection from its bestPrev shard with no peerMu or
// PeerRIB lock held (R-14). Therefore the caller MUST NOT hold peerMu or any
// PeerRIB lock when calling newBestSource. The DRAIN needs no such lock: Next
// re-resolves each item's pool entry and retains it.
//
// The reference covers the item Next LAST handed over and nothing else, because
// Next gives the previous one back on every pull. At most one is held at a time,
// which is what makes a walk of a million rows affordable. A stage that HOLDS
// items past the pull that produced them is therefore outside that cover and
// MUST take a reference of its own: `last N` is that stage, and applyBestStages
// is where it is given one.
//
// The caller MUST call release when it stops pulling, whatever stopped it, so
// the last reference does not outlive the walk.
type bestSource struct {
	rib     *RIBManager
	entries []bestEntry
	faults  []bestFault
	idx     int
	count   int

	// held is the pool entry the item Next last returned refers to. It is
	// retained inside the storage lock and given back by the next pull or by
	// release, so a row is encoded from attributes that cannot be freed under it.
	held      storage.RouteEntry
	heldValid bool
}

// bestRouteKey builds the lookup key used by the reason terminal's
// candidates-by-prefix map. Must match the key format used by newBestSource
// when populating that map.
func bestRouteKey(familyName, prefix string) string {
	var tb textbuf.Buffer
	return tb.Str(familyName).Byte('|').Str(prefix).String()
}

// newBestSource builds the per-route best-path item list from BGP's recorded
// elections (bestPrevStore for CIDR and non-CIDR routes, flowSpecState.best
// for FlowSpec) without re-running elections during the walk (C-13, C-14).
//
// Caller MUST NOT hold r.peerMu or any PeerRIB lock (R-14): Phase 1 collects
// unique BGP routes under peerMu.RLock and releases it, Phase 2 reads each
// route's recorded selection from its bestPrev shard with no peer lock held,
// and Phase 3 resolves each member's PeerRIB (and, when stashCandidates is
// non-nil for `| reason`, gathers the route's candidates) under peerMu.RLock.
func newBestSource(r *RIBManager, selectorStr string, stashCandidates map[string][]*Candidate) *bestSource {
	sel := selector.ParseDefault(selectorStr)
	type routeKey struct {
		fam        family.Family
		nlriKey    string
		addPath    bool // nlriKey leads with a path identifier
		familyName string
		prefix     string
	}
	// electionKey names one election: a CIDR route by its parsed, masked
	// prefix, every other route by its route key (routeIdentity). Keying a CIDR
	// route on its wire bytes would split one prefix into two elections when
	// two sessions encode it with different bits past the prefix length, which
	// the wire allows in the last octet and NLRIToPrefix discards.
	type electionKey struct {
		fam   family.Family
		pfx   netip.Prefix
		route string
	}
	seen := make(map[electionKey]routeKey)

	// Phase 1: collect unique BGP routes across matching peers under peerMu.RLock,
	// then release peerMu before reading any bestPrev shard (R-14).
	r.peerMu.RLock()
	collect := func(peerRIB *storage.PeerRIB) {
		// Read the ADD-PATH flags before the iteration, for the reason
		// PeerRIB.IsAddPath states: asking inside the callback takes the read
		// lock the iteration already holds, and a writer arriving between the
		// two wedges both.
		addPath := peerRIB.AddPathFamilies()
		peerRIB.IterateSorted(func(fam family.Family, nlriBytes []byte, _ storage.RouteEntry) bool {
			fStr := formatFamily(fam)
			pStr := formatNLRIAsPrefix(fam, nlriBytes, addPath[fam])
			// One election per route: every path id of a prefix or of a
			// non-CIDR route key, from every peer in either ADD-PATH mode,
			// lands on one key, so the route answers with one selection (RFC 8277
			// Section 3.1, RFC 7911 Section 2).
			key := electionKey{fam: fam}
			if storage.IsCIDRFamily(fam) {
				_, pfx, ok := parsePrevKey(fam, nlriBytes, addPath[fam])
				if !ok {
					return true
				}
				key.pfx = pfx.Masked()
			} else {
				var scratch [nlrisplit.PrefixKeyScratchSize]byte
				identity, ok := routeIdentity(fam, nlriBytes, addPath[fam], false, scratch[:])
				if !ok {
					return true
				}
				key.route = string(identity)
			}
			if _, ok := seen[key]; !ok {
				seen[key] = routeKey{fam: fam, nlriKey: string(nlriBytes), addPath: addPath[fam], familyName: fStr, prefix: pStr}
			}
			return true
		})
	}
	for peer, peerRIB := range r.bgpPeers {
		if !r.selectsPeer(sel, peer) {
			continue
		}
		collect(peerRIB)
	}
	for peer, peerRIB := range r.ribInPool[bgpProtocolID] {
		if !sel.MatchesPeerKey(peer) {
			continue
		}
		collect(peerRIB)
	}
	if r.vrfLeaks != nil {
		for k := range r.vrfLeaks.entries {
			if !r.selectsLeakedMemberLocked(sel, leakedStoreOwner(k.sourceTable), r.vrfLeaks.entries[k].peerAddr) {
				continue
			}
			var nlriBuf [cidrKeyOctetsMax]byte
			nlri := store.PrefixToNLRIInto(k.pfx, nlriBuf[:])
			if nlri == nil {
				continue
			}
			ek := electionKey{fam: k.fam, pfx: k.pfx.Masked()}
			if _, ok := seen[ek]; !ok {
				seen[ek] = routeKey{
					fam:        k.fam,
					nlriKey:    string(nlri),
					familyName: formatFamily(k.fam),
					prefix:     k.pfx.String(),
				}
			}
		}
	}
	r.peerMu.RUnlock()

	// Phase 2: read each route's recorded selection with NO peerMu held (R-14).
	type resolvedRoute struct {
		rk       routeKey
		key      electionKey
		winner   recordedMember
		siblings []recordedMember
	}
	resolved := make([]resolvedRoute, 0, len(seen))
	var faults []bestFault
	flowState := r.flowSpec.Load()

	for key, rk := range seen {
		if ribevents.IsFlowSpec(rk.fam) {
			if flowState == nil {
				continue
			}
			winner := flowState.best[flowSpecRule{family: rk.fam, nlri: key.route}]
			if winner == nil {
				continue
			}
			resolved = append(resolved, resolvedRoute{
				rk:  rk,
				key: key,
				winner: recordedMember{
					owner:   winner.storeOwner,
					peer:    winner.key.Peer.String(),
					pathID:  winner.key.PathID,
					addPath: winner.addPath,
					route:   winner.key.NLRI,
				},
			})
			continue
		}
		rec := r.lookupRecordedSelection(rk.fam, storage.IsCIDRFamily(rk.fam), key.pfx, key.route)
		if rec.unrecorded {
			faults = append(faults, bestFault{fam: rk.fam, prefix: rk.prefix})
			continue
		}
		if !rec.recorded {
			continue
		}
		resolved = append(resolved, resolvedRoute{
			rk:       rk,
			key:      key,
			winner:   rec.winner,
			siblings: rec.siblings,
		})
	}

	// Phase 3: resolve each recorded member's PeerRIB under peerMu.RLock,
	// filtering winners and multipath siblings against sel so `| limit peer`
	// and `| limit asn` never emit routes won by another peer, and gather
	// candidates when the `| reason` terminal asked for them.
	entries := make([]bestEntry, 0, len(resolved))
	r.peerMu.RLock()
	matchesMember := func(member recordedMember) bool {
		if isLeakedStoreOwner(member.owner) {
			return r.selectsLeakedMemberLocked(sel, member.owner, member.peer)
		}
		if member.owner != 0 {
			return r.selectsPeer(sel, member.owner)
		}
		return sel.MatchesPeerKey(member.peer)
	}
	for i := range resolved {
		rr := &resolved[i]
		// One row per matching member path of the recorded selection: the
		// winner, then each multipath sibling in recorded decision order,
		// every one selected, and each carrying the size of the equal-cost set
		// when there is one (AC-3).
		ecmpPaths := 0
		if len(rr.siblings) > 0 {
			ecmpPaths = 1 + len(rr.siblings)
		}
		var matchedPrefix string
		if matchesMember(rr.winner) {
			winner := r.bestRecordedEntry(rr.rk.fam, rr.key.pfx, rr.key.route, rr.winner, bestFactBest, ecmpPaths)
			entries = append(entries, winner)
			matchedPrefix = winner.item.Prefix
		}
		for _, sibling := range rr.siblings {
			if !matchesMember(sibling) {
				continue
			}
			entry := r.bestRecordedEntry(rr.rk.fam, rr.key.pfx, rr.key.route, sibling, bestFactNotBest, ecmpPaths)
			entries = append(entries, entry)
			if matchedPrefix == "" {
				matchedPrefix = entry.item.Prefix
			}
		}
		if stashCandidates != nil && matchedPrefix != "" {
			candidates := r.gatherCandidatesForLocked(rr.rk.fam, []byte(rr.rk.nlriKey), rr.rk.addPath, candidateAdmissionInspect)
			releaseCandidates(candidates)
			stashCandidates[bestRouteKey(rr.rk.familyName, matchedPrefix)] = candidates
		}
	}
	r.peerMu.RUnlock()

	// Sort by family then prefix for stable output. The sort is stable so a
	// prefix's winner stays ahead of its siblings, in recorded decision order.
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].item.Family != entries[j].item.Family {
			return family.FamilyLess(entries[i].item.Family, entries[j].item.Family)
		}
		return entries[i].item.Prefix < entries[j].item.Prefix
	})
	sort.Slice(faults, func(i, j int) bool {
		if faults[i].fam != faults[j].fam {
			return family.FamilyLess(faults[i].fam, faults[j].fam)
		}
		return faults[i].prefix < faults[j].prefix
	})

	return &bestSource{rib: r, entries: entries, faults: faults}
}

// bestRecordedEntry builds one bestEntry from a recorded selection member
// (winner or multipath sibling), keyed by its own NLRI in its own peer's RIB.
// Preserves pathID and addPath on the RouteItem so ADD-PATH `| best` rows carry
// `path-id` and `add-path` under `attributes` (AC-3).
//
// Caller MUST hold r.peerMu.RLock: the bgpPeers and ribInPool reads below are
// protected by it.
func (r *RIBManager) bestRecordedEntry(
	fam family.Family, pfx netip.Prefix, routeKey string, member recordedMember,
	fact bestFact, ecmpPaths int,
) bestEntry {
	var nlri []byte
	var prefix string
	if storage.IsCIDRFamily(fam) {
		buf := make([]byte, cidrKeyOctetsMax)
		head := 0
		if member.addPath {
			binary.BigEndian.PutUint32(buf, member.pathID)
			head = 4
		}
		tail := store.PrefixToNLRIInto(pfx, buf[head:])
		if tail == nil {
			panic("BUG: bestRecordedEntry: a parsed prefix does not fit cidrKeyOctetsMax")
		}
		nlri = buf[:head+len(tail)]
		prefix = formatNLRIAsPrefix(fam, nlri, member.addPath)
	} else {
		nlri = framedRouteNLRI(nil, member.route, member.pathID, member.addPath)
		prefix = formatNLRIAsPrefix(fam, nlri, member.addPath)
	}

	// Record where the member's pool entry is, rather than the entry itself.
	// Next resolves and retains it when the item is pulled, so the attributes
	// a row is built from are read under a reference and never from a handle
	// this construction happened to see.
	var peerRIB *storage.PeerRIB
	var leakedFromTable uint32
	switch {
	case isLeakedStoreOwner(member.owner):
		leakedFromTable = leakedSourceTable(member.owner)
	case member.owner == 0:
		peerRIB = r.ribInPool[bgpProtocolID][member.peer]
	default:
		peerRIB = r.bgpPeers[member.owner]
	}
	item := RouteItem{
		Peer:              member.peer,
		Family:            fam,
		Prefix:            prefix,
		Direction:         rpc.DirectionReceived,
		Best:              fact,
		selected:          selectionSelected,
		ecmpPaths:         ecmpPaths,
		networkInstance:   r.networkInstance,
		tableName:         r.tableName(),
		tableID:           r.tableNumber(),
		route:             pfx,
		pathID:            member.pathID,
		addPath:           member.addPath,
		storeOwner:        member.owner,
		nativeDestination: routeKey,
	}
	return bestEntry{item: item, peerRIB: peerRIB, nlri: nlri, leakedFromTable: leakedFromTable}
}

// Next resolves the item's pool entry and RETAINS it, so every consumer
// downstream -- a filter reading an AS path, the row that writes the answer --
// dereferences attributes a reference keeps alive rather than a handle the RIB
// may already have released.
//
// The reference of the previous item is given back here, so a filter that drops
// an item costs nothing and at most one entry is held at a time. The last one is
// given back by release, which the caller owes on every way out.
//
// A route withdrawn between construction and this pull resolves to nothing, and
// the row then carries the prefix and its winner with no attributes. That is the
// price of not holding a lock across the answer, and it is a state only a
// concurrent withdrawal reaches.
//
// A best row writes `age` null, in the walk and in a terminal's answer alike
// (C-11 of spec-show-rib-5-bgp-rib). The RIB records when the winning route's
// attributes last changed and never when that route became the best one, and
// a reader of a best row would take one number for the second. So Next takes
// no reading of the route clock, writeRouteAge then writes nothing for the
// item, and the row keeps the null showRow wrote. The path's age stays on its
// received row.
func (s *bestSource) Next() (RouteItem, bool) {
	s.release()
	if s.idx >= len(s.entries) {
		return RouteItem{}, false
	}
	entry := s.entries[s.idx]
	s.idx++
	s.count++

	item := entry.item
	if entry.peerRIB != nil {
		if held, ok := entry.peerRIB.LookupRetained(item.Family, entry.nlri); ok {
			s.held, s.heldValid = held, true
			item.HasInEntry = true
			item.InEntry = held
			// The guard that keeps a best row's `age` null: with no reading
			// the row has no age to write (RouteTime.AgeAt).
			item.readAt = storage.RouteTimeUnrecorded
		}
	} else if entry.leakedFromTable != 0 && s.rib != nil && item.route.IsValid() {
		if held, ok := s.rib.lookupLeakedRetained(entry.leakedFromTable, item.Family, item.route); ok {
			s.held, s.heldValid = held, true
			item.HasInEntry = true
			item.InEntry = held
			item.readAt = storage.RouteTimeUnrecorded
		}
	}
	return item, true
}

// release gives back the pool entry the last pulled item refers to. It is safe
// to call more than once and safe to call when nothing was ever pulled, so the
// caller can defer it beside the construction it pairs with.
func (s *bestSource) release() {
	if !s.heldValid {
		return
	}
	s.held.Release()
	s.heldValid = false
}

func (s *bestSource) Meta() PipelineMeta {
	return PipelineMeta{Count: s.count}
}

// --- Best-path pipeline builder ---

// bestPipeline builds and executes a pipeline from best-path source, with the
// filter and terminal stages the engine declared for the line
// (parseBestPipelineOperations). Called by handleCommand for "show rib bgp | best".
//
// With no terminal stage the answer is the WALK: the rows are handed over one at
// a time, so a table of a million best paths reaches the operator without the
// daemon holding it as one document, and no socket write happens while peerMu is
// held (bestPathRows).
//
// A terminal stage folds the walk into one number or one document here, so those
// answers are built before the answer opens. newBestSource takes and drops
// peerMu around its peer-map phases (never holding peerMu across a bestPrev
// shard read lock, R-14), and the pool entry each row reads is retained by
// bestSource.Next and given back by source.release, which the deferred call
// below owes on every way out.
func (r *RIBManager) bestPipeline(selector string, operations []sdk.PipeOperation) any {
	pipeSelector, stages, errMsg := parseBestPipelineOperations(operations)
	if errMsg != "" {
		return refusePipeline(errMsg, "show rib bgp | best | count")
	}
	if err := validateRPKIStages(scopeReceived, operations, stages); err != nil {
		return pipelineRefusal{reason: err}
	}
	if pipeSelector != "" {
		selector = pipeSelector
	}

	if !hasTerminal(stages) {
		if hasRPKIFilter(stages) {
			source := newBestSource(r, selector, nil)
			return r.collectRPKIRows(source, source.release, stages, source.faults)
		}
		return sdk.Records{Key: showRowsEnvelopeKey, Rows: r.bestPathRows(selector, stages)}
	}

	var candidatesByKey map[string][]*Candidate
	if hasReasonTerminal(stages) {
		candidatesByKey = make(map[string][]*Candidate)
	}

	// A terminal builds its whole answer here. newBestSource takes and drops
	// peerMu around its peer-map phases so it never holds peerMu across a
	// bestPrev shard lock (R-14); the drain resolves retained entries directly.
	source := newBestSource(r, selector, candidatesByKey)
	defer source.release()

	var inspection inspectionRun
	defer inspection.release()
	current := applyBestStagesTo(source, stages, &inspection)

	// Reason terminal: drive a specialized drain that consults the stash.
	if hasReasonTerminal(stages) {
		rt := newBestReasonTerminal(current, candidatesByKey)
		meta := rt.Meta()
		if inspection.err != nil {
			return pipelineRefusal{reason: inspection.err}
		}
		if meta.Refusal != nil {
			return pipelineRefusal{reason: meta.Refusal}
		}
		return json.RawMessage(meta.JSON)
	}

	// Execute terminal — drain it and return metadata
	meta := current.Meta()
	if inspection.err != nil {
		return pipelineRefusal{reason: inspection.err}
	}
	if meta.Refusal != nil {
		return pipelineRefusal{reason: meta.Refusal}
	}
	if meta.JSON != "" {
		return json.RawMessage(meta.JSON)
	}

	// count terminal
	return map[string]any{jsonKeyCount: meta.Count}
}

// bestPathRows is the walk `show rib bgp | best` answers with when no terminal
// folds it into something else.
//
// WHERE THE LOCK BOUNDARY IS. newBestSource takes and drops peerMu around its
// peer-map phases (and reads bestPrev shards with no peerMu held, R-14), so it
// returns with no lock held before the first row is handed over. The answer
// writer appends each row and writes its line INSIDE the yield below
// (WriteRecordAnswer, pkg/plugin/rpc/answer_write.go), so a lock held across
// that yield would be a lock held across a socket write. This function holds
// none: the storage lock is taken and given back inside bestSource.Next.
//
// WHAT CROSSES THE BOUNDARY. Bytes, and nothing else. Each row is encoded into a
// buffer this walk owns and the writer copies it into the line it is building,
// so no attribute reference, no RIB pointer and no map reference outlives the row. The
// attributes those bytes are read from are covered by a reference bestSource.Next
// takes inside the storage lock, which is what makes the dereference safe with
// no lock held at all.
//
// Nothing here starts a goroutine, for the answer or for a row
// (ai/rules/goroutine-lifecycle.md). The walk runs on the goroutine serving the
// command, and it ends when the rows run out or when the consumer stops it,
// which is how `| first 10` bounds a read of a million best paths.
func (r *RIBManager) bestPathRows(selectorStr string, stages []pipelineStage) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		source := newBestSource(r, selectorStr, nil)
		defer source.release()

		var inspection inspectionRun
		defer inspection.release()
		current := applyBestStagesTo(source, stages, &inspection)

		// A policy stage that could not judge a path ends the walk with a
		// rejected row after the rows it kept, as on the scoped walk.
		if !streamRows(current, func() error { return inspection.err }, yield) {
			return
		}
		// Any route whose election could not be recorded is reported as a
		// rejected row rather than silently omitted (C-13, AC-20).
		for _, fault := range source.faults {
			if !fault.matchesStages(stages) {
				continue
			}
			if !yield(rpc.RowRecord{Fault: rpc.RawRow(fault.json())}) {
				return
			}
		}
	}
}

// applyBestStages builds the stage chain over a bestSource and reports the
// release that chain owes.
//
// bestSource.Next gives an item's pool reference back on the NEXT pull, so the
// reference covers the item last handed over and nothing else. A stage that
// HOLDS items past that pull therefore needs a reference of its own, and `last
// N` is the one stage that holds them: lastFilter.drain pulls the whole walk
// into a ring and emits from it afterwards. Without this, every row `show rib
// bgp | best | last N` produces but the final one is encoded from handles the RIB
// may already have released, and in a release build a released slot is
// re-interned with other bytes (PeerRIB.LookupRetained).
//
// The caller MUST call the returned release on every way out, beside
// bestSource.release. It is bounded by N, which is what makes the ring's
// references affordable where retaining the whole walk would not be.
// The stage run owns the references buffered by each last filter.
func applyBestStages(source *bestSource, stages []pipelineStage) (pipelineIterator, func()) {
	inspection := &inspectionRun{}
	return applyBestStagesTo(source, stages, inspection), inspection.release
}

// applyBestStagesTo builds the stage chain over a bestSource in run, which
// then holds the references the chain owes and the error a policy stage met.
// The caller MUST call run.release on every way out.
func applyBestStagesTo(source *bestSource, stages []pipelineStage, run *inspectionRun) pipelineIterator {
	var current pipelineIterator = source
	for i := range stages {
		if stages[i].kind == bestTerminalReason {
			continue
		}
		current = run.apply(stages[i], current)
	}
	return current
}

// bestTerminalReason is the keyword that activates the cmd-9 "reason"
// terminal. It lives local to rib_pipeline_best.go because "reason" only
// makes sense in the best-path pipeline -- the generic scoped pipeline
// does not compute per-prefix candidates.
const bestTerminalReason = "reason"

// hasReasonTerminal reports whether any stage is the reason terminal.
func hasReasonTerminal(stages []pipelineStage) bool {
	for i := range stages {
		if stages[i].terminal && stages[i].kind == bestTerminalReason {
			return true
		}
	}
	return false
}

// parseBestPipelineOperations reads the operations the engine declared for
// `show rib bgp | best` (no scope: keyed `| limit` filters, reducers, and
// optional `| reason` terminal). A terminal is the last operation the
// dispatcher hands, so one handed after it is an internal fault
// (afterTerminalProblem).
func parseBestPipelineOperations(operations []sdk.PipeOperation) (string, []pipelineStage, string) {
	selector := ""
	var stages []pipelineStage
	terminal := "" // the terminal read so far, none yet
	for _, operation := range operations {
		keyword := operation.Name
		if keyword == pipeOpBest {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", nil, problem
			}
			continue
		}
		if keyword == pipeOpRecursive {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", nil, problem
			}
			continue
		}
		if keyword == pipeOpDepth {
			value, problem := operationValue(operation, errDepthRequiresPositiveNumber)
			if problem != "" {
				return "", nil, problem
			}
			n, err := strconv.Atoi(value)
			if err != nil {
				return "", nil, errDepthRequiresPositiveNumber
			}
			if n <= 0 {
				return "", nil, errDepthRequiresPositiveNumber
			}
			continue
		}
		if terminalKeywords[keyword] || keyword == bestTerminalReason {
			if problem := operationTakesNoValue(operation); problem != "" {
				return "", nil, problem
			}
			if terminal != "" {
				return "", nil, afterTerminalProblem(terminal, keyword)
			}
			terminal = keyword
			stages = append(stages, pipelineStage{kind: keyword, terminal: true})
			continue
		}
		if problem := retiredFilterRefusal(keyword); problem != "" {
			return "", nil, problem
		}
		if keyword != filterLimit && keyword != filterCIDROnly && !narrowingViewKeywords[keyword] && !filterKeywords[keyword] {
			var tb textbuf.Buffer
			return "", nil, tb.Str("unknown keyword: ").Str(keyword).String()
		}
		if terminal != "" {
			return "", nil, afterTerminalProblem(terminal, keyword)
		}
		if keyword == filterLimit {
			key, value, problem := parseLimitOperation(operation)
			if problem != "" {
				return "", nil, problem
			}
			switch key {
			case rowKeyPeer:
				if selector != "" {
					return "", nil, "duplicate peer filter"
				}
				selector = value
			case limitKeyASN:
				peerSelector, problem := peerSelectorOfASN(value, selector)
				if problem != "" {
					return "", nil, problem
				}
				selector = peerSelector
			case filterCovering:
				return "", nil, coveringOnBestRefusal
			case filterExact:
				return "", nil, exactOnBestRefusal
			case filterLongestMatch:
				return "", nil, longestMatchOnBestRefusal
			case limitKeyProtocol:
				return "", nil, "limit protocol is not available with | best; use show rib <proto>"
			case filterCommunityList, filterASPathList:
				var tb textbuf.Buffer
				return "", nil, tb.Str("limit ").Str(key).Str(" is not available with | best; use show rib bgp | limit ").
					Str(key).Str(" <name>").String()
			case rowKeyFamily, rowKeyPrefix, filterLonger, rowKeyNextHop, rowKeyTable, rowKeyTableID,
				filterPath, filterRegexp, filterCommunity, filterOrigin, filterRPKI, filterStale:
				stage, stageErr := buildValueFilterStage(key, value)
				if stageErr != "" {
					return "", nil, stageErr
				}
				stage.row = showRowJSON
				stages = append(stages, stage)
			default:
				var tb textbuf.Buffer
				return "", nil, tb.Str("limit does not accept key ").Quoted(key).
					Str(" (valid keys: ").Str(validLimitKeysList).Byte(')').String()
			}
			continue
		}
		stage, problem := filterStage(operation)
		if problem != "" {
			return "", nil, problem
		}
		stage.row = showRowJSON
		stages = append(stages, stage)
	}
	return selector, stages, ""
}

// --- Best-path reason terminal ---

// bestReasonTerminal drains the filtered best-path items and, for each
// surviving prefix, re-runs the decision process with narration via
// SelectBestExplain. The stashed candidate slices come from newBestSource.
// Output JSON shape:
//
//	{"best-path-reason": [{"family","prefix","winner-peer","steps":[{"step","winner","reason"}]}]}
type bestReasonTerminal struct {
	upstream        pipelineIterator
	candidatesByKey map[string][]*Candidate
	meta            PipelineMeta
	drained         bool
}

func newBestReasonTerminal(upstream pipelineIterator, candidatesByKey map[string][]*Candidate) *bestReasonTerminal {
	return &bestReasonTerminal{upstream: upstream, candidatesByKey: candidatesByKey}
}

// Next is present so bestReasonTerminal satisfies PipelineIterator, but the
// terminal materializes the entire explanation at drain time -- Next always
// reports end-of-stream after drain.
func (rt *bestReasonTerminal) Next() (RouteItem, bool) {
	if !rt.drained {
		rt.drain()
	}
	return RouteItem{}, false
}

func (rt *bestReasonTerminal) Meta() PipelineMeta {
	if !rt.drained {
		rt.drain()
	}
	return rt.meta
}

// reasonStep is the JSON shape for a single pairwise comparison inside an
// explanation entry.
type reasonStep struct {
	Step       string `json:"step"`
	Incumbent  string `json:"incumbent"`
	Challenger string `json:"challenger"`
	Winner     string `json:"winner"`
	Reason     string `json:"reason"`
}

// reasonEntry is the JSON shape for a per-prefix explanation.
type reasonEntry struct {
	Family     string       `json:"family"`
	Prefix     string       `json:"prefix"`
	WinnerPeer string       `json:"winner-peer"`
	Candidates []string     `json:"candidates"` // peer addresses in original order
	Steps      []reasonStep `json:"steps"`
}

func (rt *bestReasonTerminal) drain() {
	rt.drained = true

	entries := make([]reasonEntry, 0)
	// The walk hands one item per member path, so a prefix with multipath
	// siblings arrives more than once; its decision is explained once.
	explained := make(map[string]bool)
	for {
		item, ok := rt.upstream.Next()
		if !ok {
			break
		}
		key := bestRouteKey(item.Family.String(), item.Prefix)
		if explained[key] {
			continue
		}
		explained[key] = true
		candidates := rt.candidatesByKey[key]
		if entry := explainBestCandidates(item.Family, item.Prefix, candidates); entry != nil {
			entries = append(entries, *entry)
		}
	}

	rt.meta.Count = len(entries)
	data, err := json.Marshal(map[string]any{"best-path-reason": entries})
	if err != nil {
		rt.meta.Refusal = err
		return
	}
	rt.meta.JSON = string(data)
}

func explainBestCandidates(fam family.Family, prefix string, candidates []*Candidate) *reasonEntry {
	exp := SelectBestExplain(candidates)
	if exp == nil {
		return nil
	}
	entry := &reasonEntry{
		Family:     fam.String(),
		Prefix:     prefix,
		WinnerPeer: exp.Winner.PeerAddr,
		Candidates: make([]string, len(exp.Candidates)),
		Steps:      make([]reasonStep, len(exp.Steps)),
	}
	for i, candidate := range exp.Candidates {
		entry.Candidates[i] = candidate.PeerAddr
	}
	for i, step := range exp.Steps {
		entry.Steps[i] = reasonStep{
			Step:       step.Step.String(),
			Incumbent:  exp.Candidates[step.IncumbentIdx].PeerAddr,
			Challenger: exp.Candidates[step.ChallengerIdx].PeerAddr,
			Winner:     exp.Candidates[step.WinnerIdx].PeerAddr,
			Reason:     step.Reason,
		}
	}
	return entry
}
