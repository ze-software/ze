// Design: docs/architecture/api/commands.md — a pipe operation works on the answer of the command before it
// Overview: rib_pipeline.go — showPipeline, the unified show rib bgp pipeline
// Related: rib_commands.go — statusWithPrefixCounts, ribSummary, bestPathStatus, the whole-table counts
// Related: rib_status_counts.go — ribStatusCounts, the per-peer count rows

package rib

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// statusView is the count view a `| status` or `| summary` line answers.
type statusView uint8

const (
	statusViewUnspecified statusView = iota
	// statusViewStatus is `| status`: totals, per-peer counts and GR state.
	statusViewStatus
	// statusViewSummary is `| summary`: the totals alone.
	statusViewSummary
	// statusViewBest is `| best | status` or `| best | summary`: the peers
	// holding an Adj-RIB-In and the routes they hold.
	statusViewBest
)

// line answers the view as the operator types it, for the fix of a refusal
// of the routes it counts (countSelectedRoutes).
func (v statusView) line() string {
	switch v {
	case statusViewStatus:
		return "show rib bgp | status"
	case statusViewSummary:
		return "show rib bgp | summary"
	case statusViewBest:
		return "show rib bgp | best | status"
	case statusViewUnspecified:
		panic("BUG: rib status view used before it was named")
	}
	panic("BUG: unknown rib status view")
}

// statusPipeline answers a `show rib bgp` line holding `| status` or
// `| summary`. Every operation works on the answer of the one before it
// (docs/architecture/api/commands.md, Design decisions): the operations
// before the view select the routes it counts. The view is the last
// operation the RIB is handed: the dispatcher's partition hands a command no
// operation typed after a view that replaces its answer. It refuses a
// `| limit` or a scope typed there with the reordered line, since they narrow
// the routes before the count (the row on `| limit` as pre-processing), and
// runs a catalog operation typed there, `| where` included, as its generic
// over the counts. A terminal (`| count`, `| totals`, `| histogram`,
// `| graph`, `| reason`) is such a view too, so none is handed before this one.
//
// A line narrowed by the family alone, or by nothing, is counted from the
// table sizes, which reads no route. A line narrowed by anything else (a
// `| limit` key other than family, a scope, `| first`, `| match`) is counted
// by walking the routes that narrowing selects, as `| count` does. `| depth`
// and `| recursive` only shape the rendering, which the dispatcher already
// recorded.
func (r *RIBManager) statusPipeline(selector string, operations []sdk.PipeOperation) any {
	at := statusViewAt(operations)
	if at < 0 {
		panic("BUG: statusPipeline called for a line with no | status or | summary")
	}
	if refusal := viewNotLastRefusal(operations, at); refusal != nil {
		return *refusal
	}

	view := statusViewStatus
	if operations[at].Name == pipeOpSummary {
		view = statusViewSummary
	}
	var narrowing []sdk.PipeOperation
	for _, op := range operations[:at] {
		switch op.Name {
		case pipeOpBest:
			view = statusViewBest
		case pipeOpDepth, pipeOpRecursive:
		default:
			narrowing = append(narrowing, op)
		}
	}
	scope, err := singleStatusFamilyFilter(toCommandPipeOps(narrowing))
	if err != nil {
		return pipelineRefusal{reason: err}
	}
	return r.statusAnswer(selector, narrowing, view, scope)
}

// viewNotLastRefusal answers the refusal of operations whose view, at index
// at, is not the last operation, or that hold a terminal before it, or nil.
// The dispatcher's partition hands the RIB neither (statusPipeline), so either
// is a fault between the two, answered as one rather than counted with an
// operation dropped.
func viewNotLastRefusal(operations []sdk.PipeOperation, at int) *pipelineRefusal {
	if at < len(operations)-1 {
		var problem textbuf.Buffer
		problem.Str("internal fault: show rib bgp was handed | ").Str(operations[at+1].Name).
			Str(" after | ").Str(operations[at].Name)
		return &pipelineRefusal{reason: opererr.New(problem.String(),
			"The dispatcher hands a command no operation typed after a view that replaces its answer, so the dispatcher and the RIB disagree.",
			"ze show doctor")}
	}
	for _, op := range operations[:at] {
		if !isShowTerminal(op.Name) {
			continue
		}
		var problem textbuf.Buffer
		problem.Str("internal fault: show rib bgp was handed | ").Str(operations[at].Name).
			Str(" after the terminal | ").Str(op.Name)
		return &pipelineRefusal{reason: opererr.New(problem.String(),
			"A terminal replaces the routes with its answer, so the dispatcher hands the command nothing after it, and the dispatcher and the RIB disagree.",
			"ze show doctor")}
	}
	return nil
}

// statusViewAt answers the index of the first `| status` or `| summary` of
// operations, or -1 when it holds neither.
func statusViewAt(operations []sdk.PipeOperation) int {
	for i, op := range operations {
		switch op.Name {
		case pipeOpStatus, pipeOpSummary:
			return i
		}
	}
	return -1
}

