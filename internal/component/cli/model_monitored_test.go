package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/config/confirm"
)

// silentSession is a session whose client never answers. It loses a heartbeat each
// 20 ms, and the limit is far enough away for a test to look at the losses.
type silentSession struct{}

func (s silentSession) Admit(time.Duration) (confirm.Monitor, error) {
	return confirm.Monitor{Heartbeat: s, Interval: 20 * time.Millisecond, LossLimit: 255}, nil
}

func (silentSession) Exchange(ctx context.Context, _ uint64) (confirm.HeartbeatAnswer, error) {
	<-ctx.Done()
	return confirm.HeartbeatAnswer{}, ctx.Err()
}

// startMonitored commits a change of alice with `commit monitored 60` over session, and
// answers the model as Update would leave it.
func startMonitored(t *testing.T, f *windowFixture, session confirm.MonitoredSession) Model {
	t.Helper()
	alice := f.model(t, "alice")
	alice.editor.SetMonitoredSession(session)
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	result, err := alice.dispatchCommand("commit monitored 60")
	require.NoError(t, err)
	alice.applyResult(result)
	return *alice
}

func plainLines(m *Model) (feedback, help string) {
	line1, line2 := m.messageLines()
	return xansi.Strip(line1), xansi.Strip(line2)
}

// TestMessageLineShowsHeartbeat reads both message lines while a monitored commit is open.
//
// VALIDATES: spec-commit-monitored AC-9, in `ze ssh` and in `ze cli`: the state is on the
// first line when that line is free, and on the second when a question, an error or an
// answer holds the first, over a validation hint and under a completion hint. Losses wear
// the warning color. The line that names the mode does not change.
// PREVENTS: an error or an answer that the state pushes off the screen, and "Confirm
// within" for a commit that nobody has to confirm.
func TestMessageLineShowsHeartbeat(t *testing.T) {
	t.Run("ze ssh", func(t *testing.T) {
		f := newWindowFixture(t)
		m := startMonitored(t, f, &reachableSession{})
		m.width = 60
		rule := m.modeRule()
		const state = "s left, heartbeat ok"

		line1, line2 := plainLines(&m)
		assert.Contains(t, line1, "Monitored for 60s", "the answer to the command stays")
		assert.Contains(t, line2, state)

		notice, ok := m.pollDaemonWindow()
		assert.False(t, ok, "the poll takes nothing off the status line: %q", notice)
		assert.Equal(t, monitoredPollInterval, m.draftPollDelay())

		m.statusMessage = ""
		line1, line2 = plainLines(&m)
		assert.Contains(t, line1, "► Monitored commit: ")
		assert.Contains(t, line1, state)
		assert.LessOrEqual(t, xansi.StringWidth(line1), m.width)
		assert.NotContains(t, line2, "Monitored commit")

		m.err = errors.New("it did not work")
		m.validationErrors = []ConfigValidationError{{Line: 1, Message: "missing"}}
		line1, line2 = plainLines(&m)
		assert.Contains(t, line1, "it did not work")
		assert.Contains(t, line2, state, "over a validation hint")

		m.completionHint = "a completion hint"
		_, line2 = plainLines(&m)
		assert.Equal(t, "a completion hint", line2)
		m.completionHint = ""

		m.askQuestion(questionStop, "Continue?")
		line1, line2 = plainLines(&m)
		assert.Contains(t, line1, "Continue?")
		assert.Contains(t, line2, state)
		assert.Equal(t, rule, m.modeRule())

		bob := f.model(t, "bob")
		notice, ok = bob.pollDaemonWindow()
		require.True(t, ok)
		assert.Contains(t, notice, "A monitored commit by alice is pending: ")
		_, open := bob.monitoredView()
		assert.False(t, open)
	})

	t.Run("ze ssh losing", func(t *testing.T) {
		f := newWindowFixture(t)
		m := startMonitored(t, f, silentSession{})
		m.statusMessage = ""
		require.Eventually(t, func() bool {
			view, open := m.monitoredView()
			return open && view.losing
		}, 4*time.Second, 5*time.Millisecond)
		text, style, open := m.monitoredRow()
		require.True(t, open)
		assert.Contains(t, text, "heartbeat lost ")
		assert.Contains(t, text, " of 255")
		assert.Equal(t, warnStyle.Render("x"), style.Render("x"))
	})

	t.Run("ze cli", func(t *testing.T) {
		reading := HeartbeatReading{Apply: 7, LossLimit: 3}
		now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
		tracker := newRemoteConfirmTracker(t.Context(), nil, nil)
		tracker.heartbeat = func() HeartbeatReading { return reading }
		tracker.nowFn = func() time.Time { return now }
		push := func(payload remoteConfirmStreamPayload) {
			raw, err := json.Marshal(payload)
			require.NoError(t, err)
			tracker.mu.Lock()
			defer tracker.mu.Unlock()
			tracker.applyPayloadLocked(raw)
		}
		m := Model{remoteConfirm: tracker, statusMessage: "committed"}
		pending := remoteConfirmStreamPayload{
			Pending: true, RemainingSec: 42, Own: true, Monitored: true, Apply: 7,
			DeadlineUnix: now.Add(time.Hour).Unix(), // the clock of the router is an hour off
			Line:         "Monitored commit: 42s left, heartbeat lost 1 of 3",
		}
		push(pending)

		require.NotNil(t, m.handleRemoteConfirmCountdown(), "the next redraw is scheduled")
		assert.Equal(t, "committed", m.statusMessage)
		_, line2 := plainLines(&m)
		assert.Equal(t, "► Monitored commit: 42s left, heartbeat ok", line2)

		// Cut off: nothing arrives, and the client counts on.
		now = now.Add(2 * time.Second)
		reading.Losses = 2
		m.statusMessage = ""
		require.NotNil(t, m.handleRemoteConfirmCountdown())
		line1, _ := plainLines(&m)
		assert.Equal(t, "► Monitored commit: 40s left, heartbeat lost 2 of 3", line1)
		view, open := m.monitoredView()
		require.True(t, open)
		assert.True(t, view.losing)
		assert.True(t, view.startedHere)

		// A push for the same Apply during local loss still keeps ownership here.
		push(pending)
		view, open = m.monitoredView()
		require.True(t, open)
		assert.True(t, view.losing)
		assert.True(t, view.startedHere)

		// A new monitored commit on another session (Apply: 8) is NOT owned by this
		// session even if this session still holds stale Apply: 7 with Losses: 0.
		other := pending
		other.Apply = 8
		reading.Losses = 0
		push(other)
		view, open = m.monitoredView()
		require.True(t, open)
		assert.Equal(t, other.Line, view.line)
		assert.True(t, view.losing)
		assert.False(t, view.startedHere)

		reading.Losses = 2
		view, open = m.monitoredView()
		require.True(t, open)
		assert.Equal(t, other.Line, view.line)
		assert.True(t, view.losing)
		assert.False(t, view.startedHere)

		push(remoteConfirmStreamPayload{Line: contract.MonitoredLost(3)})
		assert.Nil(t, m.handleRemoteConfirmCountdown())
		assert.Equal(t, contract.MonitoredLost(3), m.statusMessage)
		_, open = m.monitoredView()
		assert.False(t, open)
	})
}

