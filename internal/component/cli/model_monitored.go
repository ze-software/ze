// Design: docs/guide/config-editor.md -- Commit Monitored: what the operator sees, and the question when they quit
// Overview: model_render.go -- messageLines, which draws the state
// Related: model_keys.go -- decideExit, which asks the question
// Related: model_commit_window.go -- WindowWatch.started, the commit this session made
// Related: remote_views_streams.go -- remoteConfirmTracker, the same window seen from `ze cli`

package cli

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// monitoredPollInterval is how often a session that the daemon draws looks at its
// window while a monitored commit is open, so that each loss is on the screen within
// about a second.
const monitoredPollInterval = time.Second

// HeartbeatReading is what a client that draws its own screen knows of the heartbeats
// of its connection. Apply and LossLimit are 0 until a heartbeat has arrived.
type HeartbeatReading struct {
	Apply     uint64 // commit number carried by the last heartbeat
	Losses    uint8  // heartbeats in a row that did not arrive
	LossLimit uint8
}

// monitoredView is the open monitored commit of this session's user, as the message
// area and the quit question show it.
type monitoredView struct {
	line   string
	losing bool
	// startedHere says that this session made the commit, so its connection is the one
	// that is watched, and leaving it rolls the change back.
	startedHere bool
	secondsLeft int64
}

// monitoredView answers the open monitored commit that the message area shows, and
// false when there is none. A window whose end failed is no such view: its status says
// what failed and what to type, and takes the status line.
func (m Model) monitoredView() (monitoredView, bool) {
	if m.editor == nil {
		return m.remoteConfirm.monitoredView()
	}
	window := m.editor.daemonWindow()
	if window == nil {
		return monitoredView{}, false
	}
	status, open := window.Status()
	if !open {
		return monitoredView{}, false
	}
	if !status.Monitored {
		return monitoredView{}, false
	}
	viewer := m.editor.session.User
	if status.User != viewer {
		return monitoredView{}, false
	}
	if status.RevertFailed != nil {
		return monitoredView{}, false
	}
	if status.KeepFailed != nil {
		return monitoredView{}, false
	}
	started := m.windowWatch.started
	return monitoredView{
		line:        status.Line(viewer),
		losing:      status.Heartbeat.Losses > 0,
		startedHere: started != 0 && status.Heartbeat.Apply == started,
		secondsLeft: int64(status.Left().Round(time.Second) / time.Second),
	}, true
}

// monitoredView is Model.monitoredView for `ze cli`. The heartbeats reach the
// connection of the session that made the commit and no other, so `ze cli`
// compares reading.Apply with state.apply (matching `ze ssh`): only the session
// receiving heartbeats for the open commit counts losses locally (also while cut
// off) and asks on quit. Every other session of the same user reads the daemon's line.
func (c *remoteConfirmTracker) monitoredView() (monitoredView, bool) {
	if c == nil {
		return monitoredView{}, false
	}
	state := c.Snapshot()
	if !state.drawnAsMonitored() {
		return monitoredView{}, false
	}
	left := max(state.deadline.Sub(c.now()), 0)
	view := monitoredView{secondsLeft: int64(left.Round(time.Second) / time.Second)}
	reading := c.readHeartbeat()
	ownedHere := state.apply != 0 && reading.Apply == state.apply && reading.LossLimit > 0
	switch {
	case ownedHere:
		view.startedHere = true
		view.losing = reading.Losses > 0
		view.line = contract.MonitoredPending(view.secondsLeft, reading.Losses, reading.LossLimit)
	case state.line == "":
		view.line = contract.MonitoredOpen(view.secondsLeft)
	default:
		view.line = oneRow(state.line)
		view.losing = !strings.HasSuffix(view.line, contract.MonitoredHeartbeatOK)
	}
	return view, true
}

// monitoredRow renders the state for a message line, and false when there is none.
func (m Model) monitoredRow() (string, lipgloss.Style, bool) {
	view, open := m.monitoredView()
	if !open {
		return "", styleAsIs, false
	}
	style := successStyle
	if view.losing {
		style = warnStyle
	}
	var tb textbuf.Buffer
	return tb.Str("► ").Str(view.line).String(), style, true
}

// draftPollDelay is the wait until the next look at the shared draft and the window.
func (m Model) draftPollDelay() time.Duration {
	if _, open := m.monitoredView(); open {
		return monitoredPollInterval
	}
	return draftPollInterval
}

// quitSession ends the session. When this session started the open monitored commit,
// it asks first: the connection closes with the session, and Ze then rolls the change
// back with nobody there to see it.
func (m Model) quitSession() (tea.Model, tea.Cmd) {
	if view, open := m.monitoredView(); open {
		if view.startedHere {
			m.askQuestion(questionMonitoredQuit, contract.MonitoredQuit(view.secondsLeft))
			return m, nil
		}
	}
	return m.quitNow()
}

func (m Model) quitNow() (tea.Model, tea.Cmd) {
	m.autoSaveOnQuit()
	m.quitting = true
	return m, tea.Quit
}

// answerMonitoredQuit takes the key that answers the question of quitSession. Every key
// but `a` and `y` stays, Escape included. `a` also stays when the commit ended while the
// question waited: how it ended is then on the screen, and there is nothing to accept.
func (m Model) answerMonitoredQuit(key string) (tea.Model, tea.Cmd) {
	m.endQuestion()
	switch key {
	case "a", "A":
		view, open := m.monitoredView()
		if !open {
			return m, nil
		}
		if !view.startedHere {
			return m, nil
		}
		return m, m.acceptThenQuit()
	case "y", "Y":
		return m.quitNow()
	}
	return m, nil
}

// acceptThenQuit runs `commit accept` in its turn and quits once it has worked. An
// accept that fails keeps the session, with its error on the screen.
func (m Model) acceptThenQuit() tea.Cmd {
	accept := m.executeCommand(contract.CommitCommand(contract.CommitAccept))
	return func() tea.Msg {
		msg := accept()
		answer, ok := msg.(commandResultMsg)
		if !ok {
			return msg
		}
		answer.result.quit = true
		return answer
	}
}

// monitoredQuestionRows is the quit question wrapped at the width of the terminal, and
// nil while it does not wait. It has more words than a narrow row holds, and each of its
// keys must be readable. The last row is the feedback line, and the others are drawn
// above it.
func (m Model) monitoredQuestionRows() []string {
	// refuse-by-default: guards messageRowsAbove -- only this question takes more than its one row
	if !m.confirmMonitored {
		return nil
	}
	var tb textbuf.Buffer
	text := tb.Str("► ").Str(m.question).String()
	if m.width <= 0 {
		return []string{text}
	}
	return strings.Split(xansi.Wrap(text, m.width, ""), "\n")
}

// messageRowsAbove are the rows between the mode rule and the two message lines: the
// login warnings, then what does not fit on the feedback line. viewportHeight and View
// both count them.
func (m Model) messageRowsAbove() []string {
	rows := m.loginWarningLines()
	question := m.monitoredQuestionRows()
	if len(question) < 2 {
		return rows
	}
	for _, row := range question[:len(question)-1] {
		rows = append(rows, warnStyle.Render(row))
	}
	return rows
}
