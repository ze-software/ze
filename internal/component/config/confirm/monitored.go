// Design: docs/guide/config-editor.md -- Commit Monitored: what keeps the change, and what reverts it
// Overview: confirm.go -- the one window, which a confirmed and a monitored commit share
// Detail: watch.go -- the counts behind each verdict
// Related: heartbeat.go -- the session that is watched
// Related: register_doctor_codes.go -- the code and the check of a window that cannot end

package confirm

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	// ErrMonitoredPending is ErrPending for a monitored window.
	ErrMonitoredPending = errors.New("a monitored commit is pending: use '" + contract.CommitCommand(contract.CommitAccept) +
		"' to keep it, '" + contract.CommitCommand(contract.CommitAbort) + "' to revert it, or '" +
		contract.CommitCommand(contract.CommitMonitored) + " " + contract.CommitForce +
		"' to add changes and start the period again")
	// ErrMonitoredDeadlineNotRecorded is ErrDeadlineNotRecorded for a monitored
	// commit: it applied, and its window watches it.
	ErrMonitoredDeadlineNotRecorded = errors.New("the monitored commit applied and Ze watches it, " +
		"but the store could not record the end of its period (a restart still reverts the commit): use '" +
		contract.CommitCommand(contract.CommitAccept) + "' to keep it or '" +
		contract.CommitCommand(contract.CommitAbort) + "' to revert it")
	// ErrMonitoredHalfApplied refuses everything but `commit abort` to the owner of a
	// monitored commit that a Ze defect stopped before it was complete. Such a window
	// is open only while its revert fails.
	ErrMonitoredHalfApplied = errors.New("a Ze defect stopped the monitored commit before it was complete, so it cannot be kept or changed, " +
		"and Ze could not roll it back yet: use '" + contract.CommitCommand(contract.CommitAbort) + "' to try the rollback again")
	// errMonitorIncomplete refuses a Monitor that Admit did not fill.
	errMonitorIncomplete = errors.New("BUG: a monitored commit needs a heartbeat, an interval and a loss limit")
)

// HeartbeatStatus is what the counts of a monitored window stand at. The zero
// value is a window that sends no heartbeat.
type HeartbeatStatus struct {
	Interval    time.Duration
	LossLimit   uint8
	Losses      uint8 // heartbeats in a row with no answer
	LoginWorked bool
	// Apply is the number of the watched commit, new for each one and never 0. A
	// session compares it to tell its own commit from a later one of another session.
	Apply uint64
}

// End is how a monitored window ended by itself, or by an abort. Trial is the
// number of that window (Window.Trial).
type End struct {
	Trial uint64
	Line  string
}

// valid refuses a Monitor that could not judge anything.
func (m Monitor) valid() error {
	if m.Heartbeat == nil {
		return errMonitorIncomplete
	}
	if m.Interval <= 0 {
		return errMonitorIncomplete
	}
	if m.LossLimit == 0 {
		return errMonitorIncomplete
	}
	return nil
}

// Monitored runs `commit monitored <seconds> [force]`. It is Confirmed with
// another end: the window keeps the change once a new login has worked and a
// heartbeat sent after the period is answered, and reverts it when monitor says
// that the operator was cut off. An answer wrapping ErrMonitoredDeadlineNotRecorded
// is a commit that applied with its window open.
//
// A commit whose apply meets a Ze defect is undone before the answer, which says
// whether that worked (tryMonitored).
func (w *Window) Monitored(user string, period time.Duration, force bool, monitor Monitor, commit Commit) error {
	if err := monitor.valid(); err != nil {
		return err
	}
	a := &attempt{period: period, monitor: &monitor, commit: commit}
	return w.do(func() error { return w.tryMonitored(user, force, a) })
}

// tryMonitored is try for a monitored commit, with a panic boundary of its own. A
// commit that fails leaves everything as it was, so an apply that a Ze defect stopped
// is reverted here and not at a deadline: the worker takes no other request before,
// so nothing can keep a part of the change. Called on the worker.
func (w *Window) tryMonitored(user string, force bool, a *attempt) (err error) {
	defer writeTask.Contain(describeWrite, func(p *taskguard.Panic) {
		if !a.unfinished {
			err = writeEndedByPanic(p)
			return
		}
		confirmLog.Info("monitored commit: a Ze defect stopped it before it was complete, going back to the previous configuration",
			"user", w.pending.User)
		w.deadlineRevert()
		err = halfAppliedAnswer(w.revertErr, p)
	})
	return w.try(user, force, a)
}

