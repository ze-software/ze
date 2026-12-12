// Design: docs/architecture/plugin/rib-storage-design.md — best-path pipeline for show bgp rib | best,
//
//	and the retained read that lets its walk write with no lock held
//
// Overview: rib.go — RIB plugin core types and event handlers
// Related: rib_pipeline.go — iterator pipeline for show commands (scope, filters, terminals)
// Related: rib_commands.go — command handling and JSON responses
// Related: bestpath.go — best-path selection (gatherCandidatesLocked, SelectBest)
package rib

import (
	"encoding/json"
	"iter"
	"net/netip"
	"sort"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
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
// RouteItem that carried a live pool handle from construction to the row that
// writes it would be reading attributes nothing kept alive, since a route
// removed in between releases its handles under the storage lock alone
// (PeerRIB.LookupRetained).
type bestEntry struct {
	item    RouteItem
	peerRIB *storage.PeerRIB // the winning peer's RIB, nil when it has gone
	nlri    []byte           // the key of the winning route inside that RIB
}

// bestSource iterates over best-path results (one winner per prefix).
// Gathers unique (family, nlri) keys across matching peers, selects best per prefix,
// and yields the winning RouteItem with pool entry from the best peer.
//
// Construction reads the peer-keyed maps, so the caller MUST hold at least
// RLock on RIBManager for newBestSource. The DRAIN needs no such lock: Next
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
	entries []bestEntry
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
func bestRouteKey(familyS, prefixS string) string {
	var tb textbuf.Buffer
	return tb.Str(familyS).Byte('|').Str(prefixS).String()
}

// newBestSource builds the per-prefix best-path item list. When
// stashCandidates is non-nil, the full candidate slice for every yielded
// item is written into it keyed by bestRouteKey(family, prefix). This lets
// the "reason" terminal re-run the decision process with narration without
// re-querying gatherCandidatesLocked under a second lock acquisition.
func newBestSource(r *RIBManager, selectorStr string, stashCandidates map[string][]*Candidate) *bestSource {
	sel := selector.ParseDefault(selectorStr)
	// Collect all unique (family, nlriKey) across matching peers.
	type routeKey struct {
		fam     family.Family
		nlriKey string
		addPath bool // nlriKey leads with a path identifier
		familyS string
		prefixS string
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

	// Caller bestPipeline holds r.peerMu.RLock across this function; the
	// bgpPeers / ribInPool iterations below are protected by that outer lock.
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
			// lands on one key, so the route answers with one best (RFC 8277
			// Section 3.1, RFC 7911 Section 2).
			key := electionKey{fam: fam}
			if storage.IsCIDRFamily(fam) {
				_, pfx, ok := parsePrevKey(fam, nlriBytes, addPath[fam])
				if !ok {
					return true
				}
				key.pfx = pfx.Masked()
			}
			if !storage.IsCIDRFamily(fam) {
				var scratch [nlrisplit.PrefixKeyScratchSize]byte
				identity, ok := routeIdentity(fam, nlriBytes, addPath[fam], false, scratch[:])
				if !ok {
					return true
				}
				key.route = string(identity)
			}
			if _, ok := seen[key]; !ok {
				seen[key] = routeKey{fam: fam, nlriKey: string(nlriBytes), addPath: addPath[fam], familyS: fStr, prefixS: pStr}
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
	for _, protoPeers := range r.ribInPool {
		for peer, peerRIB := range protoPeers {
			if !sel.MatchesPeerKey(peer) {
				continue
			}
			collect(peerRIB)
		}
	}

	// Snapshot the multipath config once per call. The atomic fields are
	// written only at Stage 2 and at a reload apply, so a single
	// load is race-free and cheap.
	multipathMax := r.maximumPaths.Load()
	relaxASPath := r.relaxASPath.Load()

	// For each unique prefix, gather candidates and select best (plus any
	// multipath siblings when bgp/multipath/maximum-paths > 1).
	var entries []bestEntry
	for _, rk := range seen {
		// bestPipeline holds r.peerMu.RLock across this call; use the
		// Locked variant to avoid a recursive RLock that would deadlock
		// against a pending writer (Go sync.RWMutex docs). Inspection
		// enforces forwarding resolvability without recording side effects.
		candidates := r.gatherCandidatesForLocked(rk.fam, []byte(rk.nlriKey), rk.addPath, candidateAdmissionInspect)
		best, siblings := SelectMultipath(candidates, multipathMax, relaxASPath)
		// Selection's AS_PATH identity comparisons are the last pooled read.
		// Items and the reason stash keep extracted values only; Next obtains
		// its own retained entry when a row is actually pulled.
		releaseCandidates(candidates)
		if best == nil {
			continue
		}
		// The winner's own key: the prefix may have been first seen under
		// another path or another peer's framing, and the row names the path
		// that won. Cold path (one per prefix of a show), so the key is owned.
		winnerNLRI := []byte(rk.nlriKey)
		if storage.IsCIDRFamily(rk.fam) {
			if _, pfx, ok := parsePrevKey(rk.fam, winnerNLRI, rk.addPath); ok {
				winnerNLRI = candidateNLRI(best, pfx, make([]byte, cidrKeyOctetsMax))
				rk.prefixS = formatNLRIAsPrefix(rk.fam, winnerNLRI, best.AddPath)
			}
		} else {
			winnerNLRI = framedRouteNLRI(nil, best.Route, best.PathID, best.AddPath)
			rk.prefixS = formatNLRIAsPrefix(rk.fam, winnerNLRI, best.AddPath)
		}

		item := RouteItem{
			Peer:      best.PeerAddr,
			Family:    rk.fam,
			Prefix:    rk.prefixS,
			Direction: rpc.DirectionReceived,
		}

		// Record where the winning peer's pool entry is, rather than the entry
		// itself. Next resolves and retains it when the item is pulled, so the
		// attributes a row is built from are read under a reference and never
		// from a handle this construction happened to see.
		// Caller bestPipeline holds r.peerMu.RLock; this bgpPeers read is
		// protected by that outer lock.
		peerRIB := r.bgpPeers[best.storeOwner]
		if best.origin == candidateOriginManual {
			peerRIB = r.ribInPool[bgpProtocolID][best.PeerAddr]
		}

		// Populate MultipathPeers with sibling peer addresses so the output
		// terminal can render the full ECMP set. nil when multipath is off.
		if len(siblings) > 0 {
			peers := make([]string, len(siblings))
			for i, s := range siblings {
				peers[i] = s.PeerAddr
			}
			item.MultipathPeers = peers
		}

		// Stash candidates for the reason terminal if requested. The map is
		// keyed by the same (familyS, prefixS) pair that the terminal can
		// reconstruct from RouteItem at drain time.
		if stashCandidates != nil {
			stashCandidates[bestRouteKey(rk.familyS, rk.prefixS)] = candidates
		}

		entries = append(entries, bestEntry{item: item, peerRIB: peerRIB, nlri: winnerNLRI})
	}

	// Sort by family then prefix for stable output.
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].item.Family != entries[j].item.Family {
			return family.FamilyLess(entries[i].item.Family, entries[j].item.Family)
		}
		return entries[i].item.Prefix < entries[j].item.Prefix
	})

	return &bestSource{entries: entries}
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
// A best row carries no `age`, in the walk and in a terminal's answer alike.
// The RIB records when the winning route's attributes last changed and never
// when that route became the best one, and a reader of a best row would take one
// number for the second. So Next takes no reading of the route clock, and
// writeRouteAge then writes nothing for the item.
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
			// The guard that keeps `age` off a best row: with no reading the
			// row has no age to write (RouteTime.AgeAt).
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

// bestPathEnvelopeKey is the envelope the best-path rows are answered under. It
// is the key the whole-document form carried, so a walk that ends inside the
// buffering window collapses to the object this command has always produced
// (CollapseRecords, pkg/plugin/rpc/collapse.go).
const bestPathEnvelopeKey = "best-path"

// bestPipeline builds and executes a pipeline from best-path source, with the
// filter and terminal stages the engine declared for the line
// (parseBestPipelineOperations). Called by handleCommand for "show bgp rib | best".
//
// With no terminal stage the answer is the WALK: the rows are handed over one at
// a time, so a table of a million best paths reaches the operator without the
// daemon holding it as one document, and no socket write happens while peerMu is
// held (bestPathRows).
//
// A terminal stage folds the walk into one number or one document here, so those
// answers are built before the answer opens and the read lock spans the drain.
// Either way the pool entry each row reads is retained by bestSource.Next and
// given back by source.release, which the deferred call below owes on every way
// out.
func (r *RIBManager) bestPipeline(selector string, operations []sdk.PipeOperation) any {
	pipeSelector, stages, errMsg := parseBestPipelineOperations(operations)
	if errMsg != "" {
		return refusePipeline(errMsg, "show bgp rib | best | count")
	}
	if pipeSelector != "" {
		selector = pipeSelector
	}

	if !hasTerminal(stages) {
		return sdk.Records{Key: bestPathEnvelopeKey, Rows: r.bestPathRows(selector, stages)}
	}

	var candidatesByKey map[string][]*Candidate
	if hasReasonTerminal(stages) {
		candidatesByKey = make(map[string][]*Candidate)
	}

	// A terminal builds its whole answer here, so the read lock spans the drain
	// as it always has: nothing is written to a transport under it.
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	source := newBestSource(r, selector, candidatesByKey)
	defer source.release()

	current, releaseStages := applyBestStages(source, stages)
	defer releaseStages()

	// Reason terminal: drive a specialized drain that consults the stash.
	if hasReasonTerminal(stages) {
		rt := newBestReasonTerminal(current, candidatesByKey)
		return json.RawMessage(rt.Meta().JSON)
	}

	// Execute terminal — drain it and return metadata
	meta := current.Meta()
	if meta.Refusal != nil {
		return pipelineRefusal{reason: meta.Refusal}
	}
	if meta.JSON != "" {
		return json.RawMessage(meta.JSON)
	}

	// count terminal
	return map[string]any{jsonKeyCount: meta.Count}
}

// bestPathRows is the walk `show bgp rib | best` answers with when no terminal
// folds it into something else.
//
// WHERE THE LOCK BOUNDARY IS. peerMu is taken to read the peer-keyed maps the
// item list is built from and given back before the first row is handed over.
// The answer writer appends each row and writes its line INSIDE the yield below
// (WriteRecordAnswer, pkg/plugin/rpc/answer_write.go), so a lock held across
// that yield would be a lock held across a socket write. This function holds
// none: peerMu is given back on the line after it is taken, and the storage lock
// is taken and given back inside bestSource.Next.
//
// WHAT CROSSES THE BOUNDARY. Bytes, and nothing else. Each row is encoded into a
// buffer this walk owns and the writer copies it into the line it is building,
// so no pool handle, no RIB pointer and no map reference outlives the row. The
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
		r.peerMu.RLock()
		source := newBestSource(r, selectorStr, nil)
		r.peerMu.RUnlock()

		defer source.release()

		current, releaseStages := applyBestStages(source, stages)
		defer releaseStages()

		row := newBestRowWriter()
		for {
			item, ok := current.Next()
			if !ok {
				return
			}
			if !yield(row.record(item)) {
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
// into a ring and emits from it afterwards. Without this, every row `show bgp
// rib best last N` produces but the final one is encoded from handles the RIB
// may already have released, and in a release build a released slot is
// re-interned with other bytes (PeerRIB.LookupRetained).
//
// The caller MUST call the returned release on every way out, beside
// bestSource.release. It is bounded by N, which is what makes the ring's
// references affordable where retaining the whole walk would not be.
// The stage run owns the references buffered by each last filter.
func applyBestStages(source *bestSource, stages []pipelineStage) (pipelineIterator, func()) {
	var current pipelineIterator = source
	var inspection inspectionRun
	for _, stage := range stages {
		if stage.kind == bestTerminalReason {
			continue
		}
		current = inspection.apply(stage, current)
	}
	return current, inspection.release
}

// bestTerminalReason is the keyword that activates the cmd-9 "reason"
// terminal. It lives local to rib_pipeline_best.go because "reason" only
// makes sense in the best-path pipeline -- the generic scoped pipeline
// does not compute per-prefix candidates.
const bestTerminalReason = "reason"

// hasReasonTerminal reports whether any stage is the reason terminal.
func hasReasonTerminal(stages []pipelineStage) bool {
	for _, s := range stages {
		if s.terminal && s.kind == bestTerminalReason {
			return true
		}
	}
	return false
}

// parseBestPipelineOperations reads the operations the engine declared for
// `show bgp rib | best` (no scope: keyed `| limit` filters, reducers, and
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
		if keyword != filterLimit && keyword != filterCIDROnly && !filterKeywords[keyword] {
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
				return "", nil, "limit protocol is not available with | best; use show bgp rib | limit protocol <proto>"
			case filterCommunityList, filterASPathList:
				var tb textbuf.Buffer
				return "", nil, tb.Str("limit ").Str(key).Str(" is not available with | best; use show bgp rib | limit ").
					Str(key).Str(" <name>").String()
			case rowKeyFamily, rowKeyPrefix, filterPath, filterRegexp, filterCommunity:
				stage, stageErr := buildValueFilterStage(key, value)
				if stageErr != "" {
					return "", nil, stageErr
				}
				stage.row = bestRowJSON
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
		stage.row = bestRowJSON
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
	for {
		item, ok := rt.upstream.Next()
		if !ok {
			break
		}
		candidates := rt.candidatesByKey[bestRouteKey(item.Family.String(), item.Prefix)]
		if entry := explainBestCandidates(item.Family, item.Prefix, candidates); entry != nil {
			entries = append(entries, *entry)
		}
	}

	rt.meta.Count = len(entries)
	data, _ := json.Marshal(map[string]any{"best-path-reason": entries})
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

// --- Best-path row ---

// bestResult is one row of the best-path answer. The field ORDER is the order
// the bytes carry, so moving a field here moves it in every answer this command
// produces, on the wire and in the document a bounded walk collapses to.
type bestResult struct {
	Family         string   `json:"family"`
	Prefix         string   `json:"prefix"`
	BestPeer       string   `json:"best-peer"`
	MultipathPeers []string `json:"multipath-peers,omitempty"` // cmd-3: ECMP siblings (primary excluded)
	// Stale and StaleLevel are the best path's graceful-restart marks: route
	// metadata, so they sit on the row beside the prefix and never inside
	// Attrs, as on a `show bgp rib` row (writeStaleFact). Both are omitted
	// for a fresh route.
	Stale      bool           `json:"stale,omitempty"`
	StaleLevel uint8          `json:"stale-level,omitempty"`
	Attrs      map[string]any `json:"attributes,omitempty"`
}

// bestRowCapacity is the room one encoded best-path row is given before the
// buffer has to grow. A row carries two addresses, a prefix and the handful of
// attributes enrichRouteMapFromEntry renders, so 512 bytes holds a common one
// and the buffer keeps whatever width the widest row of the walk grew it to.
const bestRowCapacity = 512

// bestRowWriter builds one best-path row at a time and hands its bytes to the
// answer writer.
//
// ONE writer serves a whole walk. The writer appends a row into its own buffer
// before the yield that carried it returns and keeps no reference to it
// (rpc.Row), so this buffer is refilled in place for every row and a walk of a
// million rows allocates no row.
type bestRowWriter struct {
	buf     []byte
	result  bestResult
	encoder *json.Encoder
}

func newBestRowWriter() *bestRowWriter {
	w := &bestRowWriter{buf: make([]byte, 0, bestRowCapacity)}
	w.encoder = json.NewEncoder(w)
	return w
}

// Write is how the row's encoder reaches the buffer the row is read from. It
// satisfies io.Writer for that one use and is not part of the row contract.
func (w *bestRowWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	return len(p), nil
}

// AppendTo appends the row built by the last record call. It is rpc.Row, the
// contract the answer writer takes every row through.
func (w *bestRowWriter) AppendTo(buf []byte) []byte {
	return append(buf, w.buf...)
}

// record builds the row for item and reports it as the record the walk yields.
//
// The value is encoded through one json.Encoder rather than marshaled into a
// slice of its own, so the row's bytes land in the buffer this writer owns.
// Encoder and Marshal write the same bytes for the same value, which is what
// keeps a streamed row and the document a bounded walk collapses to identical.
//
// A value that cannot be encoded is reported as a REJECTED row rather than
// ending the answer, for the reason a row too wide for one line is: refusing one
// row must not cost the operator the rows around it. The cause goes to the log,
// because a fault payload reaches an operator.
func (w *bestRowWriter) record(item RouteItem) rpc.RowRecord {
	w.result = bestResultFor(item)
	w.buf = w.buf[:0]
	if err := w.encoder.Encode(&w.result); err != nil {
		var issues *issuequeue.Queue
		if mgr := activeManager.Load(); mgr != nil {
			issues = mgr.issues
		}
		msg := textbuf.New().Str("bgp-rib: best-path row could not be encoded for ").
			Str(item.Family.String()).Byte(' ').Str(item.Prefix).Str(": ").Err(err).String()
		reportErr := raiseTransientIssue(issues, diagnostic.CodeDoctorInternalDefect, item.Prefix, msg, fixShowErrors)
		logger().Warn("best-path row could not be encoded",
			"code", diagnostic.CodeDoctorInternalDefect,
			"family", item.Family.String(), "prefix", item.Prefix, "error", err, issuequeue.Outcome(reportErr))
		var tb textbuf.Buffer
		tb.Str(`{"message":"best-path row could not be encoded","family":`).
			Quoted(item.Family.String()).
			Str(`,"prefix":`).
			Quoted(item.Prefix).
			Byte('}')
		return rpc.RowRecord{Fault: rpc.RawRow(tb.String())}
	}
	// Encode ends the value with a newline; a record line is the value alone.
	w.buf = w.buf[:len(w.buf)-1]
	return rpc.RowRecord{Item: w}
}

// bestResultFor is the value one best-path item renders to. It reads the item's
// pool entry, so it MUST run while that entry is retained (bestSource.Next).
// It writes no age: a best row carries none on any answer
// (bestSource.Next says why).
func bestResultFor(item RouteItem) bestResult {
	br := bestResult{
		Family:         item.Family.String(),
		Prefix:         item.Prefix,
		BestPeer:       item.Peer,
		MultipathPeers: item.MultipathPeers,
	}
	if !item.HasInEntry {
		return br
	}
	if item.InEntry.StaleLevel > storage.StaleLevelFresh {
		br.Stale = true
		br.StaleLevel = item.InEntry.StaleLevel
	}
	attrs := make(map[string]any)
	enrichRouteMapFromEntry(attrs, item.InEntry)
	if len(attrs) > 0 {
		br.Attrs = attrs
	}
	return br
}

// bestRowJSON is the rowEncoder of `show bgp rib | best`: the bytes
// bestRowWriter.record writes for the item, without its line end. The match
// stage searches them, so `| match` keeps a best path by what its row shows.
func bestRowJSON(item RouteItem) ([]byte, error) {
	result := bestResultFor(item)
	return json.Marshal(&result)
}