// TestMonitoredWindowMissedByTheStream opens the stream after the window has ended, as
// after a change that cut the session off before the answer to the command arrived.
//
// VALIDATES: AC-2 and AC-11 in `ze cli`: the outcome that the editor stream told stays.
// PREVENTS: "closed by another session" over "Connectivity lost".
func TestMonitoredWindowMissedByTheStream(t *testing.T) {
	tracker := newRemoteConfirmTracker(t.Context(), nil, nil)
	tracker.state = remoteConfirmState{pending: true}
	tracker.applyPayloadLocked([]byte(`{"pending":false}`))
	m := Model{remoteConfirm: tracker, statusMessage: contract.MonitoredLost(3), confirmTimerActive: true}
	assert.Nil(t, m.handleRemoteConfirmCountdown())
	assert.Equal(t, contract.MonitoredLost(3), m.statusMessage)
	assert.False(t, m.confirmTimerActive)
}

var (
	pressA   = tea.KeyPressMsg{Code: 'a', Text: "a"}
	pressY   = tea.KeyPressMsg{Code: 'y', Text: "y"}
	pressN   = tea.KeyPressMsg{Code: 'n', Text: "n"}
	pressEsc = tea.KeyPressMsg{Code: tea.KeyEscape}
)

// TestQuitQuestionDuringMonitoredCommit quits the session that started the open commit.
//
// VALIDATES: spec-commit-monitored AC-10: `a` runs `commit accept` and quits, `y` quits
// with the window open, every other key stays. A failed accept keeps the session. Leaving
// configuration mode asks nothing, and neither does another session of the same user.
// PREVENTS: an operator who leaves and never learns that the change was rolled back.
func TestQuitQuestionDuringMonitoredCommit(t *testing.T) {
	ask := func(t *testing.T) (*windowFixture, Model) {
		t.Helper()
		f := newWindowFixture(t)
		m := startMonitored(t, f, &reachableSession{})
		next, cmd := m.exitSession(false)
		asked := mustModel(t, next)
		assert.Nil(t, cmd)
		assert.False(t, asked.quitting)
		assert.Contains(t, asked.question, "A monitored commit has ")
		assert.Contains(t, asked.question, "Press a to keep the change and quit")
		return f, asked
	}

	t.Run("a accepts and quits", func(t *testing.T) {
		f, m := ask(t)
		m, cmd := pressKey(t, &m, pressA)
		require.NotNil(t, cmd)
		assert.False(t, m.quitting, "the accept has not answered yet")
		next, _ := m.Update(cmd())
		assert.True(t, mustModel(t, next).quitting)
		_, open := f.window.Status()
		assert.False(t, open)
		assert.Contains(t, f.active(t), "9.9.9.9")
	})

	t.Run("a failed accept stays", func(t *testing.T) {
		f, m := ask(t)
		m, cmd := pressKey(t, &m, pressA)
		require.NotNil(t, cmd)
		require.NoError(t, f.window.Abort("alice"))
		next, _ := m.Update(cmd())
		m = mustModel(t, next)
		assert.False(t, m.quitting)
		require.ErrorIs(t, m.err, confirm.ErrNoWindow)
	})

	t.Run("a after the end stays", func(t *testing.T) {
		f, m := ask(t)
		require.NoError(t, f.window.Abort("alice"))
		m, cmd := pressKey(t, &m, pressA)
		assert.Nil(t, cmd)
		assert.False(t, m.quitting)
		assert.Empty(t, m.question)
	})

	t.Run("y leaves the window open", func(t *testing.T) {
		f, m := ask(t)
		m, _ = pressKey(t, &m, pressY)
		assert.True(t, m.quitting)
		_, open := f.window.Status()
		assert.True(t, open)
	})

	for name, key := range map[string]tea.KeyPressMsg{"n": pressN, "escape": pressEsc} {
		t.Run(name+" stays", func(t *testing.T) {
			f, m := ask(t)
			m, cmd := pressKey(t, &m, key)
			assert.Nil(t, cmd)
			assert.False(t, m.quitting)
			assert.Empty(t, m.question)
			assert.False(t, m.confirmMonitored)
			_, open := f.window.Status()
			assert.True(t, open)
		})
	}

	t.Run("escape on an empty prompt asks the same", func(t *testing.T) {
		m := startMonitored(t, newWindowFixture(t), &reachableSession{})
		next, _ := m.decideExit(exitRequestEscape)
		assert.Contains(t, mustModel(t, next).question, "A monitored commit has ")
	})

	t.Run("leaving configuration mode asks nothing", func(t *testing.T) {
		m := startMonitored(t, newWindowFixture(t), &reachableSession{})
		m.mode = ModeConfig
		next, _ := m.exitSession(true)
		left := mustModel(t, next)
		assert.Empty(t, left.question)
		assert.Equal(t, ModeOperational, left.mode)
	})

	t.Run("another session of the user quits", func(t *testing.T) {
		f := newWindowFixture(t)
		startMonitored(t, f, &reachableSession{})
		second := f.model(t, "alice")
		view, open := second.monitoredView()
		require.True(t, open)
		assert.False(t, view.startedHere)
		next, _ := second.exitSession(false)
		assert.True(t, mustModel(t, next).quitting)
	})

	t.Run("narrow", func(t *testing.T) {
		_, m := ask(t)
		m.width, m.height = 40, 24
		rows := m.monitoredQuestionRows()
		require.Greater(t, len(rows), 2)
		for _, row := range rows {
			assert.LessOrEqual(t, xansi.StringWidth(row), m.width, row)
		}
		assert.Equal(t, "► "+m.question, strings.Join(strings.Fields(strings.Join(rows, " ")), " "), "no word is lost")
		assert.Equal(t, rows[len(rows)-1], xansi.Strip(m.feedbackLine()))
		assert.Len(t, m.messageRowsAbove(), len(rows)-1)
		assert.Equal(t, 24-bottomRows-(len(rows)-1), m.viewportHeight())
	})
}

