// Design: docs/architecture/bgp/replay-cursor.md -- family-scoped and sequence-paged replay pages
// Overview: rib.go -- walkReplayRoutesLocked, the walk a sequence page is cut from
// Related: relay_chunk.go -- relayRouteJSONMax, the byte measure a page is bounded by
// Related: compact_replay.go -- replayOctets, which copies what a page keeps
// Related: ../../../../core/bgp/ribevents/replay.go -- the page contract and the caller replay loops

package adj_rib_in

import (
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
// held names routes and copies no bytes. Only the routes the page keeps are
// copied, after the walk and under the same hold of the lock, so a route that is
// evicted costs its page nothing. The walk still visits the first route of each
// source past fromIndex, and the routes of a source that sit below the page's
// boundary before the boundary is known.
//
// Undecided names a source whose routes the page leaves out for a change of its import
// policy that is not decided (walkReplayRoutesLocked).
func (r *AdjRIBInManager) buildReplayPage(targetPeer netip.Addr, fromIndex uint64, cut replayCut, budget int) ribevents.ReplayPage {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var held replayPageHeap
	// evicted records that held dropped a route past the budget. It is the
	// guard that lets a source's walk end: before it, held is not full and a
	// higher sequence may still belong to the page. It is also More, because
	// an evicted or unvisited route is still owed.
	evicted := false
	undecided := r.walkReplayRoutesLocked(targetPeer, fromIndex, cut, func(source string, route storedRoute, facts *routeFacts) bool {
		at := ribevents.ReplayTupleCursor{Sequence: facts.sequence}
		if evicted {
			if at.Compare(held.highest()) > 0 {
				return false
			}
		}
		held.push(&replayPageRoute{at: at, source: source, route: route, octets: r.replayRouteOctets(source, route, facts)})
		if held.trim(budget) {
			evicted = true
		}
		return true
	})
	page := ribevents.ReplayPage{NetworkInstance: r.networkInstance, Routes: []rpc.StoredRoute{}, Undecided: undecided}
	if len(held.routes) == 0 {
		return page
	}
	page.Routes = r.replayPageRoutesLocked(&held)
	page.LastIndex = held.routes[len(held.routes)-1].at.Sequence
	page.More = evicted
	return page
}

// buildFamilyReplayPage answers a family-scoped ReplayRoutesCommand request:
// eligible routes of fam across all other sources strictly after cursor and
// within cut, ordered by ascending (message ID, store sequence), bounded
// to budget bytes (one oversized route still advances).
//
// Unlike buildReplayPage, store sequence does not monotonically order MsgID:
// a route stored at a lower sequence can carry a higher MsgID and still be owed
// on a later page. The walk therefore reads every route from the first one (never
// from the previous sequence and with no per-source early stop), filters fam
// before budgeting, and fails closed if any eligible route of fam lacks a
// nonzero receive MsgID.
//
// Safe for concurrent use; holds r.mu.RLock for the walk.
func (r *AdjRIBInManager) buildFamilyReplayPage(targetPeer netip.Addr, cursor ribevents.ReplayTupleCursor, cut replayCut, fam family.Family, budget int) (ribevents.ReplayPage, error) {
	page := ribevents.ReplayPage{
		NetworkInstance: r.networkInstance,
		Routes:          []rpc.StoredRoute{},
		Family:          fam.String(),
	}
	// FlowSpec snapshots come only from the mandatory selecting RIB.
	if ribevents.IsFlowSpec(fam) {
		return page, nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var held replayPageHeap
	evicted := false
	var walkErr error
	for sourcePeer, table := range r.store.tables {
		if sourcePeer.address == targetPeer {
			continue // Don't replay a peer's own routes back to it.
		}
		source := sourcePeer.address.String()
		table.walkAfter(0, func(route storedRoute) bool {
			if route.header().family() != fam {
				return true
			}
			facts := route.facts()
			owed, undecided := r.replayStandingLocked(&facts)
			if !owed {
				return true
			}
			if facts.messageID == 0 {
				walkErr = fmt.Errorf("request bgp adj-rib-in replay routes: eligible %s route from source %s has no receive message ID", page.Family, source)
				return false
			}
			if cut.excludes(facts.messageID) {
				return true
			}
			at := ribevents.ReplayTupleCursor{MsgID: facts.messageID, Sequence: facts.sequence}
			if at.Compare(cursor) <= 0 {
				return true
			}
			if undecided {
				page.Undecided = source // As in buildReplayPage.
				return true
			}
			if evicted {
				if at.Compare(held.highest()) > 0 {
					return true
				}
			}
			held.push(&replayPageRoute{at: at, source: source, route: route, octets: r.replayRouteOctets(source, route, &facts)})
			if held.trim(budget) {
				evicted = true
			}
			return true
		})
		if walkErr != nil {
			return ribevents.ReplayPage{}, walkErr
		}
	}
	if len(held.routes) == 0 {
		return page, nil
	}
	page.Routes = r.replayPageRoutesLocked(&held)
	page.LastCursor = held.routes[len(held.routes)-1].at.Format()
	page.More = evicted
	return page, nil
}

// replayRouteOctets is what a route adds to a serialized page. Attributes that
// cannot be read add nothing: the page then carries the route with no bytes, and
// storedRouteWire reports it.
func (r *AdjRIBInManager) replayRouteOctets(source string, route storedRoute, facts *routeFacts) int {
	measured := rpc.StoredRoute{SourcePeer: source, SourceNetworkInstance: r.networkInstance, Family: facts.family.String()}
	attributes, nextHop, err := route.octets()
	if err == nil {
		var small [64]byte
		measured.Attr, measured.NextHop, measured.NLRI = attributes, nextHop, route.appendNLRI(small[:0])
	}
	return relayRouteJSONMax(&measured)
}

// replayPageRoutesLocked sorts the held routes into the page's order and copies
// them out of the store. Caller MUST have held mu since the walk that filled held.
func (r *AdjRIBInManager) replayPageRoutesLocked(held *replayPageHeap) []rpc.StoredRoute {
	slices.SortFunc(held.routes, func(a, b replayPageRoute) int { return a.at.Compare(b.at) })
	routes := make([]rpc.StoredRoute, len(held.routes))
	var octets replayOctets
	for i := range held.routes {
		facts := held.routes[i].route.facts()
		routes[i] = r.replayStoredRoute(held.routes[i].source, held.routes[i].route, &facts, &octets)
	}
	return routes
}

// replayPageRoute is one route of a page with the place that orders it: its
// store sequence, after its message ID in a family-scoped page. The cursor of the
// next page is made from the last one.
type replayPageRoute struct {
	at     ribevents.ReplayTupleCursor
	source string
	route  storedRoute
	octets int // relayRouteJSONMax of the route it becomes
}

// replayPageHeap is a max-heap on place of the routes one page holds, with their
// serialized size summed in octets. It reads the store, so it is good for the
// hold of the lock it was filled under. Not safe for concurrent use; a page owns
// one for one walk.
type replayPageHeap struct {
	routes []replayPageRoute
	octets int
}

// highest is the place of the route the page would evict next. Caller MUST hold
// at least one route.
func (h *replayPageHeap) highest() ribevents.ReplayTupleCursor {
	return h.routes[0].at
}

// trim evicts the highest routes until the rest fits budget, and reports whether
// it evicted any. A lone route larger than the budget stays: the page carries it
// alone, so the caller still advances past it. The loop is bounded by the held
// count.
func (h *replayPageHeap) trim(budget int) bool {
	evicted := false
	for h.octets > budget && len(h.routes) > 1 {
		h.popMax()
		evicted = true
	}
	return evicted
}

// push adds item. The sift-up loop is bounded by the heap's depth, log2 of the
// held count.
func (h *replayPageHeap) push(item *replayPageRoute) {
	h.routes = append(h.routes, *item)
	h.octets += item.octets
	i := len(h.routes) - 1
	for i > 0 {
		parent := (i - 1) / 2
		if h.routes[parent].at.Compare(h.routes[i].at) > 0 {
			return
		}
		h.routes[parent], h.routes[i] = h.routes[i], h.routes[parent]
		i = parent
	}
}

// popMax removes the route with the highest place. Caller MUST hold at
// least one route. The sift-down loop is bounded by the heap's depth.
func (h *replayPageHeap) popMax() {
	last := len(h.routes) - 1
	h.octets -= h.routes[0].octets
	h.routes[0] = h.routes[last]
	h.routes = h.routes[:last]
	i := 0
	for {
		largest := i
		if left := 2*i + 1; left < last {
			if h.routes[left].at.Compare(h.routes[largest].at) > 0 {
				largest = left
			}
		}
		if right := 2*i + 2; right < last {
			if h.routes[right].at.Compare(h.routes[largest].at) > 0 {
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
