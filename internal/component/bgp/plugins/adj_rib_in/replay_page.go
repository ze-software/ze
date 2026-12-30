// Design: docs/architecture/bgp/replay-cursor.md -- family-scoped and sequence-paged replay pages
// Overview: rib.go -- walkReplayRoutes, the walk a sequence page is cut from
// Related: relay_chunk.go -- relayRouteJSONMax, the byte measure a page is bounded by
// Related: ../../../../core/bgp/ribevents/replay.go -- the page contract and the caller replay loops

package adj_rib_in

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// replayRoutesCommand handles ribevents.ReplayRoutesCommand in three forms:
//   - legacy sequence pages: "<target> <from-index> [<max-msg-id>]"
//   - source-progress projection: "<target> 0 source-progress <json>"
//   - family-scoped tuple pages: "<target> 0|<msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>"
//
// The replay owner relays each route page itself, because the target's
// `send [ update ]` grant is the owner's and the operator gives this store none.
// replayCommand's relay goes out under this store's name, so the engine judges
// this store's grant and refuses it toward a peer that attached only the owner.
func (r *AdjRIBInManager) replayRoutesCommand(args []string) (string, any, error) {
	if len(args) < 2 {
		return statusError, "", errAdjRibInReplayRoutesArgs
	}
	targetPeer, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("request bgp adj-rib-in replay routes: invalid target peer address %q: %w (expected an IP address)", args[0], err)
	}
	// Dispatch source-progress before parsing the optional family suffix so the
	// projection remains independent and rejects any combined family arguments.
	if len(args) >= 3 {
		if args[2] == ribevents.ReplaySourceProgressArgument {
			if len(args) != 4 {
				return statusError, "", errors.New("request bgp adj-rib-in replay routes: source-progress requires exact form <target> 0 source-progress <json>")
			}
			fromIndex, parseErr := strconv.ParseUint(args[1], 10, 64)
			if parseErr != nil {
				return statusError, "", fmt.Errorf("request bgp adj-rib-in replay routes: invalid from-index %q: %w (expected a non-negative integer)", args[1], parseErr)
			}
			return r.replaySourceProgressCommand(fromIndex, args[3])
		}
	}

	switch len(args) {
	case 2:
		return r.replaySequencePage(targetPeer, args[1], "")
	case 3:
		if args[2] == ribevents.ReplayFamilyArgument {
			return statusError, "", errors.New("request bgp adj-rib-in replay routes: family requires <afi/safi>")
		}
		return r.replaySequencePage(targetPeer, args[1], args[2])
	case 4:
		if args[2] != ribevents.ReplayFamilyArgument {
			if args[3] == ribevents.ReplayFamilyArgument {
				return statusError, "", errors.New("request bgp adj-rib-in replay routes: family requires <afi/safi>")
			}
			return statusError, "", errAdjRibInReplayRoutesArgs
		}
		return r.replayFamilyPage(targetPeer, args[1], "", args[3])
	case 5:
		if args[3] != ribevents.ReplayFamilyArgument {
			return statusError, "", errAdjRibInReplayRoutesArgs
		}
		return r.replayFamilyPage(targetPeer, args[1], args[2], args[4])
	default:
		return statusError, "", errAdjRibInReplayRoutesArgs
	}
}

func (r *AdjRIBInManager) replaySequencePage(targetPeer netip.Addr, fromArg, cutArg string) (string, any, error) {
	fromIndex, err := strconv.ParseUint(fromArg, 10, 64)
	if err != nil {
		return statusError, "", fmt.Errorf("request bgp adj-rib-in replay routes: invalid from-index %q: %w (expected a non-negative integer)", fromArg, err)
	}
	cut := unboundedReplay()
	if cutArg != "" {
		maxMsgID, parseErr := strconv.ParseUint(cutArg, 10, 64)
		if parseErr != nil {
			return statusError, "", fmt.Errorf("request bgp adj-rib-in replay routes: invalid max-msg-id %q: %w (expected a non-negative integer)", cutArg, parseErr)
		}
		cut = replayUpTo(maxMsgID)
	}

	page, err := r.pageAtPosition(func() (ribevents.ReplayPage, error) {
		return r.buildReplayPage(targetPeer, fromIndex, cut, ribevents.ReplayPageBudget), nil
	})
	if err != nil {
		return statusError, "", err
	}
	return statusDone, page, nil
}

