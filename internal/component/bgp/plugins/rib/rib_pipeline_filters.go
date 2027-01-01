// Design: docs/architecture/plugin/rib-storage-design.md -- | limit origin, stale, and rpki filters for show rib bgp
// RFC: standards/rfc/short/rfc4271.md -- ORIGIN attribute (Section 4.3, Section 5.1.1)
// RFC: standards/rfc/short/rfc6811.md -- BGP Prefix Origin Validation states
// RFC: standards/rfc/short/rfc9494.md -- LLGR stale levels (AdvertisedStaleLevel)
// Related: rib_pipeline.go -- parsePipelineOperations and pipelineStage.apply
// Related: rib_pipeline_policy.go -- inspectionRun owning retained filter buffers and errors
package rib

import (
	"errors"
	"iter"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/attrmatch"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// staleFilterKind classifies the graceful-restart stale bucket requested by
// `| limit stale <gr|llgr>`. Zero is Unspecified and matches no route.
type staleFilterKind uint8

const (
	staleFilterUnspecified staleFilterKind = iota
	// staleFilterGR matches routes whose AdvertisedStaleLevel is at least 1 and
	// below storage.DepreferenceThreshold (RFC 4724).
	staleFilterGR
	// staleFilterLLGR matches routes whose AdvertisedStaleLevel is at or above
	// storage.DepreferenceThreshold, including ReceivedLLGRStale (RFC 9494).
	staleFilterLLGR
)

// Stale filter value words accepted by `| limit stale`.
const (
	staleWordGR   = "gr"
	staleWordLLGR = "llgr"
)

// parseStaleFilter converts a `| limit stale` word into its typed bucket.
func parseStaleFilter(value string) (staleFilterKind, bool) {
	switch value {
	case staleWordGR:
		return staleFilterGR, true
	case staleWordLLGR:
		return staleFilterLLGR, true
	default:
		return staleFilterUnspecified, false
	}
}

// parseRPKILimitState converts a `| limit rpki` word into its typed RFC 6811
// validation state. Only the three RFC 6811 states (valid, invalid, not-found)
// are valid filter values; pending, not-validated, and unavailable are refused.
func parseRPKILimitState(value string) (ribevents.RouteValidationState, bool) {
	switch value {
	case ribevents.ValidationStateWordValid:
		return ribevents.ValidationStateValid, true
	case ribevents.ValidationStateWordInvalid:
		return ribevents.ValidationStateInvalid, true
	case ribevents.ValidationStateWordNotFound:
		return ribevents.ValidationStateNotFound, true
	default:
		return ribevents.ValidationStateUnspecified, false
	}
}

// routeOriginMatch keeps routes whose ORIGIN attribute (RFC 4271 Section 5.1.1)
// equals want, using the shared core attrmatch predicates. A path carrying no
// ORIGIN attribute matches no value, including IGP (AC-11).
func routeOriginMatch(want attribute.Origin) func(RouteItem) bool {
	return func(item RouteItem) bool {
		if item.HasInEntry {
			mark := pool.Mark(attrtable.ReadFilter)
			defer mark.End()
			origin, present := item.InEntry.Attributes().Origin()
			return attrmatch.MatchOrigin(origin, present, want)
		}
		if item.OutRoute != nil {
			if item.OutRoute.Origin == nil {
				return attrmatch.MatchOrigin(0, false, want)
			}
			return attrmatch.MatchOrigin(*item.OutRoute.Origin, true, want)
		}
		if item.originBuild != nil {
			return attrmatch.WireAttrsMatchOrigin(item.originBuild.Attributes, want)
		}
		return false
	}
}

// itemStaleLevel returns the stale level of item: AdvertisedStaleLevel for a
// received/best/injected entry (combining retention StaleLevel and
// ReceivedLLGRStale), or the Adj-RIB-Out entry's own StaleLevel for an
// advertised route (AC-14).
func itemStaleLevel(item *RouteItem) uint8 {
	if item.HasInEntry {
		return storage.AdvertisedStaleLevel(item.InEntry.StaleLevel, item.InEntry.ReceivedLLGRStale)
	}
	if item.OutRoute != nil {
		return item.OutRoute.StaleLevel
	}
	return storage.StaleLevelFresh
}

// routeStaleMatch keeps routes in the requested GR or LLGR stale bucket. A
// fresh route (level 0) matches neither (AC-14).
func routeStaleMatch(want staleFilterKind) func(RouteItem) bool {
	return func(item RouteItem) bool {
		level := itemStaleLevel(&item)
		switch want {
		case staleFilterGR:
			return level >= 1 && level < storage.DepreferenceThreshold
		case staleFilterLLGR:
			return level >= storage.DepreferenceThreshold
		case staleFilterUnspecified:
			return false
		default:
			panic("BUG: rib: staleFilterKind outside its set")
		}
	}
}

// hasRPKIFilter reports whether stages contain at least one `| limit rpki` stage.
func hasRPKIFilter(stages []pipelineStage) bool {
	for i := range stages {
		if stages[i].kind == filterRPKI {
			return true
		}
	}
	return false
}

// validateRPKIStages enforces the pre-walk preconditions for `| limit rpki`:
// it refuses advertised and sent-received scopes (AC-13), refuses when origin
// validation is disabled even on an empty table (AC-13), and records the
// living retry command on each rpki stage for unavailable-route refusals.
func validateRPKIStages(scope string, operations []sdk.PipeOperation, stages []pipelineStage) error {
	if !hasRPKIFilter(stages) {
		return nil
	}
	if scope == scopeSent {
		return rpkiScopeRefusal("advertised", operations)
	}
	if scope == scopeSentReceived {
		return rpkiScopeRefusal("sent-received", operations)
	}
	if !ribevents.ValidationEnabled() {
		return rpkiDisabledRefusal()
	}
	retryFix := rpkiFixLine(operations, true)
	for i := range stages {
		if stages[i].kind == filterRPKI {
			stages[i].rpkiRetryFix = retryFix
		}
	}
	return nil
}

// rpkiFixLine builds a living `show rib bgp` command preserving the `| limit`
// operations from operations (and `| best` when keepBest is true), dropping
// any scope word such as `advertised` or `sent-received`.
func rpkiFixLine(operations []sdk.PipeOperation, keepBest bool) string {
	var tb textbuf.Buffer
	tb.Str(operatorShowRIB)
	hasBest := false
	for _, op := range operations {
		if op.Name == pipeOpBest {
			hasBest = true
			continue
		}
		if op.Name != filterLimit {
			continue
		}
		if len(op.Args) != 2 {
			continue
		}
		tb.Str(" | limit ").Str(strings.ToLower(op.Args[0])).Byte(' ')
		if strings.ContainsAny(op.Args[1], " \t") {
			tb.Quoted(op.Args[1])
		} else {
			tb.Str(op.Args[1])
		}
	}
	if keepBest && hasBest {
		tb.Str(" | ").Str(pipeOpBest)
	}
	return tb.String()
}

// rpkiScopeRefusal refuses `| limit rpki` on advertised or sent-received scope
// (AC-13).
func rpkiScopeRefusal(scopeLabel string, operations []sdk.PipeOperation) error {
	var problem textbuf.Buffer
	problem.Str("| limit rpki cannot narrow ").Str(scopeLabel).Str(" routes")
	return opererr.New(
		problem.String(),
		"The RFC 6811 validation state belongs to a received path, not to the Adj-RIB-Out copy.",
		rpkiFixLine(operations, false),
	)
}

// rpkiDisabledRefusal refuses `| limit rpki` when RPKI origin validation is
// not enabled (AC-13).
func rpkiDisabledRefusal() error {
	return opererr.New(
		"no path carries an RFC 6811 validation state",
		"Origin validation is not enabled.",
		"Configure an RTR cache server under bgp { rpki { } } to enable RPKI origin validation",
	)
}

// rpkiValidationStateRefusal turns an error from ribevents.RouteValidationStateBatch
// into an operator error naming the problem, why (from *ValidationStateError),
// and the recovery command for the specific failure kind (C-6, AC-15).
func rpkiValidationStateRefusal(err error, want ribevents.RouteValidationState, retryFix string) error {
	const problem = "the RFC 6811 validation state could not be read"
	ve, ok := errors.AsType[*ribevents.ValidationStateError](err)
	if !ok {
		return opererr.New(problem, err.Error(), "ze doctor")
	}
	switch ve.Kind {
	case ribevents.ValidationStateFailureDisabled:
		return rpkiDisabledRefusal()
	case ribevents.ValidationStateFailureStoreStopped:
		return opererr.New(problem, ve.Error(), "ze request restart")
	case ribevents.ValidationStateFailureUnserved:
		return opererr.New(
			problem,
			ve.Error(),
			"Run bgp-adj-rib-in internal or configure a receive store serving its eligibility command, then check ze doctor",
		)
	case ribevents.ValidationStateFailureCommand:
		fix := "ze doctor"
		if ve.Command != "" {
			var tb textbuf.Buffer
			fix = tb.Str("check that the plugin serving ").Str(ve.Command).Str(" is running and answers, or run ze doctor").String()
		}
		return opererr.New(problem, ve.Error(), fix)
	case ribevents.ValidationStateFailureUnavailable:
		fix := retryFix
		if fix == "" {
			var tb textbuf.Buffer
			fix = tb.Str(operatorShowRIB).Str(" | limit rpki ").Str(want.String()).String()
		}
		return opererr.New(problem, ve.Error(), fix)
	case ribevents.ValidationStateFailureUnspecified:
		return opererr.New(problem, ve.Error(), "ze doctor")
	default:
		return opererr.New(problem, ve.Error(), "ze doctor")
	}
}

// rpkiFilter narrows received/candidate/best paths to those whose RFC 6811
// validation state in the receive store equals want. It batches queries in
// chunks of up to ribevents.EligibilityBatchMax with NO RIB or peer lock held,
// retains pool references for buffered items across upstream pulls, and probes
// ribevents.RouteValidationStateBatch(nil) when zero queryable routes arrive
// so a stopped, silent, disabled, or unserved receive store still refuses the
// whole answer (C-6, AC-12, AC-15).
// NOT safe for concurrent use: one walk owns it via inspectionRun.
type rpkiFilter struct {
	upstream     pipelineIterator
	want         ribevents.RouteValidationState
	retryFix     string
	run          *inspectionRun
	batch        []RouteItem
	queries      []ribevents.EligibilityQuery
	indices      []int
	buf          []RouteItem // kept items from the current chunk; reused across refills
	lastPeerStr  string
	lastPeerAddr netip.Addr
	idx          int
	eof          bool
	queried      bool
	count        int
}

func (f *rpkiFilter) Next() (RouteItem, bool) {
	for f.run.err == nil {
		if f.idx < len(f.buf) {
			item := f.buf[f.idx]
			f.idx++
			f.count++
			return item, true
		}
		if f.eof {
			if !f.queried {
				f.queried = true
				if _, err := ribevents.RouteValidationStateBatch(nil); err != nil {
					f.run.err = rpkiValidationStateRefusal(err, f.want, f.retryFix)
				}
			}
			return RouteItem{}, false
		}
		f.refill()
	}
	return RouteItem{}, false
}

// refill pulls up to ribevents.EligibilityBatchMax items from upstream, retains
// their InEntry attribute references so they survive subsequent upstream pulls, queries
// ribevents.RouteValidationStateBatch once for the chunk, and keeps only items
// matching f.want. Any error sets f.run.err and releases all buffered items.
//
// Callers MUST pair refill with release (via inspectionRun.release) on every
// exit path so retained InEntry references do not leak.
func (f *rpkiFilter) refill() {
	f.release()
	f.batch = f.batch[:0]
	for len(f.batch) < ribevents.EligibilityBatchMax {
		item, ok := f.upstream.Next()
		if !ok {
			f.eof = true
			break
		}
		if f.run.err != nil {
			releaseBufferedItems(f.batch)
			clear(f.batch)
			f.batch = f.batch[:0]
			return
		}
		if item.HasInEntry {
			if err := item.InEntry.AddRef(); err != nil {
				item.HasInEntry = false
				item.InEntry = storage.RouteEntry{}
			}
		}
		f.batch = append(f.batch, item)
	}
	if len(f.batch) == 0 {
		return
	}
	f.queries = f.queries[:0]
	f.indices = f.indices[:0]
	for i := range f.batch {
		item := &f.batch[i]
		if !item.HasInEntry {
			continue
		}
		if item.storeOwner == 0 {
			continue
		}
		if !storage.IsCIDRFamily(item.Family) {
			continue
		}
		if !item.route.IsValid() {
			continue
		}
		peerAddr := f.lastPeerAddr
		if item.Peer != f.lastPeerStr || !peerAddr.IsValid() {
			parsed, err := netip.ParseAddr(item.Peer)
			if err != nil {
				continue
			}
			f.lastPeerStr = item.Peer
			f.lastPeerAddr = parsed
			peerAddr = parsed
		}
		f.indices = append(f.indices, i)
		f.queries = append(f.queries, ribevents.EligibilityQuery{
			Route: ribevents.ValidationRoute{
				NetworkInstance: item.networkInstance,
				Peer:            peerAddr,
				PeerOwner:       item.InEntry.SourcePeerOwner(),
				ConnectionID:    item.InEntry.SourceConnectionID(),
				Family:          item.Family,
				Prefix:          item.route,
				PathID:          item.pathID,
			},
			MsgID: item.InEntry.MsgID,
			State: true,
		})
	}
	if len(f.queries) == 0 {
		releaseBufferedItems(f.batch)
		clear(f.batch)
		f.batch = f.batch[:0]
		return
	}
	f.queried = true
	states, err := ribevents.RouteValidationStateBatch(f.queries)
	if err != nil {
		releaseBufferedItems(f.batch)
		clear(f.batch)
		f.batch = f.batch[:0]
		f.run.err = rpkiValidationStateRefusal(err, f.want, f.retryFix)
		return
	}
	f.buf = f.buf[:0]
	nextQuery := 0
	for i := range f.batch {
		matched := false
		if nextQuery < len(f.indices) && f.indices[nextQuery] == i {
			matched = states[nextQuery] == f.want
			nextQuery++
		}
		if matched {
			f.buf = append(f.buf, f.batch[i])
			continue
		}
		if f.batch[i].HasInEntry {
			f.batch[i].InEntry.Release()
		}
	}
	clear(f.batch)
	f.batch = f.batch[:0]
	f.idx = 0
}

// release gives back every pool reference currently held by f.buf. Callers
// (via inspectionRun.release) MUST call release on every exit path after any
// refill call. Safe to call multiple times and before any refill.
func (f *rpkiFilter) release() {
	releaseBufferedItems(f.buf)
	clear(f.buf)
	f.buf = f.buf[:0]
	clear(f.batch)
	f.batch = f.batch[:0]
	f.idx = 0
}

func (f *rpkiFilter) Meta() PipelineMeta {
	return PipelineMeta{Count: f.count, Refusal: f.run.err}
}

// rpkiRowSpan locates one encoded row or fault inside collectRPKIRows's
// contiguous byte arena without holding per-row heap pointers.
type rpkiRowSpan struct {
	off     int
	length  int
	isFault bool
}

// collectRPKIRows drains a non-terminal route pipeline that includes
// `| limit rpki` before returning sdk.Records, so any error from the receive
// store refuses the whole command (pipelineRefusal) and never emits an empty
// or partial `routes` list (C-6, AC-15). Encoded rows are packed into one
// contiguous byte arena with pointer-free spans so yielding through sdk.Records
// avoids per-row heap slice clones while preserving exact provider-finisher
// summary counters (`routes-total`, `prefixes-total`, `routes-selected`).
func (r *RIBManager) collectRPKIRows(source pipelineIterator, release func(), stages []pipelineStage, faults []bestFault) any {
	defer release()

	var inspection inspectionRun
	defer inspection.release()
	current := source
	for i := range stages {
		if stages[i].kind == bestTerminalReason {
			continue
		}
		current = inspection.apply(stages[i], current)
	}

	writer := newRouteRowWriter()
	var arena []byte
	var spans []rpkiRowSpan
	for item, more := current.Next(); more; item, more = current.Next() {
		rec := writer.record(&item)
		start := len(arena)
		if rec.Item != nil {
			arena = append(arena, writer.buf...)
			spans = append(spans, rpkiRowSpan{off: start, length: len(arena) - start})
			continue
		}
		if rec.Fault != nil {
			arena = rec.Fault.AppendTo(arena)
			spans = append(spans, rpkiRowSpan{off: start, length: len(arena) - start, isFault: true})
		}
	}
	if inspection.err != nil {
		return pipelineRefusal{reason: inspection.err}
	}
	for _, fault := range faults {
		if !fault.matchesStages(stages) {
			continue
		}
		start := len(arena)
		arena = append(arena, fault.json()...)
		spans = append(spans, rpkiRowSpan{off: start, length: len(arena) - start, isFault: true})
	}
	return sdk.Records{Key: showRowsEnvelopeKey, Rows: arenaRowRecords(arena, spans)}
}

// arenaRowRecords yields each encoded row or fault stored in arena via a single
// reused *rpc.RawRow view so boxing into rpc.Row makes zero per-row allocations.
func arenaRowRecords(arena []byte, spans []rpkiRowSpan) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var raw rpc.RawRow
		for _, span := range spans {
			raw = arena[span.off : span.off+span.length]
			var rec rpc.RowRecord
			if span.isFault {
				rec.Fault = &raw
			} else {
				rec.Item = &raw
			}
			if !yield(rec) {
				return
			}
		}
	}
}