// TestQuitQuestionInLocalClient asks the same question in `ze cli`, over the protocol.
//
// VALIDATES: AC-9 and AC-10 for the client that draws its own screen: a monitored commit
// opens the confirm stream, and `a` sends `commit accept` before the session ends.
// PREVENTS: a question that only the sessions of the daemon ask.
func TestQuitQuestionInLocalClient(t *testing.T) {
	backend := newRemoteViewsMockBackend()
	raw, err := json.Marshal(remoteConfirmStreamPayload{Pending: true, RemainingSec: 60, Own: true, Monitored: true, Apply: 1})
	require.NoError(t, err)
	backend.initialConf = raw
	sess, err := NewRemoteModelSession(t.Context(), openTestProtocolPair(t, backend), RemoteSessionOptions{
		Mode:           "operational",
		SchemaCacheDir: t.TempDir(),
		Heartbeat:      func() HeartbeatReading { return HeartbeatReading{Apply: 1, LossLimit: 3} },
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Close() })

	m := sess.Model()
	result, err := m.dispatchCommand("commit monitored 60")
	require.NoError(t, err)
	backend.awaitOpen(t, protocol.StreamKindConfirm)
	assert.Positive(t, result.startConfirmCountdown, "the state is redrawn each second")
	m.applyResult(result)

	next, _ := m.exitSession(false)
	m = mustModel(t, next)
	require.Contains(t, m.question, "A monitored commit has ")
	m, cmd := pressKey(t, &m, pressA)
	require.NotNil(t, cmd)
	next, _ = m.Update(cmd())
	assert.True(t, mustModel(t, next).quitting)
	backend.mu.Lock()
	defer backend.mu.Unlock()
	assert.Equal(t, "commit accept", backend.confirmActioned)
}

