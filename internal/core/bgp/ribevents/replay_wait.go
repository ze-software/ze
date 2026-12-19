// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: replay_sources.go -- the question this wait repeats.
package ribevents

import (
	"context"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// replayWaitInitial is the pause before the second question. It doubles up
	// to replayWaitMax, so clients that wait together for a store that is behind
	// do not add to its load.
	replayWaitInitial = 20 * time.Millisecond
	replayWaitMax     = 500 * time.Millisecond

	// replayBehindNamesMax bounds how many sources one error names.
	replayBehindNamesMax = 8
)

// ReplaySourceWait is the wait of one peer-up replay for the last UPDATE each of
// its sources had sent. A replay sends routes and never a withdrawal, so a page
// read before the receive store has those UPDATEs can leave the client a route
// its source had withdrawn.
type ReplaySourceWait struct {
	Dispatch    ReplayDispatch
	Destination string

	// Owed names the sources the receive store has to cover, and the ones whose
	// last UPDATE the calling plugin itself has not applied yet. It is called
	// once for each round, so a source that ended can leave the first list.
	// current is false once the replay has no session left to serve.
	Owed func() (sources []ReplaySource, applying []netip.Addr, current bool)
}

// Run returns once nothing is owed. A source the store covered is not asked
// about again: its position only grows. current is false when Owed said so, and
// the replay then sends nothing. The wait is bounded by ctx alone: when it runs
// out, the error is a *ReplaySourcesBehindError that names what was still owed.
// Every other error is the refusal of the question. Run MUST be called before
// the first page of the replay is read.
func (w ReplaySourceWait) Run(ctx context.Context) (current bool, err error) {
	covered := make(map[ReplaySource]struct{})
	var ask []ReplaySource
	delay := replayWaitInitial
	for {
		sources, applying, current := w.Owed()
		if !current {
			return false, nil
		}
		ask = ask[:0]
		for _, source := range sources {
			if _, done := covered[source]; !done {
				ask = append(ask, source)
			}
		}
		behind, err := behindReplaySources(ctx, w.Dispatch, w.Destination, ask)
		if err != nil {
			if ctx.Err() != nil {
				// The bound cut the question off, so nothing asked was confirmed.
				return true, newReplaySourcesBehindError(ask, applying, ctx.Err())
			}
			return true, err
		}
		for _, source := range ask {
			covered[source] = struct{}{}
		}
		for _, source := range behind {
			delete(covered, source)
		}
		if len(behind)+len(applying) == 0 {
			return true, nil
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return true, newReplaySourcesBehindError(behind, applying, ctx.Err())
		}
		delay = min(2*delay, replayWaitMax)
	}
}

// ReplaySourcesBehindError is a wait that ran out, or was canceled, with UPDATEs
// still owed. At least one of the two lists is not empty.
type ReplaySourcesBehindError struct {
	// Store holds the sources whose last UPDATE the receive store had not taken in.
	Store []netip.Addr
	// Applying holds the sources whose last UPDATE the asking plugin had not applied.
	Applying []netip.Addr

	cause error
}

func newReplaySourcesBehindError(behind []ReplaySource, applying []netip.Addr, cause error) *ReplaySourcesBehindError {
	store := make([]netip.Addr, 0, len(behind))
	for _, source := range behind {
		store = append(store, source.Address)
	}
	return &ReplaySourcesBehindError{Store: store, Applying: applying, cause: cause}
}

// First is the source a report tells the operator to reset: a new session of it
// starts the counts of both plugins again.
func (e *ReplaySourcesBehindError) First() netip.Addr {
	if len(e.Store) > 0 {
		return e.Store[0]
	}
	if len(e.Applying) > 0 {
		return e.Applying[0]
	}
	return netip.Addr{}
}

func (e *ReplaySourcesBehindError) Error() string {
	var tb textbuf.Buffer
	if len(e.Store) > 0 {
		tb.Str("the receive store has not confirmed the last UPDATE of ")
		appendReplaySourceNames(&tb, e.Store)
	}
	if len(e.Applying) > 0 {
		if tb.Len() > 0 {
			tb.Str("; ")
		}
		tb.Str("this plugin has not applied the last UPDATE of ")
		appendReplaySourceNames(&tb, e.Applying)
	}
	return tb.Str(": ").Err(e.cause).String()
}

// Unwrap gives the context error that ended the wait.
func (e *ReplaySourcesBehindError) Unwrap() error { return e.cause }

func appendReplaySourceNames(tb *textbuf.Buffer, sources []netip.Addr) {
	for i, source := range sources {
		if i == replayBehindNamesMax {
			tb.Str(" and ").Int(int64(len(sources) - i)).Str(" more")
			return
		}
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(source.String())
	}
}