// pageAtPosition builds a page and stamps it with the ingest position. The position
// is read BEFORE the walk: the UPDATE it names is stored by then, because
// noteIngested runs after the store. Read after the walk, it could name an UPDATE
// that was stored in between and is not in the page. The replay owner would take its
// cut as covered, stop there and lose that route.
//
// The position is omitted rather than zeroed when untracked: 0 is the real "nothing
// ingested yet" (replay_cut.go). bgp-rs (replayProgress.coversCut) and bgp-rr
// (ribevents.ReplayCut.CoveredBy) read on until it reaches their cut, and wait for
// nothing when it is absent.
func (r *AdjRIBInManager) pageAtPosition(build func() (ribevents.ReplayPage, error)) (ribevents.ReplayPage, error) {
	pos, tracked := r.ingestPosition()
	page, err := build()
	if err != nil {
		return ribevents.ReplayPage{}, err
	}
	if tracked {
		page.IngestedMsgID = &pos
	}
	return page, nil
}

func (r *AdjRIBInManager) replayFamilyPage(targetPeer netip.Addr, cursorArg, cutArg, familyArg string) (string, any, error) {
	cursor, err := ribevents.ParseReplayTupleCursor(cursorArg)
	if err != nil {
		return statusError, "", fmt.Errorf("request bgp adj-rib-in replay routes: %w", err)
	}
	cut := unboundedReplay()
	if cutArg != "" {
		maxMsgID, parseErr := strconv.ParseUint(cutArg, 10, 64)
		if parseErr != nil {
			return statusError, "", fmt.Errorf("request bgp adj-rib-in replay routes: invalid max-msg-id %q: %w (expected a non-negative integer)", cutArg, parseErr)
		}
		cut = replayUpTo(maxMsgID)
	}
	fam, ok := family.LookupFamily(familyArg)
	if !ok {
		return statusError, "", fmt.Errorf("request bgp adj-rib-in replay routes: unknown family %q", familyArg)
	}

	page, err := r.pageAtPosition(func() (ribevents.ReplayPage, error) {
		return r.buildFamilyReplayPage(targetPeer, cursor, cut, fam, ribevents.ReplayPageBudget)
	})
	if err != nil {
		return statusError, "", err
	}
	return statusDone, page, nil
}

// replaySeqRoute is one replayed route with the store sequence it sits at,
// which orders a page and is the cursor the next page resumes from.
type replaySeqRoute struct {
	seq   uint64
	route rpc.StoredRoute
}

// buildReplayPage answers ribevents.ReplayRoutesCommand: the routes
// selfReplayRoutes would replay, in ascending sequence, cut to the first
// budget bytes of serialized routes. More says the walk left routes out; the
// caller resumes from LastIndex, which the next walk skips strictly (fromIndex
// is a resume cursor, see selfReplayRoutes), so no route is sent twice. A page
// always carries at least one route when the store holds one past fromIndex,
// so a paging caller always advances.
//
// The sequence counter is shared by every source, so one source's routes
// interleave with another's and the page is cut from their merge. One bound
// holds across every source: held keeps the lowest sequences seen so far that
// fit the budget together, and evicts its highest whenever a route pushes it
// over. Once it has evicted, a route above its highest sequence cannot belong
// to the page, and neither can any later route of that source, so the source's
// walk ends there. The highest held sequence only falls after the first
// eviction, so every route left out sits above the final LastIndex, and the
// page holds every eligible route at or below it: no route is skipped.
//
// A page therefore keeps at most budget bytes of routes in hand, plus the one
// it is about to evict, and sorts only those. The walk still visits the first
// route of each source past fromIndex, and the routes of a source that sit
// below the page's boundary before the boundary is known.
//
// Undecided names a source whose routes the page leaves out for a change of its import
// policy that is not decided (walkReplayRoutes).
func (r *AdjRIBInManager) buildReplayPage(targetPeer netip.Addr, fromIndex uint64, cut replayCut, budget int) ribevents.ReplayPage {
	var held replayPageHeap
	// evicted records that held dropped a route past the budget. It is the
	// guard that lets a source's walk end: before it, held is not full and a
	// higher sequence may still belong to the page. It is also More, because
	// an evicted or unvisited route is still owed.
	evicted := false
	undecided := r.walkReplayRoutes(targetPeer, fromIndex, cut, func(seq uint64, from string, rt *RawRoute) bool {
		if evicted && seq > held.seqMax() {
			return false
		}
		held.push(replaySeqRoute{seq: seq, route: r.replayStoredRoute(from, rt)})
		// A lone route larger than the budget stays: the page carries it
		// alone, so the caller still advances past it.
		for held.octets > budget && len(held.routes) > 1 {
			held.popMax()
			evicted = true
		}
		return true
	})
	page := ribevents.ReplayPage{NetworkInstance: r.networkInstance, Routes: []rpc.StoredRoute{}, Undecided: undecided}
	if len(held.routes) == 0 {
		return page
	}
	slices.SortFunc(held.routes, func(a, b replaySeqRoute) int { return cmp.Compare(a.seq, b.seq) })
	page.Routes = make([]rpc.StoredRoute, len(held.routes))
	for i := range held.routes {
		page.Routes[i] = held.routes[i].route
	}
	page.LastIndex = held.routes[len(held.routes)-1].seq
	page.More = evicted
	return page
}