// armUndo makes p, whose rollback is already recorded, the open window of a monitored
// commit that is not complete. It has no timer and no heartbeat, because tryMonitored
// reverts it in the same request. Called on the worker.
func (w *Window) armUndo(p Pending) {
	w.forget()
	w.pending = &p
	w.monitored = true
	w.halfApplied = true
	w.ending = contract.MonitoredDefect
}

// restoreContained is restore for a monitored window. The worker also runs it outside
// any request, and the defect that stopped an apply can stop its revert too, so a
// panic reads as a failed revert, which is tried again. Called on the worker.
func (w *Window) restoreContained() (err error) {
	defer writeTask.Contain(describeWrite, func(p *taskguard.Panic) {
		command, _ := crashRecord(p)
		err = errors.New("an internal Ze defect stopped the revert, and '" + command + "' shows its record")
	})
	return w.restore()
}

// halfAppliedAnswer tells the operator what became of a monitored commit that the
// defect p stopped. revertFailed is why Ze could not go back, nil when it did.
func halfAppliedAnswer(revertFailed error, p *taskguard.Panic) error {
	command, record := crashRecord(p)
	if revertFailed == nil {
		return opererr.New("an internal Ze defect stopped this monitored commit before it was complete, so Ze rolled it back",
			"If the router does not behave as before, restart Ze: it starts from the configuration it went back to. Run the command below on the router and attach "+record+" to a bug report",
			command)
	}
	return opererr.Wrap(revertFailed, "an internal Ze defect stopped this monitored commit before it was complete, and Ze could not roll it back yet",
		"A part of the change can be in use until the rollback works. Ze tries it again by itself. '"+command+
			"' shows the record of the defect. The rollback failed",
		contract.CommitCommand(contract.CommitAbort))
}

// watchEvents are the channels the worker listens to while it watches a commit,
// each nil, so never ready, while it does not.
type watchEvents struct {
	reports  <-chan heartbeatReport
	interval <-chan time.Time
	end      <-chan time.Time
}

func (w *Window) watchEvents() watchEvents {
	if w.watch == nil {
		return watchEvents{}
	}
	return watchEvents{reports: w.watch.reports, interval: w.watch.interval.C, end: w.watch.endTimer.C}
}

// beginWatch watches the newest apply of the open window. Called on the worker.
func (w *Window) beginWatch(monitor Monitor, apply uint64, period time.Duration, end time.Time, loginWorked bool) {
	w.watch = startWatch(monitor, apply, period, end, loginWorked, w.watchDone)
	w.watchDone = w.watch.done
}

// endWatch stops the heartbeats, and answers the watch that was running, nil when
// none was. Called on the worker.
func (w *Window) endWatch() *watch {
	ended := w.watch
	if ended != nil {
		ended.stop()
	}
	w.watch = nil
	return ended
}

// resumeWatch goes on with a watch that a nested commit interrupted and did not
// replace, because that commit failed to apply. Its losses start at zero, and a
// login it had proven stays proven. nil resumes nothing. Called on the worker.
func (w *Window) resumeWatch(interrupted *watch) {
	if interrupted == nil {
		return
	}
	w.beginWatch(interrupted.monitor, interrupted.apply, interrupted.period, interrupted.end, interrupted.loginWorked)
	w.publish(time.Time{})
}

// heartbeatEnded takes the report of a heartbeat. Called on the worker.
func (w *Window) heartbeatEnded(report heartbeatReport) {
	w.judge(w.watch.answered(report, time.Now()))
}

// intervalEnded takes the end of an interval. A report that arrived with it goes
// first, so an answer that is already here is never counted as a loss. Called on
// the worker.
func (w *Window) intervalEnded() {
	watched := w.watch
	select {
	case report := <-watched.reports:
		w.heartbeatEnded(report)
	default:
	}
	if w.watch != watched {
		return // The report ended the window.
	}
	now := time.Now()
	if now.Before(watched.intervalEnd) {
		return // The report started a new interval.
	}
	w.judge(watched.intervalEnded(now))
}

