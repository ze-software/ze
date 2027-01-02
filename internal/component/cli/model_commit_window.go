// Design: docs/guide/config-editor.md -- Commit Confirmed: the daemon owns the window
// Overview: model_commands_commit.go -- cmdCommitRequest, the commit dispatcher
// Related: commit_window.go -- WindowCommit, the path the web editor shares
// Related: ../config/confirm/confirm.go -- the daemon's window worker

package cli

import (
	"errors"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// WindowWatch is what one editor remembers of the daemon window it last saw
// open, so its poll can say how the window ended. The SSH session editor
// keeps one per session; the web keeps one per user (WindowNotices). The zero
// value has seen no window open. Not safe for concurrent use.
type WindowWatch struct {
	open         bool
	timeouts     uint64
	trial        uint64 // the window's number, 0 when it ended while this was read
	revertFailed error  // latest observed daemon failure; cleared with the watch
	monitored    bool   // the window was a monitored one when it was last seen
	// started is the number of the monitored commit this session made
	// (confirm.HeartbeatStatus.Apply), 0 for none.
	started uint64
	// failing says that the window was last seen with an end that failed: its revert,
	// or the keep of a monitored commit.
	failing bool
}

// WindowNews is what one poll of the daemon window has to say to its viewer:
// the line to show, and whether the window ended, so the viewer's tree must
// be rebuilt over the configuration it left.
type WindowNews struct {
	Line  string
	Ended bool
}

// Poll looks at the daemon window for viewer. An open window answers its
// status line (AC-17): its owner and the seconds left, or that its deadline
// revert failed and what each user may do. A window this watch saw open and
// that is now gone answers how it ended (AC-14): its deadline reverted it, or
// another session closed it. False means there is nothing to say.
func (w *WindowWatch) Poll(window *confirm.Window, viewer string) (WindowNews, bool) {
	status, open := window.Status()
	if open {
		if !w.open {
			if watched := WatchWindow(window); watched != nil {
				*w = *watched
			}
		}
		w.revertFailed = status.RevertFailed
		w.monitored = status.Monitored
		w.failing = status.RevertFailed != nil || status.KeepFailed != nil
		return WindowNews{Line: status.Line(viewer)}, true
	}
	watched := *w
	// Clear even an uninitialized watch: Stop may have raced the previous
	// open Status read and prevented WatchWindow from setting open, while
	// that poll still retained Status.RevertFailed.
	*w = WindowWatch{}
	if !watched.open {
		return WindowNews{}, false
	}
	timeouts, err := window.Timeouts()
	if err != nil {
		return WindowNews{}, false
	}
	// A monitored window says itself how it ended.
	if end, found := window.Ended(); found {
		if end.Trial == watched.trial {
			return WindowNews{Line: end.Line, Ended: true}, true
		}
	}
	if timeouts > watched.timeouts {
		return WindowNews{Line: contract.CommitTimedOut, Ended: true}, true
	}
	if watched.monitored {
		return WindowNews{Line: contract.MonitoredClosedElsewhere, Ended: true}, true
	}
	return WindowNews{Line: contract.CommitClosedElsewhere, Ended: true}, true
}

// SetConfirmWindow gives a session editor the daemon's confirmed-commit
// window. The getter is read at each commit, so an editor built before the
// daemon finished starting still finds it. A nil getter, or a getter that
// answers nil, leaves the editor with no window.
func (e *Editor) SetConfirmWindow(window func() *confirm.Window) {
	e.confirmWindow = window
}

// SetMonitoredSession gives a session editor the connection that `commit monitored`
// watches. An editor whose client answers no heartbeat MUST get a nil interface, or
// no call at all: the command is then refused.
func (e *Editor) SetMonitoredSession(session confirm.MonitoredSession) {
	e.monitoredSession = session
}

// daemonWindow returns the daemon's window for a session editor, or nil.
func (e *Editor) daemonWindow() *confirm.Window {
	if e.session == nil {
		return nil
	}
	if e.confirmWindow == nil {
		return nil
	}
	return e.confirmWindow()
}

// RefreshCommittedView rebuilds the session view over the committed config,
// after the daemon's window reverted it: the user's pending changes replay
// over the restored config.
//
// For an editor that may create its configuration it also accepts a file that
// was created or removed since (ErrConfigCreated, ErrConfigRemoved), and ends
// a mix of changes started over both states (ErrConfigMixed): the next commit
// is made over the file as it is at this call. After such a refusal a
// caller MUST call it only once the operator accepted the file, and MUST draw
// the PendingReview it asks the operator to confirm after this call, so the
// review compares with the file that was accepted.
func (e *Editor) RefreshCommittedView() error {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock

	// An own commit that was published is no pending change to replay.
	if _, err := e.settle(guard); err != nil {
		return err
	}
	return e.acceptCommittedView(guard)
}

// windowCommit is this session's commit through the daemon's window.
func (m *Model) windowCommit(window *confirm.Window) WindowCommit {
	return WindowCommit{
		Window:     window,
		User:       m.editor.session.User,
		Store:      m.editor.store,
		ConfigPath: m.editor.originalPath,
		Session:    m.editor.monitoredSession,
	}
}

// cmdCommitWindowRequest runs a session commit subcommand against the daemon's
// window through WindowCommit, the path the web editor shares; the window
// decides who may commit while it is open (AC-17, AC-18).
func (m *Model) cmdCommitWindowRequest(window *confirm.Window, req contract.CommitRequest) (commandResult, error) {
	commit := m.windowCommit(window)
	switch req.Action {
	case contract.CommitNow:
		var result commandResult
		err := commit.Run(req, m.applySessionCommit(req, &result))
		return windowCommitAnswer(result, err)
	case contract.CommitMonitored:
		return m.cmdCommitMonitoredWindow(commit, req)
	case contract.CommitConfirmed:
		return m.cmdCommitConfirmedWindow(commit, req)
	case contract.CommitAccept:
		if err := commit.Run(req, nil); err != nil {
			return commandResult{}, err
		}
		return commandResult{
			statusMessage: contract.CommitAccepted,
			windowWatch:   &WindowWatch{},
			windowEnded:   true,
		}, nil
	case contract.CommitAbort:
		if err := commit.Run(req, nil); err != nil {
			return commandResult{}, err
		}
		result := m.windowReverted(contract.CommitAborted)
		result.windowWatch = &WindowWatch{}
		result.windowEnded = true
		return result, nil
	case contract.CommitVerify:
		return m.cmdCommitVerify()
	case contract.CommitActionUnspecified:
		panic("BUG: commit request carries no action")
	}
	panic("BUG: unknown commit action")
}

// cmdCommitConfirmedWindow runs `commit confirmed <seconds> [force]`: the
// window snapshots the running config, applies the commit, and counts down.
// An answer wrapping confirm.ErrDeadlineNotRecorded is a commit that applied
// with its window counting down, so it is answered as one, with the error as
// a warning naming what the owner may do.
func (m *Model) cmdCommitConfirmedWindow(commit WindowCommit, req contract.CommitRequest) (commandResult, error) {
	var result commandResult
	err := commit.Run(req, m.applySessionCommit(req, &result))
	if err != nil {
		if !errors.Is(err, confirm.ErrDeadlineNotRecorded) {
			return windowCommitAnswer(result, err)
		}
	}
	result.windowWatch = WatchWindow(commit.Window)
	var tb textbuf.Buffer
	tb.Str(result.statusMessage).Str(". ").Str(contract.ConfirmWithin(int64(req.Seconds)))
	if err != nil {
		AppendCommitWarnings(&tb, []string{err.Error()})
	}
	result.statusMessage = tb.String()
	return result, nil
}

// cmdCommitMonitoredWindow runs `commit monitored <seconds> [force]`, and answers
// with the interval and the loss limit that judge the commit. As for a confirmed
// commit, an end that the store did not record is a warning on a commit that applied.
func (m *Model) cmdCommitMonitoredWindow(commit WindowCommit, req contract.CommitRequest) (commandResult, error) {
	var result commandResult
	monitor, err := commit.RunMonitored(req, m.applySessionCommit(req, &result))
	if err != nil {
		if !errors.Is(err, confirm.ErrMonitoredDeadlineNotRecorded) {
			return windowCommitAnswer(result, err)
		}
	}
	result.windowWatch = WatchWindow(commit.Window)
	if result.windowWatch != nil {
		if status, open := commit.Window.Status(); open {
			result.windowWatch.monitored = status.Monitored
			result.windowWatch.started = status.Heartbeat.Apply
		}
	}
	period := time.Duration(req.Seconds) * time.Second
	var tb textbuf.Buffer
	tb.Str(result.statusMessage).Str(". ").Str(contract.MonitoredFor(period, monitor.Interval, monitor.LossLimit))
	if err != nil {
		AppendCommitWarnings(&tb, []string{err.Error()})
	}
	result.statusMessage = tb.String()
	return result, nil
}

// applySessionCommit is the Apply a window runs: the session commit, its
// status kept in result, and ErrCommitNotApplied when it did not happen.
func (m *Model) applySessionCommit(req contract.CommitRequest, result *commandResult) func() error {
	return func() error {
		answer, committed, err := m.runCommitSession(req)
		*result = answer
		if err != nil {
			return err
		}
		if !committed {
			return ErrCommitNotApplied
		}
		return nil
	}
}

// windowCommitAnswer turns a window's answer into the command's: a commit the
// session refused shows its own status, any other error is the answer.
func windowCommitAnswer(result commandResult, err error) (commandResult, error) {
	if errors.Is(err, ErrCommitNotApplied) {
		return result, nil
	}
	if err != nil {
		return commandResult{}, err
	}
	return result, nil
}

// WatchWindow is what an editor remembers when it sees the window open, so
// its poll can report the window's end; nil when the window has stopped.
func WatchWindow(window *confirm.Window) *WindowWatch {
	timeouts, err := window.Timeouts()
	// refuse-by-default: guards WindowWatch.Poll -- a stopped window is not watched, so its end is never reported
	if err != nil {
		return nil
	}
	return &WindowWatch{open: true, timeouts: timeouts, trial: window.Trial()}
}

// windowReverted rebuilds the view over the restored config and reports msg.
func (m *Model) windowReverted(msg string) commandResult {
	m.searchCache = ""
	if err := m.editor.RefreshCommittedView(); err != nil {
		var tb textbuf.Buffer
		msg = tb.Str(msg).Str(" (view not refreshed: ").Err(err).Byte(')').String()
	}
	return commandResult{statusMessage: msg, refreshConfig: true, revalidate: true}
}

// pollDaemonWindow is the draft poll's look at the daemon window
// (WindowWatch.Poll). A window that ended rebuilds the view over the
// configuration it left. It answers the status line, and false when there is
// nothing to say. How a window ended, and an end that failed, also become the
// outcome that is drawn over an error.
func (m *Model) pollDaemonWindow() (string, bool) {
	window := m.editor.daemonWindow()
	if window == nil {
		return "", false
	}
	wasFailing := m.windowWatch.failing
	news, ok := m.windowWatch.Poll(window, m.editor.session.User)
	if !ok {
		return "", false
	}
	if news.Ended {
		m.showWindowOutcome(m.windowReverted(news.Line).statusMessage)
		return m.windowOutcome, true
	}
	if m.windowWatch.failing {
		m.showWindowOutcome(news.Line)
		return m.windowOutcome, true
	}
	if wasFailing {
		m.windowOutcome = "" // Another commit replaced the window whose end failed.
	}
	// The message area draws the state of a monitored commit itself, so it takes no
	// command's answer off the status line.
	if _, drawn := m.monitoredView(); drawn {
		m.dropWindowCountdown()
		return "", false
	}
	m.windowCountdown = news.Line
	return news.Line, true
}

// showWindowOutcome puts line, which says how a window ended or that its end failed,
// on the first message line, over the error of a command. The error moves to the second
// line (outcomeCompanion) and stays in m.err, because it can also be newer than the
// outcome: a poll learns the end of a window up to two seconds late.
func (m *Model) showWindowOutcome(line string) {
	m.statusMessage = line
	m.windowOutcome = line
	m.windowCountdown = line // So that a later monitored commit takes it off the status line too.
}

// keepErrorUnderOutcome puts back commandErr, the error that was on the screen before
// a poll drew the configuration again, which clears it. It does so only while an
// outcome is shown: without one, an error would hide what the poll has to say.
func (m *Model) keepErrorUnderOutcome(commandErr error) {
	if m.windowOutcome != "" {
		m.err = commandErr
	}
}

// outcomeCompanion answers what the outcome of a window keeps off the first message
// line: an error, or the answer to a command. False means that there is none.
func (m Model) outcomeCompanion() (string, lipgloss.Style, bool) {
	if m.windowOutcome == "" {
		return "", styleAsIs, false
	}
	if m.question != "" {
		return "", styleAsIs, false
	}
	return m.answerRow()
}

// dropWindowCountdown takes the countdown of an earlier window off the status line,
// once the message area draws the state of the monitored commit that replaced it. A
// command's answer on that line stays.
func (m *Model) dropWindowCountdown() {
	if m.windowCountdown == "" {
		return
	}
	if m.statusMessage == m.windowCountdown {
		m.statusMessage = ""
	}
	m.windowCountdown = ""
}