// statusAnswer counts what view counts over the routes narrowing selects:
// from the table sizes when narrowing holds no more than the family scope
// reads, by a walk of the selected routes otherwise.
func (r *RIBManager) statusAnswer(selector string, narrowing []sdk.PipeOperation, view statusView, scope statusFamilyScope) any {
	if narrowsByFamilyAtMost(narrowing) {
		switch view {
		case statusViewStatus:
			return r.statusWithPrefixCounts(scope, true)
		case statusViewSummary:
			return r.ribSummary(scope)
		case statusViewBest:
			return r.bestPathStatus(scope)
		case statusViewUnspecified:
			panic("BUG: rib status view used before it was named")
		}
		panic("BUG: unknown rib status view")
	}
	tally := newStatusTally()
	if refusal := r.countSelectedRoutes(selector, narrowing, view, &tally); refusal != nil {
		return *refusal
	}
	return r.walkedStatusAnswer(view, &tally)
}

// narrowsByFamilyAtMost reports whether narrowing holds nothing but
// `| limit family`, which the table sizes answer without a walk.
func narrowsByFamilyAtMost(narrowing []sdk.PipeOperation) bool {
	for _, op := range narrowing {
		if op.Name != filterLimit {
			return false
		}
		if len(op.Args) != 2 {
			return false
		}
		if !strings.EqualFold(op.Args[0], rowKeyFamily) {
			return false
		}
	}
	return true
}

// countSelectedRoutes walks the routes narrowing selects into tally, through
// the same parse, sources and stages as the route list: the protocol RIB a
// `| limit protocol` names, or the scope, peers and walk the rest select. A
// best-path view counts the received routes alone. It answers the refusal of a
// line that cannot be walked, nil once every selected route is counted.
func (r *RIBManager) countSelectedRoutes(selector string, narrowing []sdk.PipeOperation, view statusView, tally *statusTally) *pipelineRefusal {
	fix := view.line()
	protocols := command.PipeKeyValues(toCommandPipeOps(narrowing), filterLimit, limitKeyProtocol)
	if len(protocols) > 1 {
		refusal := refusePipeline("duplicate protocol filter: specify one protocol", fix)
		return &refusal
	}
	var source pipelineIterator
	var release func()
	var stages []pipelineStage
	if len(protocols) == 1 {
		protoID, protoSelectors, walk, protoStages, err := parseProtocolOperations(protocols[0], stripLimitKey(narrowing, limitKeyProtocol))
		if err != nil {
			return &pipelineRefusal{reason: err}
		}
		if view == statusViewBest {
			protoStages = append(protoStages, pipelineStage{kind: pipeOpBest})
		}
		source, release = r.newProtocolShowSource(protoID, protoSelectors, walk)
		stages = protoStages
	} else {
		scope, walkSelector, walk, walkStages, refusal := r.selectRoutes(selector, narrowing, fix)
		if refusal != nil {
			return refusal
		}
		source, release = r.newShowSource(walkSelector, statusScope(view, narrowing, scope, walk), walk)
		stages = walkStages
	}
	defer release()

	current := source
	var inspection inspectionRun
	defer inspection.release()
	for i := range stages {
		current = inspection.apply(stages[i], current)
	}
	for {
		item, more := current.Next()
		if !more {
			break
		}
		if view == statusViewBest && item.Direction != rpc.DirectionReceived {
			continue
		}
		if err := tally.add(&item); err != nil {
			return &pipelineRefusal{reason: err}
		}
	}
	if inspection.err != nil {
		return &pipelineRefusal{reason: inspection.err}
	}
	return nil
}

// statusScope answers the scope a narrowed count walks, scope being the one
// the parser chose for narrowing. `| status` and `| summary` report routes-in
// and routes-out, so a line that names no scope counts both directions, as the
// whole-table view does from the table sizes: the received default of a route
// list would write routes-out 0 for routes that were sent.
//
// The parser's scope stands when the line names one, when the line reads the
// candidates (an inspection), on a covering, longest-match or exact lookup,
// which reads the received tries alone, and under `| best`, which counts the
// received routes alone.
func statusScope(view statusView, narrowing []sdk.PipeOperation, scope string, walk receivedWalk) string {
	if view == statusViewBest {
		return scope
	}
	if scope != scopeReceived {
		return scope
	}
	if isLookupWalk(walk) {
		return scope
	}
	for _, op := range narrowing {
		if _, named := scopeKeywords[op.Name]; named {
			return scope
		}
		if op.Name == filterLimit && len(op.Args) == 2 && strings.EqualFold(op.Args[0], filterRPKI) {
			return scope
		}
	}
	return scopeSentReceived
}

// statusPeer names one peer of a walked count: the owner and the address (or
// composite peer key for an injected protocol RIB) of the peer whose table
// holds the route, its source for a received route and its destination for a
// sent one. The owner is 0 for a protocol RIB's peer.
type statusPeer struct {
	owner    uint64
	address  string
	injected bool
}

