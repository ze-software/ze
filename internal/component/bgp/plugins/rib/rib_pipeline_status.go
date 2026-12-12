// Design: docs/architecture/api/commands.md — a pipe operation works on the answer of the command before it
// Overview: rib_pipeline.go — showPipeline, the unified show bgp rib pipeline
// Related: rib_commands.go — statusWithPrefixCounts, ribSummary, bestPathStatus, the whole-table counts
// Related: rib_status_counts.go — ribStatusCounts, the per-peer count rows

package rib

import (
	"encoding/json"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/configtext"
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

// line answers the view as the operator types it, for a refusal's fix.
func (v statusView) line() string {
	switch v {
	case statusViewStatus:
		return "show bgp rib | status"
	case statusViewSummary:
		return "show bgp rib | summary"
	case statusViewBest:
		return "show bgp rib | best | status"
	case statusViewUnspecified:
		panic("BUG: rib status view used before it was named")
	}
	panic("BUG: unknown rib status view")
}

// statusPipeline answers a `show bgp rib` line holding `| status` or
// `| summary`. Every operation works on the answer of the one before it
// (docs/architecture/api/commands.md, Design decisions): the operations
// before the view select the routes it counts, and the operations after it
// work on the counts it answers.
//
// A line narrowed by the family alone, or by nothing, is counted from the
// table sizes, which reads no route. A line narrowed by anything else (a
// `| limit` key other than family, a scope, `| first`, `| match`) is counted
// by walking the routes that narrowing selects, as `| count` does. A `| limit`
// typed after the view narrows the counted routes too: it is the server-side
// narrowing of the line wherever it was typed. `| depth` and `| recursive`
// only shape the rendering, which the dispatcher already recorded.
func (r *RIBManager) statusPipeline(selector string, operations []sdk.PipeOperation) any {
	at := statusViewAt(operations)
	if at < 0 {
		panic("BUG: statusPipeline called for a line with no | status or | summary")
	}
	for _, op := range operations[:at] {
		if isShowTerminal(op.Name) {
			// The terminal answered one document already: the view and what
			// follows it work on that document, as their generic does.
			return applyAfterView(r.showPipeline(selector, operations[:at]), operations[at:], statusViewStatus)
		}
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
	var after []sdk.PipeOperation
	for _, op := range operations[at+1:] {
		switch op.Name {
		case filterLimit:
			narrowing = append(narrowing, op)
		case pipeOpDepth, pipeOpRecursive:
		default:
			after = append(after, op)
		}
	}

	scope, err := singleStatusFamilyFilter(toCommandPipeOps(narrowing))
	if err != nil {
		return pipelineRefusal{reason: err}
	}
	return applyAfterView(r.statusAnswer(selector, narrowing, view, scope), after, view)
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
		protoID, protoSelector, walk, protoStages, err := parseProtocolOperations(protocols[0], stripLimitKey(narrowing, limitKeyProtocol))
		if err != nil {
			return &pipelineRefusal{reason: err}
		}
		source, release = r.newProtocolShowSource(protoID, protoSelector, walk, true)
		stages = protoStages
	} else {
		scope, walkSelector, walk, walkStages, refusal := r.selectRoutes(selector, narrowing, fix)
		if refusal != nil {
			return refusal
		}
		source, release = r.newShowSource(walkSelector, scope, walk, true)
		stages = walkStages
	}
	defer release()

	current := source
	var inspection inspectionRun
	defer inspection.release()
	for _, stage := range stages {
		current = inspection.apply(stage, current)
	}
	for {
		item, more := current.Next()
		if !more {
			break
		}
		if view == statusViewBest && item.Direction != rpc.DirectionReceived {
			continue
		}
		if err := tally.add(item); err != nil {
			return &pipelineRefusal{reason: err}
		}
	}
	if inspection.err != nil {
		return &pipelineRefusal{reason: inspection.err}
	}
	return nil
}

// statusPeer names one peer of a walked count: the owner and the address of
// the peer whose table holds the route, its source for a received route and
// its destination for a sent one. The owner is 0 for a protocol RIB's peer.
type statusPeer struct {
	owner   uint64
	address string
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
// destination identity is refused, as `| totals` refuses it, rather than
// counted as a path with no prefix.
func (t *statusTally) add(item RouteItem) error {
	if !item.route.IsValid() && item.nativeDestination == "" {
		return opererr.New("cannot count distinct BGP destinations",
			"A matching path has no stored destination identity.", "show bgp rib | count")
	}
	peer := statusPeer{owner: item.storeOwner, address: item.Peer}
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
		address, err := netip.ParseAddr(peer.address)
		if err != nil {
			var problem textbuf.Buffer
			problem.Str("internal fault: a counted route names the peer ").Quoted(peer.address).Str(", which is no address")
			return pipelineRefusal{reason: opererr.New(problem.String(),
				"Every route the RIB holds names its peer by address, so this one cannot be counted per peer.",
				"show bgp rib | summary")}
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

// genericAfterView names the operations the RIB declares whose generic works
// on the counts a view answers. Every other operation the RIB declares
// selects or shapes routes, which the counts no longer hold.
var genericAfterView = map[string]bool{
	pipeOpStatus:  true,
	pipeOpSummary: true,
	filterFirst:   true,
	filterLast:    true,
	filterMatch:   true,
	terminalCount: true,
}

// applyAfterView runs the operations typed after the view over the answer it
// gave, with the generic implementation of each, since the RIB's own
// implementations walk routes and the answer holds counts. A route operation
// typed after the view is refused with the line that runs it before the view,
// as the dispatcher refuses an operation typed after the answer it narrows.
func applyAfterView(answer any, after []sdk.PipeOperation, view statusView) any {
	if len(after) == 0 {
		return answer
	}
	if refusal, refused := answer.(pipelineRefusal); refused {
		return refusal
	}
	var chain textbuf.Buffer
	for _, op := range after {
		if !genericAfterView[op.Name] {
			return routeOperationAfterView(op, view)
		}
		writePipeOperation(&chain, op)
	}
	chain.Str(" | json")
	format, problem := command.ProcessStandalonePipesChecked(chain.String())
	if problem != "" {
		return pipelineRefusal{reason: opererr.New(problem,
			"The operations after the view work on the counts it answers.", view.line())}
	}
	document, err := json.Marshal(answer)
	if err != nil {
		return pipelineRefusal{reason: opererr.New("internal fault: the RIB counts could not be written as JSON",
			err.Error(), view.line())}
	}
	out := format(string(document))
	if command.IsPipeError(out) {
		return pipelineRefusal{reason: opererr.New(strings.TrimPrefix(out, command.PipeErrorPrefix),
			"The operations after the view work on the counts it answers.", view.line())}
	}
	return json.RawMessage(out)
}

// routeOperationAfterView refuses a route operation typed after the view,
// its fix the line that runs it before the view.
func routeOperationAfterView(op sdk.PipeOperation, view statusView) pipelineRefusal {
	var problem, fix textbuf.Buffer
	problem.Str("| ").Str(op.Name).Str(" works on routes and was typed after the counts")
	fix.Str("show bgp rib")
	writePipeOperation(&fix, op)
	fix.Str(strings.TrimPrefix(view.line(), "show bgp rib"))
	return pipelineRefusal{reason: opererr.New(problem.String(),
		"An operation after | status or | summary works on the counts it answers, which hold no route; the routes are selected before the view counts them.",
		fix.String())}
}

// writePipeOperation appends op to a line as the operator types it: a pipe,
// its name, then each argument quoted where the line reader would split it.
func writePipeOperation(tb *textbuf.Buffer, op sdk.PipeOperation) {
	tb.Str(" | ").Str(op.Name)
	for _, arg := range op.Args {
		tb.Byte(' ').Str(configtext.QuoteCommandWord(arg))
	}
}
