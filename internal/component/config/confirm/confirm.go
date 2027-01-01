// Design: docs/guide/config-editor.md -- Commit Confirmed: the daemon owns the window
// Related: ../storage/pointer.go -- the store keys the pending record sits beside

// Package confirm owns the daemon's confirmed-commit window: one window per
// daemon and config, which a `commit confirmed <seconds>` opens, `commit
// accept` closes, and `commit abort` or the deadline reverts. The window
// belongs to the user who opened it, not to a session, so it survives a
// dropped SSH connection and any session of that user may act on it.
package confirm

import (
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var confirmLog = slogutil.LoggerWithDesc("config.confirm", "Confirmed commit timer window management")

var (
	// ErrPending refuses the owner's `commit now [force]` and a plain nested
	// `commit confirmed <seconds>` while the owner's window is open (AC-18 a).
	ErrPending = errors.New("a confirmed commit is pending: use '" + contract.CommitCommand(contract.CommitAccept) +
		"' to keep it, '" + contract.CommitCommand(contract.CommitAbort) + "' to revert it, or '" +
		contract.CommitCommand(contract.CommitConfirmed) + " " + contract.CommitForce +
		"' to add changes and reset the countdown")
	// ErrNoWindow refuses `commit accept` and `commit abort` with no window open.
	ErrNoWindow = errors.New("no confirmed commit is pending")
	// ErrDeadlineNotRecorded answers a confirmed commit that applied, and
	// whose window is open and counting down, when the record could not be
	// saved again with the deadline the countdown started at. The record the
	// window saved before the apply is still in the store, so a restart still
	// reverts the commit; only its deadline is the one from before the apply.
	ErrDeadlineNotRecorded = errors.New("the confirmed commit applied and its countdown is running, " +
		"but the store could not record its new deadline (a restart still reverts the commit): use '" +
		contract.CommitCommand(contract.CommitAccept) + "' to keep it or '" +
		contract.CommitCommand(contract.CommitAbort) + "' to revert it")
	// ErrStopped answers every call once the window's worker has stopped.
	ErrStopped = errors.New("the confirmed-commit window is stopped")
	// ErrWriteKindUnspecified refuses a WriteOutside call that did not classify
	// the write. There is no default write kind.
	ErrWriteKindUnspecified = errors.New("BUG: WriteOutside called with unspecified write kind")
)

// WriteKind classifies a config write submitted to WriteOutside so a rescue
// gate can distinguish an edit from a full-text replacement or a fleet hub
// push. There is no default: WriteKindUnspecified is refused.
type WriteKind uint8

const (
	WriteKindUnspecified WriteKind = iota
	// WriteChange is an editor commit, rollback-in-editor, API config session,
	// update bgp config, or web source editor commit. Refused while Ze runs an
	// earlier configuration.
	WriteChange
	// WriteReplacement is a full-text replacement (rollback, import, restore,
	// or SSH upload). Allowed on stored configurations during rescue and
	// refused on explicit files.
	WriteReplacement
	// WriteHubPush is a push from the fleet hub. Allowed during rescue.
	WriteHubPush
)

func (k WriteKind) valid() bool {
	switch k {
	case WriteChange, WriteReplacement, WriteHubPush:
		return true
	case WriteKindUnspecified:
		return false
	default:
		return false
	}
}

// RescueGate decides whether a write of kind may run while Ze runs an earlier
// configuration. It returns nil to allow the write or a refusal error.
type RescueGate func(kind WriteKind) error

// rescueRefusal marks an operator error returned by a RescueGate so callers
// pass it through unchanged (RescueRefusal), matching storage.FreezeRefusal.
type rescueRefusal struct {
	refusal *opererr.Error
}

func (r *rescueRefusal) Error() string { return r.refusal.Error() }

func (r *rescueRefusal) Unwrap() error { return r.refusal }

// WrapRescueRefusal marks refusal as a rescue refusal so callers pass it on
// unchanged through RescueRefusal.
func WrapRescueRefusal(refusal *opererr.Error) error {
	if refusal == nil {
		return nil
	}
	return &rescueRefusal{refusal: refusal}
}

// RescueRefusal returns the operator error produced by a rescue gate, or
// (nil, false) when err carries none.
func RescueRefusal(err error) (*opererr.Error, bool) {
	marked, found := errors.AsType[*rescueRefusal](err)
	if !found {
		return nil, false
	}
	return marked.refusal, true
}

// OtherUserError refuses a user who does not own the open window (AC-18 b).
// Revert is the error of the window's last failed deadline revert, nil while
// it counts down. Monitored says that the window is a monitored one, and Keep is
// why the store did not let it end, nil when nothing stopped it. HalfApplied is
// Status.HalfApplied.
type OtherUserError struct {
	Owner       string
	Left        time.Duration
	Revert      error
	Monitored   bool
	Keep        error
	HalfApplied bool
}

func (e *OtherUserError) Error() string {
	var tb textbuf.Buffer
	if e.Revert != nil {
		failed := " passed its deadline and its revert failed ("
		if e.Monitored {
			failed = " was to be reverted and its revert failed ("
		}
		tb.Str("a ").Str(commitKind(e.Monitored)).Str(" by ").Str(e.Owner).Str(failed).
			Err(e.Revert).Str("): every other commit is refused until it reverts, or until ").Str(e.Owner).
			Str(" runs '").Str(contract.CommitCommand(contract.CommitAbort)).Str("' to retry the revert")
		if e.HalfApplied {
			return tb.String()
		}
		return tb.Str(" or '").Str(contract.CommitCommand(contract.CommitAccept)).Str("' to keep it").String()
	}
	if e.Keep != nil {
		return tb.Str("a monitored commit by ").Str(e.Owner).Str(" could not be made permanent (").
			Err(e.Keep).Str("): every other commit is refused until it is, or until ").Str(e.Owner).
			Str(" runs '").Str(contract.CommitCommand(contract.CommitAccept)).Str("' to keep it or '").
			Str(contract.CommitCommand(contract.CommitAbort)).Str("' to revert it").String()
	}
	end := " seconds left: wait for its deadline, or have "
	if e.Monitored {
		end = " seconds left: wait for its end, or have "
	}
	return tb.Str("a ").Str(commitKind(e.Monitored)).Str(" by ").Str(e.Owner).Str(" is pending with ").
		Int(wholeSeconds(e.Left)).
		Str(end).Str(e.Owner).
		Str(" run '").Str(contract.CommitCommand(contract.CommitAccept)).Str("' or '").
		Str(contract.CommitCommand(contract.CommitAbort)).Str("'").String()
}

// wholeSeconds rounds left to whole seconds, and a deadline already passed to
// zero: a countdown never shows a negative number.
func wholeSeconds(left time.Duration) int64 {
	if left > 0 {
		return int64(left.Round(time.Second) / time.Second)
	}
	return 0
}

// Pending is the persisted record of an open window: who opened it, when it
// reverts, and the config to restore, which is the config from before the
// FIRST unconfirmed commit of the window (AC-23).
type Pending struct {
	User     string
	Deadline time.Time
	Rollback []byte
}

// Commit is one commit the window runs on its worker, so a commit and a
// revert never interleave. Snapshot returns the config the daemon runs before
// Apply; it is called only when the commit opens a window. Apply writes and
// reloads the commit; an error leaves the window as it was.
type Commit struct {
	Snapshot func() ([]byte, error)
	Apply    func() error
}

// Reverter restores rollback as the daemon's config and reloads it.
type Reverter func(rollback []byte) error

// Recorder persists the pending record, so a daemon restarted during a window
// reverts at start (RecoverOnStart).
type Recorder interface {
	Save(p Pending) error
	Clear() error
}

// revertRetry bounds the retries of a failed deadline revert: the first
// retry waits first, each next one doubles the wait up to max, and after
// attemptsMax reverts in all the worker stops retrying and waits for the
// owner's abort or accept, or a restart, which reverts from the record.
type revertRetry struct {
	first       time.Duration
	max         time.Duration
	attemptsMax int
}

// defaultRevertRetry tries a failed revert eight times over about two minutes.
var defaultRevertRetry = revertRetry{first: time.Second, max: time.Minute, attemptsMax: 8}

// wait is the delay before the retry that follows the attempts-th failure.
func (r revertRetry) wait(attempts int) time.Duration {
	wait := r.first
	for range attempts - 1 {
		wait *= 2
		if wait >= r.max {
			return r.max
		}
	}
	return wait
}

// Window is the daemon's confirmed-commit window. NewWindow starts its one
// worker goroutine, which owns the state and the deadline timer and runs every
// request in order; Stop ends it. Safe for concurrent use: every method that
// changes the window hands its work to the worker and waits for the answer.
// Status and Timeouts never wait for the worker: they read what it published,
// because an editor polls them from its UI loop, and a worker busy reloading
// the daemon must not freeze, or wait on, that loop.
type Window struct {
	revert   Reverter
	record   Recorder
	retry    revertRetry
	requests chan func()
	quit     chan struct{}
	done     chan struct{}

	// Written by the worker, read by Status, Timeouts and Trial.
	shown    atomic.Pointer[Status]
	timeouts atomic.Uint64
	trial    atomic.Uint64
	ended    atomic.Pointer[End]

	// rescueGate is checked atomically on the worker at the start of Now,
	// Confirmed, and WriteOutside before any comparison or window check. An
	// atomic pointer lets an accepted reload clear the gate while running on
	// the worker without deadlocking.
	rescueGate atomic.Pointer[RescueGate]

	// Owned by the worker goroutine alone. trials counts the windows it began
	// to open, which is where trial comes from. revertErr and revertAttempts
	// describe the failed deadline reverts of the open window: while
	// revertErr is set, the timer, when set, is the next retry.
	pending        *Pending
	timer          *time.Timer
	revertErr      error
	revertAttempts int
	trials         uint64

	// The monitored mode, owned by the worker too. monitored stays set until
	// the window ends, also while its revert is tried again. watch is set only
	// while the heartbeats decide, and the window then has no timer of its own.
	// keepErr is set while the worker tries to remove the record of a change
	// that is to stay: the timer, when set, is the next try. ending is what an
	// editor reads once the window has ended by itself. applies numbers the
	// applies that were watched, and watchDone is closed once the newest watch
	// left its connection. halfApplied says that a Ze defect stopped the apply of a
	// monitored commit, so the window can only revert.
	monitored    bool
	halfApplied  bool
	watch        *watch
	watchDone    <-chan struct{}
	applies      uint64
	keepErr      error
	keepAttempts int
	ending       string
}

// attempt is one commit under trial. monitor is nil for a confirmed commit.
type attempt struct {
	period  time.Duration
	monitor *Monitor
	commit  Commit
	// unfinished reports that the apply met a Ze defect, so only a part of the
	// commit can be in use.
	unfinished bool
}

// Status is what an editor shows of an open window: its owner, and the
// deadline it reverts at. RevertFailed is the error of the last failed
// deadline revert, nil while the window counts down; Retry is when the worker
// tries the revert again, zero once its retries are spent. Monitored says that
// the window is a monitored one, which keeps the change at Deadline. KeepFailed is
// why it could not, and Retry is then the next try of that. HalfApplied says that a
// Ze defect stopped the monitored commit before it was complete, so nothing can
// keep it: the window only reverts.
type Status struct {
	User         string
	Deadline     time.Time
	RevertFailed error
	Retry        time.Time
	Monitored    bool
	KeepFailed   error
	HalfApplied  bool
	Heartbeat    HeartbeatStatus
}

// Left is the time until the window reverts, and zero once the deadline has
// passed.
func (s Status) Left() time.Duration {
	left := time.Until(s.Deadline)
	if left > 0 {
		return left
	}
	return 0
}

// Line is the status line an editor of viewer shows for the window: the
// owner's countdown, another user's notice, or, after a failed revert, what
// failed and what each user may do. While a revert is failing, every user but
// the owner stays refused, because a commit they made would be wiped by the
// revert that later succeeds; the owner may retry it with `commit abort` or
// keep the configuration with `commit accept`, which HalfApplied rules out.
func (s Status) Line(viewer string) string {
	var tb textbuf.Buffer
	if s.RevertFailed != nil {
		failed := "The deadline revert of the "
		if s.Monitored {
			failed = "The revert of the "
		}
		tb.Str(failed).Str(commitKind(s.Monitored)).Str(" by ").Str(s.User).Str(" failed: ").Err(s.RevertFailed).Str(". ")
		s.appendRetry(&tb)
		if viewer == s.User {
			tb.Str("Use '").Str(contract.CommitCommand(contract.CommitAbort)).Str("' to retry the revert")
			if s.HalfApplied {
				return tb.Str(". The commit is not complete, so it cannot be kept.").String()
			}
			return tb.Str(" or '").Str(contract.CommitCommand(contract.CommitAccept)).Str("' to keep this configuration.").String()
		}
		if s.HalfApplied {
			return tb.Str("Commits are refused until it reverts.").String()
		}
		return tb.Str("Commits are refused until it reverts or ").Str(s.User).Str(" accepts it.").String()
	}
	if s.Monitored {
		return s.monitoredLine(viewer)
	}
	if viewer == s.User {
		return contract.ConfirmWithin(wholeSeconds(s.Left()))
	}
	return tb.Str("A confirmed commit by ").Str(s.User).Str(" is pending: ").Int(wholeSeconds(s.Left())).Str("s left.").String()
}

// appendRetry says when the worker tries again what failed.
func (s Status) appendRetry(tb *textbuf.Buffer) {
	if s.Retry.IsZero() {
		tb.Str("No retry is left. ")
		return
	}
	tb.Str("Retrying in ").Int(wholeSeconds(time.Until(s.Retry))).Str("s. ")
}

// NewWindow starts the window's worker. The caller MUST call Stop.
func NewWindow(revert Reverter, record Recorder) *Window {
	return newWindow(revert, record, defaultRevertRetry)
}

// newWindow is NewWindow with the retry bounds of a failed revert.
func newWindow(revert Reverter, record Recorder, retry revertRetry) *Window {
	w := &Window{
		revert:   revert,
		record:   record,
		retry:    retry,
		requests: make(chan func()),
		quit:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	go w.run()
	return w
}

// SetRescueGate installs or clears the gate checked at the start of Now,
// Confirmed, and WriteOutside while Ze runs an earlier configuration. Safe for
// concurrent use, including from inside a write running on the worker.
func (w *Window) SetRescueGate(gate RescueGate) {
	if gate == nil {
		w.rescueGate.Store(nil)
		return
	}
	w.rescueGate.Store(&gate)
}

func (w *Window) checkRescue(kind WriteKind) error {
	gate := w.rescueGate.Load()
	if gate == nil {
		return nil
	}
	return (*gate)(kind)
}

// Stop ends the worker and waits for it. A window still open stays recorded,
// so the next start reverts it (AC-19). Calling Stop twice is safe.
func (w *Window) Stop() {
	select {
	case <-w.quit:
	default:
		close(w.quit)
	}
	<-w.done
	w.rescueGate.Store(nil)
}

// run is the worker. It loops until Stop: the loop has no other bound because
// the window lives as long as the daemon.
func (w *Window) run() {
	defer close(w.done)
	for {
		var deadline <-chan time.Time
		if w.timer != nil {
			deadline = w.timer.C
		}
		watched := w.watchEvents()
		select {
		case <-w.quit:
			w.stopTimer()
			w.endWatch()
			clearStuck(w)
			return
		case request := <-w.requests:
			request()
		case <-deadline:
			w.timer = nil
			if w.keepErr != nil {
				w.keep()
			} else {
				w.deadlineRevert()
			}
		case report := <-watched.reports:
			w.heartbeatEnded(report)
		case <-watched.interval:
			w.intervalEnded()
		case <-watched.end:
			w.watch.periodEnded(time.Now())
		}
	}
}

// deadlineRevert reverts a window whose deadline, or whose revert retry, is
// due, or a monitored one that lost its operator or is not complete. A failed
// revert keeps the window, its record and its refusals, and the worker retries it
// within w.retry; the failure is logged at each attempt and published in Status, so
// every editor shows it. Called on the worker.
func (w *Window) deadlineRevert() {
	monitored := w.monitored
	restore := w.restore
	if monitored {
		restore = w.restoreContained
	}
	err := restore()
	if err != nil {
		w.revertFailed(err)
		return
	}
	if monitored {
		confirmLog.Info("monitored commit: reverted to the previous configuration")
		return
	}
	w.timeouts.Add(1)
	confirmLog.Info("confirmed commit not accepted: reverted to the previous configuration")
}

// revertFailed keeps the window open after a revert that failed with err, and
// sets the next try. Called on the worker.
func (w *Window) revertFailed(err error) {
	w.revertErr = err
	w.revertAttempts++
	retry := w.retryLater(w.revertAttempts)
	w.publish(retry)
	markStuck(w)
	if retry.IsZero() {
		confirmLog.Error("the revert of a commit failed, and no retry is left: its owner must end it, or a restart reverts it. 'ze show doctor' names the command",
			"commit", commitKind(w.monitored), "user", w.pending.User, "attempts", w.revertAttempts, "error", err,
			"code", CodeDoctorCommitStuck)
		return
	}
	confirmLog.Error("the revert of a commit failed: retrying",
		"commit", commitKind(w.monitored), "user", w.pending.User, "attempt", w.revertAttempts,
		"retry-in", w.retry.wait(w.revertAttempts), "error", err, "code", CodeDoctorCommitStuck)
}

// retryLater sets the timer to the try that follows the attempts-th failure, and
// answers when that is: the zero time once the tries are spent, with no timer set.
// Called on the worker.
func (w *Window) retryLater(attempts int) time.Time {
	w.stopTimer()
	if attempts >= w.retry.attemptsMax {
		return time.Time{}
	}
	wait := w.retry.wait(attempts)
	w.timer = time.NewTimer(wait)
	return time.Now().Add(wait)
}

func (w *Window) stopTimer() {
	if w.timer == nil {
		return
	}
	w.timer.Stop()
	w.timer = nil
}

// publish shows the state of the open window to Status. retry is when the worker
// tries again what failed, zero when it does not. Called on the worker.
func (w *Window) publish(retry time.Time) {
	shown := Status{
		User:         w.pending.User,
		Deadline:     w.pending.Deadline,
		RevertFailed: w.revertErr,
		Retry:        retry,
		Monitored:    w.monitored,
		KeepFailed:   w.keepErr,
		HalfApplied:  w.halfApplied,
	}
	if w.watch != nil {
		shown.Heartbeat = HeartbeatStatus{
			Interval:    w.watch.monitor.Interval,
			LossLimit:   w.watch.monitor.LossLimit,
			Losses:      w.watch.losses,
			LoginWorked: w.watch.loginWorked,
			Apply:       w.watch.apply,
		}
	}
	w.shown.Store(&shown)
}

// do runs fn on the worker and returns its answer, or ErrStopped. The worker
// runs fn under the write boundary (panic_guard.go), so a Ze defect fn meets
// answers this caller with an error and never ends the daemon.
func (w *Window) do(fn func() error) error {
	answer := make(chan error, 1)
	select {
	case w.requests <- func() { answer <- w.write(fn) }:
		return <-answer
	case <-w.quit:
		return ErrStopped
	}
}

// refuse answers whether user may not act while a window is open: nil with no
// window, OtherUserError for anyone but the owner, and for the owner the error that
// names what they can do with the window they have.
func (w *Window) refuse(user string) error {
	if w.pending == nil {
		return nil
	}
	if w.pending.User != user {
		return w.otherUserError()
	}
	if w.halfApplied {
		return ErrMonitoredHalfApplied
	}
	if w.monitored {
		return ErrMonitoredPending
	}
	return ErrPending
}

// otherUserError is the refusal of anyone but the open window's owner. The
// window MUST be open.
func (w *Window) otherUserError() *OtherUserError {
	return &OtherUserError{
		Owner:       w.pending.User,
		Left:        time.Until(w.pending.Deadline),
		Revert:      w.revertErr,
		Monitored:   w.monitored,
		Keep:        w.keepErr,
		HalfApplied: w.halfApplied,
	}
}

// WriteOutside runs apply, a config write that no editor makes (an API
// config session, a data restore, a raw-source commit), on window's worker:
// checked first against any rescue gate using kind, then refused with
// OtherUserError while any window is open, whoever asks, because the window's
// revert would wipe the write. The worker runs one request at a time, so a
// second write that arrives while one is applying waits its turn and then
// applies on its own (owner decision 2026-10-12). A nil window, a daemon with
// no window, runs apply directly. There is no default kind:
// WriteKindUnspecified is refused with ErrWriteKindUnspecified.
func WriteOutside(window *Window, kind WriteKind, apply func() error) error {
	if !kind.valid() {
		return ErrWriteKindUnspecified
	}
	if window == nil {
		return apply()
	}
	return window.do(func() error {
		if err := window.checkRescue(kind); err != nil {
			return err
		}
		if window.pending != nil {
			return window.otherUserError()
		}
		return apply()
	})
}

// Now runs `commit now [force]`: refused during rescue or while any window is
// open (AC-18).
func (w *Window) Now(user string, commit Commit) error {
	return w.do(func() error {
		if err := w.checkRescue(WriteChange); err != nil {
			return err
		}
		if err := w.refuse(user); err != nil {
			return err
		}
		return commit.Apply()
	})
}

// Confirmed runs `commit confirmed <seconds> [force]`. Refused during rescue.
// With no window it snapshots the running config, applies, and opens a window
// for user. Inside the owner's window it is refused unless force, which
// applies, keeps the first rollback, and restarts the countdown at seconds,
// counted from when the new changes have applied (AC-23). An answer wrapping
// ErrDeadlineNotRecorded is a commit that applied with its window open.
func (w *Window) Confirmed(user string, seconds time.Duration, force bool, commit Commit) error {
	return w.do(func() error { return w.try(user, force, &attempt{period: seconds, commit: commit}) })
}

// try applies a under the window, which it opens or, with force, starts again.
// The newest commit decides how the window ends. Called on the worker.
func (w *Window) try(user string, force bool, a *attempt) error {
	if err := w.checkRescue(WriteChange); err != nil {
		return err
	}
	if w.pending == nil {
		return w.open(user, a)
	}
	if w.pending.User != user {
		return w.refuse(user)
	}
	if !force {
		return w.refuse(user)
	}
	if w.halfApplied {
		// A change on top of a part of another one could then be kept with it.
		return w.refuse(user)
	}
	previous := *w.pending
	next := previous
	next.Deadline = time.Now().Add(a.period)
	if err := w.record.Save(next); err != nil {
		return err
	}
	return w.applyArmed(next, a, func() error { return w.record.Save(previous) })
}

// open snapshots the running config and opens a window over commit. The
// record is saved BEFORE the commit applies, so no commit is ever applied
// with no revert behind it: a failed save applies nothing, and a daemon that
// dies during or after the apply boots the rollback (AC-19). The deadline
// that record carries is provisional: the countdown starts once the apply has
// completed (applyArmed). A commit that fails to apply clears the record
// again; one whose apply panics opens the window (applyArmed), and tryMonitored
// then reverts a monitored one. Called on the worker.
func (w *Window) open(user string, a *attempt) error {
	rollback, err := a.commit.Snapshot()
	if err != nil {
		return err
	}
	p := Pending{User: user, Deadline: time.Now().Add(a.period), Rollback: rollback}
	if err := w.record.Save(p); err != nil {
		return err
	}
	// Before the apply, so that the reload of this commit has the number of its window.
	w.trials++
	w.trial.Store(w.trials)
	err = w.applyArmed(p, a, w.record.Clear)
	if w.pending == nil {
		w.trial.Store(0)
	}
	return err
}

// applyArmed applies commit, whose window p is already recorded, and arms p
// once it applies. The countdown starts when Apply returns, never when the
// commit was asked for: validation and the reload can take as long as the
// summed plugin reload budgets, and that time is not taken from the
// operator's seconds. So a successful Apply sets p's deadline to seconds from
// now, saves the record again with it, and arms p. A save that fails then
// still arms p, because the commit has applied and must keep its revert: the
// record saved before the apply holds the rollback, so a restart still
// reverts, and the answer is ErrDeadlineNotRecorded followed, on the same
// line, by the save's error, so the operator learns the store refused a write.
//
// An Apply that panics may have applied part of the commit, and p is on
// disk, so p is armed on the way out as well, with the deadline recorded
// before the apply: its deadline, or the owner's abort, reverts what applied,
// as a restart would. That deadline is kept rather than restarted because the
// commit did not complete: a part-applied config is not what the operator
// asked for, so its revert comes no later than the one they agreed to, and
// arming needs no store write the unwinding panic could not report. Without
// the arm the part-applied commit would stay with no revert behind it, and
// the record left on disk would revert every later write at the next start.
//
// An error Apply returns leaves p unarmed, and unrecord puts back the record
// the window had before: a cleared record when the commit opened the window,
// the previous deadline when it was nested.
//
// Heartbeats count nothing during the apply, so the watch of an earlier commit of
// the window stops before it, and goes on when this commit did not apply. When the
// apply of a monitored commit panics, p is armed for its revert alone (armUndo) and
// not for its deadline, and tryMonitored reverts it in the same request. Called on
// the worker.
func (w *Window) applyArmed(p Pending, a *attempt, unrecord func() error) error {
	interrupted := w.endWatch()
	unwinding := true
	defer func() {
		if !unwinding {
			return
		}
		a.unfinished = true
		if a.monitor == nil {
			w.arm(p, a)
			return
		}
		w.armUndo(p)
	}()

	if err := a.commit.Apply(); err != nil {
		unwinding = false
		err = errors.Join(err, unrecord())
		w.resumeWatch(interrupted)
		return err
	}
	p.Deadline = time.Now().Add(a.period)
	recorded := w.record.Save(p)
	unwinding = false
	w.arm(p, a)
	if recorded != nil {
		if a.monitor != nil {
			return fmt.Errorf("%w: %w", ErrMonitoredDeadlineNotRecorded, recorded)
		}
		// Wrapped, never joined: errors.Join puts a newline between the two
		// texts, and the SSH and web editors print this answer as one warning
		// on their one status line. errors.Is still finds both.
		return fmt.Errorf("%w: %w", ErrDeadlineNotRecorded, recorded)
	}
	return nil
}

// arm makes p, whose rollback is already recorded, the open window. It sets the
// timer to its deadline, or, when a is monitored, starts the heartbeats, which then
// decide. A failed revert or keep of the previous commit is forgotten, because p
// has an end of its own. Called on the worker.
func (w *Window) arm(p Pending, a *attempt) {
	w.forget()
	w.pending = &p
	if a.monitor == nil {
		w.publish(time.Time{})
		w.timer = time.NewTimer(time.Until(p.Deadline))
		return
	}
	w.monitored = true
	w.applies++
	w.beginWatch(*a.monitor, w.applies, a.period, p.Deadline, false)
	w.publish(time.Time{})
}

// forget drops everything that belongs to the newest commit of the window: its
// timer, its heartbeats and what failed at its end. Called on the worker.
func (w *Window) forget() {
	w.stopTimer()
	w.endWatch()
	clearStuck(w)
	w.revertErr = nil
	w.revertAttempts = 0
	w.keepErr = nil
	w.keepAttempts = 0
	w.halfApplied = false
	w.monitored = false
	w.ending = ""
}

// Accept runs `commit accept`: the owner's open window closes and keeps what
// it applied; nothing else is applied (AC-24). A monitored commit that a Ze defect
// stopped before it was complete is refused: no command keeps a part of a change.
func (w *Window) Accept(user string) error {
	return w.do(func() error {
		if err := w.owned(user); err != nil {
			return err
		}
		if w.halfApplied {
			return w.refuse(user)
		}
		if err := w.record.Clear(); err != nil {
			return err
		}
		w.ending = "" // A person ended it, so it did not end by itself.
		w.close()
		return nil
	})
}

// Abort runs `commit abort`: the owner's open window reverts at once. When the
// revert fails, a window that would have kept the change must not do so any more:
// the worker tries the revert again, as after a loss.
func (w *Window) Abort(user string) error {
	return w.do(func() error {
		if err := w.owned(user); err != nil {
			return err
		}
		decidesItself := w.watch != nil
		if w.keepErr != nil {
			decidesItself = true
		}
		if !decidesItself {
			return w.restore()
		}
		w.endWatch()
		w.keepErr = nil
		w.ending = contract.CommitAborted
		// Set before the revert, so that one that panics is tried again too.
		w.publish(w.retryLater(1))
		err := w.restore()
		if err != nil {
			w.revertFailed(err)
		}
		return err
	})
}

// owned answers whether user may accept or abort. Called on the worker.
func (w *Window) owned(user string) error {
	if w.pending == nil {
		return ErrNoWindow
	}
	if w.pending.User != user {
		return w.refuse(user)
	}
	return nil
}

// restore reverts the open window to its rollback and closes it. A failed
// revert keeps the window and its record, so a restart still reverts.
func (w *Window) restore() error {
	if err := w.revert(w.pending.Rollback); err != nil {
		return err
	}
	if err := w.record.Clear(); err != nil {
		return err
	}
	w.close()
	return nil
}

// close forgets the open window. Called on the worker.
func (w *Window) close() {
	// Before the window is gone: an editor that sees no window asks how it ended.
	if w.ending != "" {
		w.ended.Store(&End{Trial: w.trial.Load(), Line: w.ending})
	}
	w.forget()
	w.pending = nil
	w.shown.Store(nil)
	w.trial.Store(0)
}

// Status reports the open window, and false when none is open or the worker
// has stopped. It does not wait for the worker.
func (w *Window) Status() (Status, bool) {
	select {
	case <-w.done:
		return Status{}, false
	default:
	}
	shown := w.shown.Load()
	if shown == nil {
		return Status{}, false
	}
	return *shown, true
}

// Timeouts counts the windows the deadline reverted, so an editor that saw a
// window open can tell, once it is gone, a timeout from an accept or an abort
// another session of the owner ran. It does not wait for the worker; a
// stopped worker answers ErrStopped.
func (w *Window) Timeouts() (uint64, error) {
	select {
	case <-w.done:
		return 0, ErrStopped
	default:
	}
	return w.timeouts.Load(), nil
}

// Trial numbers the open window, or answers 0 when none is open. Status shows a window once its
// first commit applied, and Trial has its number from before that apply until the window closed,
// so every commit of the window and the reload that reverts them read the same one. It does not
// wait for the worker.
func (w *Window) Trial() uint64 { return w.trial.Load() }

// RecoverOnStart reverts a window a stopped daemon left open (AC-19). It runs
// before the daemon reads its config, so the reverted config is the one that
// boots. A nil record reverts nothing and answers false.
func RecoverOnStart(p *Pending, revert Reverter, record Recorder) (bool, error) {
	if p == nil {
		return false, nil
	}
	if err := revert(p.Rollback); err != nil {
		return false, err
	}
	if err := record.Clear(); err != nil {
		return true, err
	}
	confirmLog.Info("reverted an unconfirmed commit left pending at shutdown", slog.String("user", p.User))
	return true, nil
}
