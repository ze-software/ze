// Design: docs/architecture/api/commands.md -- an observer of refusals never holds back an answer
// Related: refusal_observer.go -- reportRefusal, which queues each report
// Related: panic_guard.go -- the boundary each observer call stands under

package dispatch

import (
	"context"
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// refusalQueueMax bounds the reports that wait for the observers of one
	// dispatcher.
	refusalQueueMax = 256
	// refusalAccountMax bounds the waiting reports of one account, so an account
	// that repeats a refused line leaves room for the refusals of the others.
	refusalAccountMax = 64
	// refusalObserverSubject is the subject of the event about lost reports. It
	// names no command, so one event covers them all in each window.
	refusalObserverSubject = taskRefusalObserver
)

// refusalReport is one refusal on its way to the observer of its command.
type refusalReport struct {
	observe RefusalObserver
	refused RefusedCommand
}

// deliver calls the observer. A panic in it ends this one report.
func (r *refusalReport) deliver() {
	defer commandPanics().observer.Contain(
		func() taskguard.Context { return commandUnit(r.refused.Path, r.refused.OpID) },
		nil,
	)
	r.observe(r.refused)
}

// refusalReporter calls the observers of one dispatcher, away from the callers
// that were refused. The first report starts its worker, which works the queue
// empty and then ends, so at most one goroutine runs however many lines are
// refused. The worker does not live as long as the dispatcher, because a
// dispatcher has no stop that could end it. Safe for concurrent use.
type refusalReporter struct {
	mu      sync.Mutex
	waiting []refusalReport // at most refusalQueueMax, and refusalAccountMax of one account
	working bool            // a worker runs, or is about to
	idle    chan struct{}   // closed when working flips back to false
	lost    uint64          // reports dropped since the worker last found the queue empty
}

// add queues next and never waits for an observer.
func (r *refusalReporter) add(next refusalReport) {
	if firstLost := r.enqueue(next); firstLost {
		warnReportsLost(&next.refused)
	}
}

// enqueue queues next, or drops it when the queue or the share of its account is
// full. It answers true for the first report dropped since the worker last found
// the queue empty, so a queue that stays full is reported once, and not each time
// a delivery frees one place.
func (r *refusalReporter) enqueue(next refusalReport) (firstLost bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.hasRoomFor(next.refused.Username) {
		r.lost++
		return r.lost == 1
	}
	r.waiting = append(r.waiting, next)
	if !r.working {
		r.working = true
		r.idle = make(chan struct{})
		go r.work()
	}
	return false
}

// hasRoomFor reports whether one more report of account may wait. The refusals
// that carry no account name count as those of one account. The caller MUST hold
// r.mu.
func (r *refusalReporter) hasRoomFor(account string) bool {
	if len(r.waiting) >= refusalQueueMax {
		return false
	}
	held := 0
	for i := range r.waiting {
		if r.waiting[i].refused.Username == account {
			held++
		}
	}
	return held < refusalAccountMax
}

// work delivers the waiting reports until none is left, and then says how many
// were dropped on the way.
func (r *refusalReporter) work() {
	defer r.endWork()
	for {
		next, found := r.take()
		if !found {
			break
		}
		next.deliver()
	}
	if lost := r.takeLost(); lost > 0 {
		logger().Warn("Ze did not report some refused commands to their owners, because the reports came faster than the owners took them. An audit log that lists refused commands misses these",
			"code", diagnostic.CodeDoctorInternalDefect, "lost", lost, "fix", hungHandlerFix)
	}
}

// take answers the oldest waiting report, and false when none waits.
func (r *refusalReporter) take() (next refusalReport, found bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.waiting) == 0 {
		return refusalReport{}, false
	}
	next = r.waiting[0]
	r.waiting[0] = refusalReport{}
	r.waiting = r.waiting[1:]
	return next, true
}

// takeLost answers the number of reports dropped since the call before, and
// starts the count again. The worker calls it once it found the queue empty.
func (r *refusalReporter) takeLost() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	lost := r.lost
	r.lost = 0
	return lost
}

// endWork ends the worker, or starts another when work is left: a report that
// arrived after the last take, or what an observer that ended its own goroutine
// (runtime.Goexit) left behind, the count of dropped reports included.
func (r *refusalReporter) endWork() {
	r.mu.Lock()
	defer r.mu.Unlock()
	workLeft := len(r.waiting) > 0 || r.lost > 0
	if workLeft {
		go r.work()
		return
	}
	if r.idle != nil {
		close(r.idle)
		r.idle = nil
	}
	r.waiting = nil
	r.working = false
}

// wait blocks until every queued report has been delivered or ctx ends.
func (r *refusalReporter) wait(ctx context.Context) error {
	r.mu.Lock()
	if !r.working {
		r.mu.Unlock()
		return nil
	}
	ch := r.idle
	r.mu.Unlock()
	if ctx == nil {
		<-ch
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// warnReportsLost says that reports are being lost. first is the first one lost,
// and its command need not be the one whose observer is slow. The log names its
// account, which is empty for a caller that has none.
func warnReportsLost(first *RefusedCommand) {
	var tb textbuf.Buffer
	tb.Str("Ze does not report some refused commands to their owners, so an audit log that lists refused commands misses them: the reports come faster than the owners take them, and Ze keeps at most ").
		Int(refusalQueueMax).Str(" waiting, ").Int(refusalAccountMax).Str(" for one account")
	message := tb.String()
	logger().Warn(message, "code", diagnostic.CodeDoctorInternalDefect, "command", first.Path, "account", first.Username, "fix", hungHandlerFix)

	var event textbuf.Buffer
	event.Str(message).Str("; the first one lost names the command ").Quoted(first.Path).
		Str("; ze raises one such event in ").Str(rpc.ReportRaiseWindow.String())
	report.RaiseErrorFixOnce(dispatchEventSource, diagnostic.CodeDoctorInternalDefect, refusalObserverSubject,
		report.FitMessage(event.String()), hungHandlerFix, rpc.ReportRaiseWindow)
}
