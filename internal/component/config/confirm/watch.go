// Design: docs/guide/config-editor.md -- Commit Monitored: the counts that keep or revert a change
// Overview: monitored.go -- the window that acts on the verdicts
// Related: heartbeat.go -- the connection that is watched

package confirm

import (
	"context"
	"errors"
	"net"
	"time"
)

// verdict is what one event of a watch tells the window to do.
type verdict uint8

const (
	// verdictNone leaves the window open.
	verdictNone verdict = iota
	// verdictKeep makes the change permanent.
	verdictKeep
	// verdictLost reverts: as many heartbeats in a row as the limit were lost.
	verdictLost
	// verdictLoginFailed reverts: as many answers as the limit said that a new
	// login has not worked.
	verdictLoginFailed
	// verdictClosed reverts: no heartbeat can be answered again.
	verdictClosed
)

// heartbeatState is where the newest heartbeat of a watch stands.
type heartbeatState uint8

const (
	_ heartbeatState = iota // unspecified
	// heartbeatWaiting has no answer yet. Nothing else is sent meanwhile.
	heartbeatWaiting
	// heartbeatFailed ended with no answer. Its interval ends as a loss.
	heartbeatFailed
	// heartbeatAnswered was answered. The next one goes out with the interval.
	heartbeatAnswered
)

// heartbeatReport is how one heartbeat ended.
type heartbeatReport struct {
	answer HeartbeatAnswer
	err    error
}

// watch counts the heartbeats of one monitored commit. The window's worker owns
// every counter and timer. The one goroutine of the watch (exchangeHeartbeats)
// only sends a heartbeat when told to and reports how it ended, so the worker
// never waits for an answer. NOT safe for concurrent use.
//
// One heartbeat gets one verdict. With no answer at the end of an interval it is
// a heartbeat loss. An answer sets that count to zero, and is a login loss when it
// says that the new login has not worked yet.
type watch struct {
	// Fixed when the watch starts, and read by its goroutine too.
	monitor Monitor
	apply   uint64
	sends   chan struct{}        // room for one: one heartbeat at a time
	reports chan heartbeatReport // room for one, for the same reason
	cancel  context.CancelFunc
	done    chan struct{}

	// Owned by the window's worker.
	period        time.Duration
	end           time.Time // the end of the period
	endTimer      *time.Timer
	interval      *time.Timer
	intervalEnd   time.Time
	sent          time.Time
	heartbeat     heartbeatState
	losses        uint8
	loginCounting bool // an answer has named this apply
	loginLosses   uint8
	loginWorked   bool
}

// startWatch sends the first heartbeat of apply and watches until the period that
// ends at end is over. previous is closed once the earlier watch of the window has
// left its connection, which can be the same one; nil when there was none. The
// caller MUST call stop.
func startWatch(monitor Monitor, apply uint64, period time.Duration, end time.Time, loginWorked bool, previous <-chan struct{}) *watch {
	ctx, cancel := context.WithCancel(context.Background())
	w := &watch{
		monitor:     monitor,
		apply:       apply,
		sends:       make(chan struct{}, 1),
		reports:     make(chan heartbeatReport, 1),
		cancel:      cancel,
		done:        make(chan struct{}),
		period:      period,
		end:         end,
		endTimer:    time.NewTimer(time.Until(end)),
		interval:    time.NewTimer(monitor.Interval),
		loginWorked: loginWorked,
	}
	go w.exchangeHeartbeats(ctx, previous)
	w.send(time.Now())
	return w
}

// stop ends the watch and its exchange. It does not wait for the goroutine: the
// window's worker never waits for a connection. The next watch does, by done.
func (w *watch) stop() {
	w.cancel()
	w.interval.Stop()
	w.endTimer.Stop()
}

// exchangeHeartbeats is the goroutine of the watch. It loops until stop.
func (w *watch) exchangeHeartbeats(ctx context.Context, previous <-chan struct{}) {
	defer close(w.done)
	if previous != nil {
		<-previous
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.sends:
		}
		answer, err := w.exchange(ctx)
		select {
		case <-ctx.Done():
			return
		case w.reports <- heartbeatReport{answer: answer, err: err}:
		}
	}
}

// send starts one heartbeat and its interval. The earlier one MUST have ended.
func (w *watch) send(now time.Time) {
	w.heartbeat = heartbeatWaiting
	w.sent = now
	w.startInterval(now)
	w.sends <- struct{}{}
}

func (w *watch) startInterval(now time.Time) {
	w.intervalEnd = now.Add(w.monitor.Interval)
	w.interval.Reset(w.monitor.Interval)
}

// answered takes how the newest heartbeat ended.
func (w *watch) answered(report heartbeatReport, now time.Time) verdict {
	if errors.Is(report.err, net.ErrClosed) {
		return verdictClosed
	}
	if report.err != nil {
		w.heartbeat = heartbeatFailed
		return verdictNone
	}
	w.heartbeat = heartbeatAnswered
	w.losses = 0
	if w.loginFailed(report.answer, now) {
		return verdictLoginFailed
	}
	if !w.loginWorked {
		return verdictNone
	}
	if now.Before(w.end) {
		return verdictNone
	}
	if w.sent.Before(w.end) {
		// It left before the period ended, so it is not the last one.
		w.send(now)
		return verdictNone
	}
	return verdictKeep
}

// loginFailed takes what an answer says about the new login, and reports whether
// the limit is reached. The client starts its login when it sees the number of the
// apply, so the first answer that names it starts the count and is no loss. The
// intervals start again there: the n-th loss then never comes before the client
// had n intervals.
func (w *watch) loginFailed(answer HeartbeatAnswer, now time.Time) bool {
	if w.loginWorked {
		return false
	}
	if answer.Apply != w.apply {
		return false
	}
	if answer.LoggedIn {
		w.loginWorked = true
		return false
	}
	if !w.loginCounting {
		w.loginCounting = true
		w.startInterval(now)
		return false
	}
	w.loginLosses++
	return w.loginLosses >= w.monitor.LossLimit
}

// intervalEnded counts a heartbeat that has no answer, or sends the next one.
func (w *watch) intervalEnded(now time.Time) verdict {
	if w.heartbeat == heartbeatAnswered {
		w.send(now)
		return verdictNone
	}
	w.losses++
	if w.losses >= w.monitor.LossLimit {
		return verdictLost
	}
	if w.heartbeat == heartbeatFailed {
		w.send(now)
		return verdictNone
	}
	w.startInterval(now)
	return verdictNone
}

// periodEnded sends the last heartbeat. While the login is undecided, or a
// heartbeat has no answer, it sends nothing: an early heartbeat would count
// against the client before its interval is over, and answered sends the last one.
func (w *watch) periodEnded(now time.Time) {
	if !w.loginWorked {
		return
	}
	if w.heartbeat != heartbeatAnswered {
		return
	}
	w.send(now)
}