// TestQuitInAnotherLocalClientSessionDoesNotAsk verifies that a second `ze cli`
// session of the same user carrying an earlier Apply reading quits immediately
// without falsely claiming ownership of a newer monitored commit.
//
// VALIDATES: Apply matching on remoteConfirmTracker.monitoredView prevents false
// ownership across two `ze cli` sessions of the same user.
// PREVENTS: a stale HeartbeatReading (Losses: 0, older Apply) masking losses or
// triggering the quit prompt on another session.
func TestQuitInAnotherLocalClientSessionDoesNotAsk(t *testing.T) {
	backend := newRemoteViewsMockBackend()
	raw, err := json.Marshal(remoteConfirmStreamPayload{
		Pending: true, RemainingSec: 60, Own: true, Monitored: true, Apply: 2,
		Line: "Monitored commit: 60s left, heartbeat ok",
	})
	require.NoError(t, err)
	backend.initialConf = raw
	sess, err := NewRemoteModelSession(t.Context(), openTestProtocolPair(t, backend), RemoteSessionOptions{
		Mode:           "operational",
		SchemaCacheDir: t.TempDir(),
		Heartbeat:      func() HeartbeatReading { return HeartbeatReading{Apply: 1, LossLimit: 3} },
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Close() })

	m := sess.Model()
	require.NoError(t, sess.confirm.Open(t.Context(), 60, 0))
	backend.awaitOpen(t, protocol.StreamKindConfirm)
	view, open := m.monitoredView()
	require.True(t, open)
	assert.False(t, view.startedHere)

	next, _ := m.exitSession(false)
	assert.True(t, mustModel(t, next).quitting)
	assert.Empty(t, mustModel(t, next).question)
}

// monitoredHelloBackend is a daemon whose hello says that a monitored commit is open.
type monitoredHelloBackend struct{ *remoteViewsMockBackend }

func (b monitoredHelloBackend) Hello(ctx context.Context, req protocol.HelloRequest) (protocol.HelloResponse, error) {
	resp, err := b.remoteViewsMockBackend.Hello(ctx, req)
	resp.ConfirmMonitored = true
	return resp, err
}

// TestHelloOfAMonitoredCommit logs in while a monitored commit is open and the confirm
// stream does not open.
//
// VALIDATES: the reader of `confirm-monitored` in the hello answer (the spec's census).
// PREVENTS: "Confirm within" at a login into a monitored window.
func TestHelloOfAMonitoredCommit(t *testing.T) {
	backend := newRemoteViewsMockBackend()
	backend.confirmPending = true
	backend.confirmRemainSec = 42
	backend.rejectOpen[protocol.StreamKindConfirm] = errors.New("no stream")
	sess, err := NewRemoteModelSession(t.Context(), openTestProtocolPair(t, monitoredHelloBackend{backend}), RemoteSessionOptions{
		Mode:           "operational",
		SchemaCacheDir: t.TempDir(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Close() })
	m := sess.Model()
	assert.Equal(t, contract.MonitoredOpen(42), m.statusMessage)
}