// statusDestination names one destination of one peer's table in one
// direction, so a peer's paths to it are counted once as a prefix.
type statusDestination struct {
	peer      statusPeer
	direction rpc.MessageDirection
	route     advertiseKey
}

// statusTally holds the counts of the routes a narrowed status line selects.
// NOT safe for concurrent use.
type statusTally struct {
	routesIn     int
	routesOut    int
	staleRoutes  int
	byPeer       map[statusPeer]ribStatusCount
	destinations map[statusDestination]struct{}
}

func newStatusTally() statusTally {
	return statusTally{
		byPeer:       make(map[statusPeer]ribStatusCount),
		destinations: make(map[statusDestination]struct{}),
	}
}

// add counts one selected route: a path of its peer, and a prefix of that
// peer the first time its destination is met. A route with no stored
// destination identity is refused rather than counted as a path with no prefix.
func (t *statusTally) add(item *RouteItem) error {
	if !item.route.IsValid() && item.nativeDestination == "" {
		return opererr.New("cannot count distinct BGP destinations",
			"A matching path has no stored destination identity.", "show rib bgp | count")
	}
	peer := statusPeer{owner: item.storeOwner, address: item.Peer, injected: item.injected != ""}
	destination := statusDestination{peer: peer, direction: item.Direction,
		route: advertiseKey{family: item.Family, prefix: item.route, native: item.nativeDestination}}
	_, seen := t.destinations[destination]
	if !seen {
		t.destinations[destination] = struct{}{}
	}
	count := t.byPeer[peer]
	if item.Direction == rpc.DirectionSent {
		t.routesOut++
		count.out++
		if !seen {
			count.sent++
		}
	} else {
		t.routesIn++
		count.in++
		if !seen {
			count.accepted++
		}
		if item.HasInEntry && item.InEntry.StaleLevel > storage.StaleLevelFresh {
			t.staleRoutes++
		}
	}
	t.byPeer[peer] = count
	return nil
}

// walkedStatusAnswer writes tally in the view's format, the format of the
// whole-table view with the same keys. Every count is of the selected routes,
// and `peers` counts the peers holding one, so a peer with no selected route
// has no row. The table facts the selection does not narrow (`rib-entries`,
// `rib-record-bytes`, `table-version`, `selected-output`) are left out, and
// `gr-state` holds the peers of the selection in graceful restart.
func (r *RIBManager) walkedStatusAnswer(view statusView, tally *statusTally) any {
	switch view {
	case statusViewBest:
		peers := 0
		for _, count := range tally.byPeer {
			if count.in > 0 {
				peers++
			}
		}
		return map[string]any{
			jsonKeyRunning:   true,
			"peers-with-rib": peers,
			"total-routes":   tally.routesIn,
		}
	case statusViewSummary:
		return map[string]any{
			jsonKeyRunning:     true,
			jsonKeyPeers:       len(tally.byPeer),
			jsonKeyRoutesIn:    tally.routesIn,
			jsonKeyRoutesOut:   tally.routesOut,
			jsonKeyStaleRoutes: tally.staleRoutes,
		}
	case statusViewStatus:
		return r.walkedStatusRows(tally)
	case statusViewUnspecified:
		panic("BUG: rib status view used before it was named")
	}
	panic("BUG: unknown rib status view")
}

// walkedStatusRows writes the `| status` answer of a walked count, its peer
// names read under peerMu, which the walk itself did not hold.
func (r *RIBManager) walkedStatusRows(tally *statusTally) any {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()

	counts := newRIBStatusCounts(len(tally.byPeer))
	owners := make(map[uint64]bool, len(tally.byPeer))
	for peer, count := range tally.byPeer {
		if peer.injected {
			counts.addPeerKey(peer.address, count)
			continue
		}
		address, err := netip.ParseAddr(peer.address)
		if err != nil {
			var problem textbuf.Buffer
			problem.Str("internal fault: a counted route names the peer ").Quoted(peer.address).Str(", which is no address")
			return pipelineRefusal{reason: opererr.New(problem.String(),
				"Every route the RIB holds names its peer by address, so this one cannot be counted per peer.",
				"show rib bgp | summary")}
		}
		name := ""
		if peer.owner != 0 {
			name = r.peerNames[peer.owner]
			owners[peer.owner] = true
		}
		counts.add(peer.owner, address, name, count)
	}

	result := map[string]any{
		jsonKeyRunning:          true,
		jsonKeyPeers:            len(tally.byPeer),
		jsonKeyRoutesIn:         tally.routesIn,
		jsonKeyRoutesOut:        tally.routesOut,
		jsonKeyStaleRoutes:      tally.staleRoutes,
		"route-counts":          counts.encodeAddressRows(true),
		"route-counts-by-owner": counts.encodeOwnerRows(true),
	}
	admitSelected := func(owner uint64) bool { return owners[owner] }
	if grRows := r.grStateRowsLocked(admitSelected); len(grRows) > 0 {
		result[jsonKeyGRState] = grRows
	}
	return result
}
