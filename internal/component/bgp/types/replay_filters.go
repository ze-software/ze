// Design: docs/architecture/bgp/structural-forwarding.md -- a refresh and an export filter that gives no answer
// Related: types.go -- NLRIBatch.ReplayFilters
package types

import (
	"fmt"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// SkipPluginFiltersMeta is the request metadata of a refresh offer that asks no
// plugin's filter: an earlier offer of the same refresh waited for a filter that
// did not answer in time. The value is the bool true. Each filter's own on-error
// then decides, as after a question that failed.
const SkipPluginFiltersMeta = "skip-plugin-filters"

// ReplayFilters is what one offer of a refresh says and learns about the filters
// of plugins. Each question to a filter that hangs costs FilterUpdateTimeout, and
// the engine holds a lock of the whole reactor while it asks, so a refresh waits
// once: after the first question that reaches its limit it asks no plugin's
// filter again. Safe for concurrent use. MUST NOT be copied.
type ReplayFilters struct {
	// skip says that an earlier offer already waited.
	skip bool
	// timedOut says that a question of this offer reached its limit.
	timedOut atomic.Bool
	// unanswered is why the routes of this offer were neither sent nor withdrawn,
	// nil when every filter answered or its on-error accepted them.
	unanswered atomic.Pointer[unansweredExportFilter]
}

// NewReplayFilters starts one offer. skip is what SkipPluginFiltersMeta says.
func NewReplayFilters(skip bool) *ReplayFilters { return &ReplayFilters{skip: skip} }

// Exhausted reports whether no plugin's filter is asked any more.
func (f *ReplayFilters) Exhausted() bool {
	if f.skip {
		return true
	}
	return f.timedOut.Load()
}

// NoteTimeout records that a question reached its time limit.
func (f *ReplayFilters) NoteTimeout() { f.timedOut.Store(true) }

// TimedOut reports whether a question of this offer reached its time limit. It is
// false for an offer that asked nothing. A nil receiver answers false.
func (f *ReplayFilters) TimedOut() bool {
	if f == nil {
		return false
	}
	return f.timedOut.Load()
}

// NoteUnanswered records that the export chain gave no verdict because filter did
// not answer, an empty name when the chain names none. asked is false when the
// filter was passed over (Exhausted). The first record stays.
func (f *ReplayFilters) NoteUnanswered(filter string, asked bool) {
	f.unanswered.CompareAndSwap(nil, &unansweredExportFilter{filter: filter, asked: asked})
}

// Settle answers the error of the offer. A route that no filter judged was neither
// sent nor withdrawn, and some rails report that as a success or under a cause of
// their own, so the record outranks err here. err is kept in the text. The caller
// MUST pass on an ended session itself: the route went with it. A nil receiver
// answers err.
func (f *ReplayFilters) Settle(err error) error {
	if f == nil {
		return err
	}
	unanswered := f.unanswered.Load()
	if unanswered == nil {
		return err
	}
	if err == nil {
		return unanswered
	}
	return fmt.Errorf("%w (%w)", unanswered, err)
}

// unansweredExportFilter is one export filter that gave no verdict on a refresh.
type unansweredExportFilter struct {
	filter string
	asked  bool
}

func (e *unansweredExportFilter) Error() string {
	var tb textbuf.Buffer
	switch {
	case e.filter == "":
		tb.Str("the export policy could not run and names no filter")
	case e.asked:
		tb.Str("export filter ").Quoted(e.filter).Str(" did not answer")
	default:
		tb.Str("export filter ").Quoted(e.filter).
			Str(" was not asked, because an earlier filter did not answer in time during this refresh")
	}
	return tb.Str(": the route was neither sent nor withdrawn, and the peer keeps the version it holds").String()
}

func (e *unansweredExportFilter) Unwrap() error { return rpc.ErrExportFilterUnanswered }
