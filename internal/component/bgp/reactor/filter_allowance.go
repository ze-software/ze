// Design: docs/architecture/update-building.md -- what an election round and a refresh wait for filters that do not answer
// Related: filter_library.go -- libraryCaller.CallFilter, the one place that reads and charges it
// Related: relay_recovery.go -- the round that owns it
// Related: ../types/replay_filters.go -- ReplayFilters, the state of one refresh offer
package reactor

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errFilterAllowanceSpent is the failure of a filter that an election did not
// ask. The filter's own on-error decides about the route, as after a question
// that failed.
var errFilterAllowanceSpent = errors.New("the filter was not asked: export filters that did not answer already used the " +
	rpc.FilterUpdateTimeout.String() + " that one election waits for them")

// errRefreshFilterSkipped is the failure of a filter that a refresh did not ask.
// The filter's own on-error decides about the route.
var errRefreshFilterSkipped = errors.New("the filter was not asked: an earlier filter did not answer within " +
	rpc.FilterUpdateTimeout.String() + ", and one refresh waits for that once")

// filterAllowance bounds the time that export filters which do not answer can
// take from an election round or from a refresh. A nil allowance bounds nothing:
// every other forward passes nil.
//
// An election round asks its questions one after the other, for up to
// recoveryLookupKeysMax prefixes, and writes only when all are decided. With no
// bound each question to a filter that hangs costs its own timeout, and the
// client holds dead routes for as long. NOT safe for concurrent use; one round
// asks from one goroutine.
//
// A refresh is a series of offers from bgp-rib. The first question that reaches
// its time limit ends the waiting, and one that fails sooner does not. refresh is
// set for such an offer, and clock and spent are then unused.
type filterAllowance struct {
	clock   clock.Clock
	spent   time.Duration
	refresh *bgptypes.ReplayFilters
}

func newFilterAllowance(session *Session) filterAllowance {
	if session != nil {
		if session.clock != nil {
			return filterAllowance{clock: session.clock}
		}
	}
	return filterAllowance{clock: clock.RealClock{}}
}

// refreshAllowance is the allowance of one refresh offer, nil for a batch that is
// none.
func refreshAllowance(filters *bgptypes.ReplayFilters) *filterAllowance {
	if filters == nil {
		return nil
	}
	return &filterAllowance{refresh: filters}
}

// exhausted reports whether no plugin's filter is asked any more.
func (a *filterAllowance) exhausted() bool {
	if a == nil {
		return false
	}
	if a.refresh != nil {
		return a.refresh.Exhausted()
	}
	return a.spent >= rpc.FilterUpdateTimeout
}

// skipped is the failure of a filter that is not asked, once exhausted says so.
func (a *filterAllowance) skipped() error {
	if a.refresh != nil {
		return errRefreshFilterSkipped
	}
	return errFilterAllowanceSpent
}

// started returns the start of one question.
func (a *filterAllowance) started() time.Time {
	if a == nil {
		return time.Time{}
	}
	if a.refresh != nil {
		return time.Time{}
	}
	return a.clock.Now()
}

// charge takes a question that ended in failure, without a usable answer. An
// election counts its time. A refresh notes one that reached its time limit. A
// filter that is slow and answers costs nothing.
func (a *filterAllowance) charge(started time.Time, failure error) {
	if a == nil {
		return
	}
	if a.refresh != nil {
		if errors.Is(failure, context.DeadlineExceeded) {
			a.refresh.NoteTimeout()
		}
		return
	}
	a.spent += a.clock.Now().Sub(started)
}

// noteUnanswered records that the export chain gave no verdict on the routes of a
// refresh offer. filter is the member that failed, empty when the chain names
// none. It does nothing for an election and for every other forward.
func (a *filterAllowance) noteUnanswered(filter string, failures []policychain.MemberFailure) {
	if a == nil {
		return
	}
	if a.refresh == nil {
		return
	}
	a.refresh.NoteUnanswered(filter, askedAtAll(filter, failures))
}

// askedAtAll reports whether any question reached filter. An UPDATE judged prefix
// by prefix asks it once a prefix: the filter that hangs on the first is passed over
// on the others, and it was asked. True when failures do not name it.
func askedAtAll(filter string, failures []policychain.MemberFailure) bool {
	asked := true
	for i := range failures {
		if failures[i].Filter != filter {
			continue
		}
		if !errors.Is(failures[i].Err, errRefreshFilterSkipped) {
			return true
		}
		asked = false
	}
	return asked
}

// filterAllowance is the allowance of the election or the refresh that offers
// this forward's routes, nil for every other forward.
func (srcInfo *forwardSourceInfo) filterAllowance() *filterAllowance {
	if srcInfo.recovery != nil {
		return &srcInfo.recovery.unanswered
	}
	return srcInfo.refresh
}