// judge acts on a verdict. Once the watch has given one it is over, so a later
// answer changes nothing. Called on the worker.
func (w *Window) judge(v verdict) {
	watched := w.watch
	limit := watched.monitor.LossLimit
	lossTime := time.Duration(limit) * watched.monitor.Interval
	switch v {
	case verdictNone:
		w.publish(time.Time{})
	case verdictKeep:
		w.endWatch()
		w.ending = contract.MonitoredKept(watched.period)
		w.keep()
	case verdictLost:
		w.lose(contract.MonitoredLost(limit))
	case verdictLoginFailed:
		w.lose(contract.MonitoredLoginFailed(lossTime))
	case verdictClosed:
		w.lose(contract.MonitoredClosed)
	}
}

// lose reverts a monitored commit that cut its operator off. ending is the line
// that says why. Called on the worker.
func (w *Window) lose(ending string) {
	watched := w.endWatch()
	w.ending = ending
	confirmLog.Info("monitored commit: the operator was cut off, going back to the previous configuration",
		"user", w.pending.User, "losses", watched.losses, "login-losses", watched.loginLosses,
		"loss-limit", watched.monitor.LossLimit, "interval", watched.monitor.Interval, "reason", ending)
	w.deadlineRevert()
}

// keep makes a monitored commit permanent by removing its record. While the store
// refuses, the window stays open and the worker tries again with the waits of a
// failed revert: connectivity was proven, so nothing reverts it meanwhile. Called
// on the worker.
func (w *Window) keep() {
	err := w.record.Clear()
	if err == nil {
		confirmLog.Info("monitored commit kept: connectivity held until the end of its period", "user", w.pending.User)
		w.close()
		return
	}
	w.keepErr = err
	w.keepAttempts++
	retry := w.retryLater(w.keepAttempts)
	w.publish(retry)
	markStuck(w)
	confirmLog.Error("monitored commit: connectivity held, but the store did not remove the record of the commit, so a restart would revert it. Use 'commit accept' or 'commit abort' in a configuration session of this user",
		"user", w.pending.User, "attempt", w.keepAttempts, "attempts-max", w.retry.attemptsMax,
		"error", err, "code", CodeDoctorCommitStuck)
}

// commitKind names a commit in the messages about its window.
func commitKind(monitored bool) string {
	if monitored {
		return "monitored commit"
	}
	return "confirmed commit"
}

// Kind names the open window's commit: a confirmed or a monitored commit.
func (e *OtherUserError) Kind() string { return commitKind(e.Monitored) }

// monitoredLine is Status.Line for a monitored window whose revert did not fail.
func (s Status) monitoredLine(viewer string) string {
	var tb textbuf.Buffer
	if s.KeepFailed != nil {
		tb.Str("Connectivity held, but the monitored commit by ").Str(s.User).Str(" could not be made permanent: ").
			Err(s.KeepFailed).Str(". ")
		s.appendRetry(&tb)
		if viewer == s.User {
			return tb.Str("Use '").Str(contract.CommitCommand(contract.CommitAccept)).Str("' to keep this configuration or '").
				Str(contract.CommitCommand(contract.CommitAbort)).Str("' to revert it.").String()
		}
		return tb.Str("Commits are refused until it is permanent or ").Str(s.User).Str(" ends it.").String()
	}
	left := wholeSeconds(s.Left())
	if viewer == s.User {
		return contract.MonitoredPending(left, s.Heartbeat.Losses, s.Heartbeat.LossLimit)
	}
	return tb.Str("A monitored commit by ").Str(s.User).Str(" is pending: ").Int(left).Str("s left.").String()
}

// Ended answers how the last monitored window ended that no `commit accept` ended,
// and false when there was none since the daemon started. A caller MUST compare its
// Trial with the window it saw open. It does not wait for the worker.
func (w *Window) Ended() (End, bool) {
	ended := w.ended.Load()
	if ended == nil {
		return End{}, false
	}
	return *ended, true
}