// replayPageHeap is a max-heap on sequence of the routes one page holds, with
// their serialized size (relayRouteJSONMax) summed in octets. Not safe for
// concurrent use; buildReplayPage owns one for one walk.
type replayPageHeap struct {
	routes []replaySeqRoute
	octets int
}

// seqMax is the highest held sequence. Caller MUST hold at least one route.
func (h *replayPageHeap) seqMax() uint64 {
	return h.routes[0].seq
}

// push adds item. The sift-up loop is bounded by the heap's depth, log2 of the
// held count.
func (h *replayPageHeap) push(item replaySeqRoute) {
	h.routes = append(h.routes, item)
	i := len(h.routes) - 1
	h.octets += relayRouteJSONMax(&h.routes[i].route)
	for i > 0 {
		parent := (i - 1) / 2
		if h.routes[parent].seq > h.routes[i].seq {
			return
		}
		h.routes[parent], h.routes[i] = h.routes[i], h.routes[parent]
		i = parent
	}
}

// popMax removes the route with the highest sequence. Caller MUST hold at
// least one route. The sift-down loop is bounded by the heap's depth.
func (h *replayPageHeap) popMax() {
	last := len(h.routes) - 1
	h.octets -= relayRouteJSONMax(&h.routes[0].route)
	h.routes[0] = h.routes[last]
	h.routes[last] = replaySeqRoute{} // Drop the strings the slot still references.
	h.routes = h.routes[:last]
	i := 0
	for {
		largest := i
		if left := 2*i + 1; left < last {
			if h.routes[left].seq > h.routes[largest].seq {
				largest = left
			}
		}
		if right := 2*i + 2; right < last {
			if h.routes[right].seq > h.routes[largest].seq {
				largest = right
			}
		}
		if largest == i {
			return
		}
		h.routes[largest], h.routes[i] = h.routes[i], h.routes[largest]
		i = largest
	}
}

// replayTupleRoute is one family-scoped replayed route paired with its
// (MsgID, store sequence) ordering tuple.
type replayTupleRoute struct {
	tuple ribevents.ReplayTupleCursor
	route rpc.StoredRoute
}

// buildFamilyReplayPage answers a family-scoped ReplayRoutesCommand request:
// eligible routes of fam across all other sources strictly after cursor and
// within cut, ordered by ascending (RawRoute.MsgID, store sequence), bounded
// to budget bytes (one oversized route still advances).
//
// Unlike buildReplayPage, store sequence does not monotonically order MsgID:
// a route stored at a lower sequence can carry a higher MsgID and still be owed
// on a later page. The walk therefore scans all live entries via Range (never
// Since(previousSequence) and with no per-source early stop), filters fam
// before budgeting, and fails closed if any eligible route of fam lacks a
// nonzero receive MsgID.
//
// Safe for concurrent use; holds r.mu.RLock for the walk.
func (r *AdjRIBInManager) buildFamilyReplayPage(targetPeer netip.Addr, cursor ribevents.ReplayTupleCursor, cut replayCut, fam family.Family, budget int) (ribevents.ReplayPage, error) {
	famName := fam.String()
	var held replayTupleHeap
	evicted := false
	undecided := "" // As in buildReplayPage.
	var walkErr error

	r.mu.RLock()
	for sourcePeer, routes := range r.ribIn {
		if sourcePeer.address == targetPeer {
			continue // Don't replay a peer's own routes back to it.
		}
		sourceStr := sourcePeer.address.String()
		routes.Range(func(_ compactRouteKey, seq uint64, rt *RawRoute) bool {
			if rt.Family != fam {
				return true
			}
			// FlowSpec snapshots come only from the mandatory selecting RIB.
			if ribevents.IsFlowSpec(rt.Family) {
				return true
			}
			if rt.Ineligible {
				return true
			}
			// RFC 7947 Section 2.1: "These UPDATE messages MAY be omitted from
			// the route server's Loc-RIB or Loc-RIBs, due to filters configured
			// for the purpose of implementing routing policy."
			if rt.ImportFiltered {
				return true
			}
			// RFC 8212 Section 3: an applied import denial excludes the route.
			denied := r.sourcePolicyDeniedLocked(rt.SourceOwner, rt.SourcePolicyEpoch)
			if denied && !r.sourcePolicyOpenLocked(rt.SourceOwner, rt.SourcePolicyEpoch) {
				return true
			}
			if rt.MsgID == 0 {
				walkErr = fmt.Errorf("request bgp adj-rib-in replay routes: eligible %s route from source %s has no receive message ID", famName, sourceStr)
				return false
			}
			if cut.excludes(rt.MsgID) {
				return true
			}
			tuple := ribevents.ReplayTupleCursor{MsgID: rt.MsgID, Sequence: seq}
			if tuple.Compare(cursor) <= 0 {
				return true
			}
			if denied {
				undecided = sourceStr
				return true
			}
			if evicted {
				if tuple.Compare(held.tupleMax()) > 0 {
					return true
				}
			}
			held.push(replayTupleRoute{tuple: tuple, route: r.replayStoredRoute(sourceStr, rt)})
			// A lone route larger than the budget stays: the page carries it
			// alone, so the caller still advances past it.
			for held.octets > budget && len(held.routes) > 1 {
				held.popMax()
				evicted = true
			}
			return true
		})
		if walkErr != nil {
			break
		}
	}
	r.mu.RUnlock()

	if walkErr != nil {
		return ribevents.ReplayPage{}, walkErr
	}

	page := ribevents.ReplayPage{
		NetworkInstance: r.networkInstance,
		Routes:          []rpc.StoredRoute{},
		Family:          famName,
		Undecided:       undecided,
	}
	if len(held.routes) == 0 {
		return page, nil
	}
	slices.SortFunc(held.routes, func(a, b replayTupleRoute) int {
		return a.tuple.Compare(b.tuple)
	})
	page.Routes = make([]rpc.StoredRoute, len(held.routes))
	for i := range held.routes {
		page.Routes[i] = held.routes[i].route
	}
	page.LastCursor = held.routes[len(held.routes)-1].tuple.Format()
	page.More = evicted
	return page, nil
}

// replayTupleHeap is a max-heap on (MsgID, Sequence) of the routes one
// family-scoped page holds, with their serialized size (relayRouteJSONMax)
// summed in octets. NOT safe for concurrent use; buildFamilyReplayPage owns one
// for one walk.
type replayTupleHeap struct {
	routes []replayTupleRoute
	octets int
}

// tupleMax is the highest held tuple. Caller MUST hold at least one route.
func (h *replayTupleHeap) tupleMax() ribevents.ReplayTupleCursor {
	return h.routes[0].tuple
}

// push adds item. The sift-up loop is bounded by the heap's depth, log2 of the
// held count.
func (h *replayTupleHeap) push(item replayTupleRoute) {
	h.routes = append(h.routes, item)
	i := len(h.routes) - 1
	h.octets += relayRouteJSONMax(&h.routes[i].route)
	for i > 0 {
		parent := (i - 1) / 2
		if h.routes[parent].tuple.Compare(h.routes[i].tuple) > 0 {
			return
		}
		h.routes[parent], h.routes[i] = h.routes[i], h.routes[parent]
		i = parent
	}
}

// popMax removes the route with the highest tuple. Caller MUST hold at least
// one route. The sift-down loop is bounded by the heap's depth.
func (h *replayTupleHeap) popMax() {
	last := len(h.routes) - 1
	h.octets -= relayRouteJSONMax(&h.routes[0].route)
	h.routes[0] = h.routes[last]
	h.routes[last] = replayTupleRoute{} // Drop the strings the slot still references.
	h.routes = h.routes[:last]
	i := 0
	for {
		largest := i
		if left := 2*i + 1; left < last {
			if h.routes[left].tuple.Compare(h.routes[largest].tuple) > 0 {
				largest = left
			}
		}
		if right := 2*i + 2; right < last {
			if h.routes[right].tuple.Compare(h.routes[largest].tuple) > 0 {
				largest = right
			}
		}
		if largest == i {
			return
		}
		h.routes[largest], h.routes[i] = h.routes[i], h.routes[largest]
		i = largest
	}
}
