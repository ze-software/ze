// Related: model_commit_window.go -- showWindowOutcome, outcomeCompanion, dropWindowCountdown
// Related: remote_views_streams.go -- handleRemoteConfirmCountdown, the same for `ze cli`

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/confirm"
)

// cutOffSession is a session whose client is gone: no heartbeat gets an answer, and the
// third loss rolls the change back.
type cutOffSession struct{}

func (s cutOffSession) Admit(time.Duration) (confirm.Monitor, error) {
	return confirm.Monitor{Heartbeat: s, Interval: 200 * time.Millisecond, LossLimit: 3}, nil
}

func (cutOffSession) Exchange(ctx context.Context, _ uint64) (confirm.HeartbeatAnswer, error) {
	<-ctx.Done()
	return confirm.HeartbeatAnswer{}, ctx.Err()
}

// refusingRecorder is a store that saves the record of a window and never removes it.
type refusingRecorder struct{ memoryRecorder }

func (*refusingRecorder) Clear() error { return errors.New("the disk is read-only") }

// pushConfirm gives tracker one push of the confirm stream.
func pushConfirm(t *testing.T, tracker *remoteConfirmTracker, payload remoteConfirmStreamPayload) {
	t.Helper()
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.applyPayloadLocked(raw)
}

// TestWindowOutcomeOverAnEarlierError ends a commit window while the error of an earlier
// command is on the screen, in a session that the daemon draws.
//
// VALIDATES: spec-commit-monitored AC-2 and AC-9 in `ze ssh`, for a monitored and for a
// confirmed commit, over an error that is whole on the screen and over the configuration
// view: the outcome takes the first message line and the error the second. An error that
// comes later does not hide the outcome and is shown too. The next line that is entered
// takes the outcome off.
// PREVENTS: an operator whose change was rolled back and who reads only an old error.
func TestWindowOutcomeOverAnEarlierError(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		outcome       func(t *testing.T, window *confirm.Window) string
	}{
		{"monitored", "commit monitored 60", func(t *testing.T, window *confirm.Window) string {
			t.Helper()
			end, found := window.Ended()
			require.True(t, found)
			require.Contains(t, end.Line, "rolled back")
			return end.Line
		}},
		{"confirmed", "commit confirmed 1", func(*testing.T, *confirm.Window) string {
			return contract.CommitTimedOut
		}},
	} {
		for _, screen := range []struct {
			name, failure string
			config        bool
		}{
			{name: "error on the screen", failure: "the address is not valid\nfix: type another one"},
			{name: "configuration on the screen", failure: "the address is not valid", config: true},
		} {
			t.Run(tc.name+"/"+screen.name, func(t *testing.T) {
				f := newWindowFixture(t)
				alice := f.model(t, "alice")
				alice.editor.SetMonitoredSession(cutOffSession{})
				require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
				runLine(t, alice, tc.command)
				alice.showConfigContent()
				alice.setError(errors.New(screen.failure))
				require.Equal(t, screen.config, alice.showingConfig)
				line1, _ := plainLines(alice)
				require.Equal(t, "Error: the address is not valid", line1)

				require.Eventually(t, func() bool {
					_, open := f.window.Status()
					return !open
				}, 20*time.Second, 5*time.Millisecond)
				outcome := tc.outcome(t, f.window)
				m := *draftPoll(t, alice)
				line1, line2 := plainLines(&m)
				assert.Equal(t, "► "+outcome, line1)
				assert.Equal(t, "Error: the address is not valid", line2)
				assert.Equal(t, outcome, m.StatusMessage())
				assert.NotContains(t, f.active(t), "9.9.9.9")

				next, _ := m.handleCommandResult(commandResultMsg{err: errors.New("no such peer")})
				m = mustModel(t, next)
				line1, line2 = plainLines(&m)
				assert.Equal(t, "► "+outcome, line1)
				assert.Equal(t, "Error: no such peer", line2)

				next, _ = m.handleEnter()
				m = mustModel(t, next)
				next, _ = m.handleCommandResult(commandResultMsg{err: errors.New("no such group")})
				m = mustModel(t, next)
				line1, _ = plainLines(&m)
				assert.Equal(t, "Error: no such group", line1)
			})
		}
	}
}

// TestKeepThatFailedOverAnEarlierError lets the period of a monitored commit end well
// while the store refuses to make the change permanent, in a session that the daemon draws.
//
// VALIDATES: spec-commit-monitored AC-9 in `ze ssh`: what failed and what to type is on
// the first message line, and the error of an earlier command on the second.
// PREVENTS: a change that a restart rolls back, behind an old error.
func TestKeepThatFailedOverAnEarlierError(t *testing.T) {
	f := newWindowFixture(t)
	f.window = confirm.NewWindow(func([]byte) error { return nil }, &refusingRecorder{})
	t.Cleanup(f.window.Stop)
	alice := f.model(t, "alice")
	alice.editor.SetMonitoredSession(&reachableSession{})
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	runLine(t, alice, "commit monitored 1")
	alice.setError(errors.New("no such peer"))
	require.Eventually(t, func() bool {
		status, open := f.window.Status()
		return open && status.KeepFailed != nil
	}, 20*time.Second, 5*time.Millisecond)

	m := *draftPoll(t, alice)
	line1, line2 := plainLines(&m)
	assert.Contains(t, line1, "► Connectivity held, but the monitored commit by alice could not be made permanent")
	assert.Contains(t, line1, "Use 'commit accept' to keep this configuration")
	assert.Equal(t, "Error: no such peer", line2)
}

// TestWindowOutcomeOverAnEarlierErrorInLocalClient is the same for `ze cli`, which reads
// the end of a window from the confirm stream, or from the editor stream after a change
// that cut it off.
//
// VALIDATES: spec-commit-monitored AC-2 and AC-9 in `ze cli`.
// PREVENTS: an outcome that the error of an earlier command hides, and a newer error that
// the outcome hides.
func TestWindowOutcomeOverAnEarlierErrorInLocalClient(t *testing.T) {
	check := func(t *testing.T, m *Model, outcome string) {
		t.Helper()
		line1, line2 := plainLines(m)
		assert.Equal(t, "► "+outcome, line1)
		assert.Equal(t, "Error: no such peer", line2)
		assert.Equal(t, outcome, m.StatusMessage())
		m.setError(errors.New("no such group"))
		line1, line2 = plainLines(m)
		assert.Equal(t, "► "+outcome, line1)
		assert.Equal(t, "Error: no such group", line2)
	}
	for _, tc := range []struct {
		name, line, want string
		monitored        bool
	}{
		{"monitored, lost", contract.MonitoredLost(3), contract.MonitoredLost(3), true},
		{"monitored, kept", contract.MonitoredKept(time.Minute), contract.MonitoredKept(time.Minute), true},
		{"confirmed, timed out", contract.CommitTimedOut, contract.CommitTimedOut, false},
		{"closed with no reason", "", contract.CommitClosedElsewhere, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tracker := newRemoteConfirmTracker(t.Context(), nil, nil)
			pushConfirm(t, tracker, remoteConfirmStreamPayload{
				Pending: true, RemainingSec: 42, Own: true, Monitored: tc.monitored,
			})
			m := Model{remoteConfirm: tracker}
			m.setError(errors.New("no such peer"))
			require.NotNil(t, m.handleRemoteConfirmCountdown())
			pushConfirm(t, tracker, remoteConfirmStreamPayload{Line: tc.line})
			assert.Nil(t, m.handleRemoteConfirmCountdown())
			check(t, &m, tc.want)
		})
	}
	t.Run("told by the editor stream", func(t *testing.T) {
		m := Model{}
		m.setError(errors.New("no such peer"))
		next, _ := m.handleRemoteNewsResult(remoteNewsMsg{
			news:     remoteEditorNews{WindowEnd: contract.MonitoredLost(3)},
			turnDone: func() {},
		})
		m = mustModel(t, next)
		check(t, &m, contract.MonitoredLost(3))
	})
	t.Run("with a notice beside it", func(t *testing.T) {
		m := Model{}
		next, _ := m.handleRemoteNewsResult(remoteNewsMsg{
			news:     remoteEditorNews{WindowEnd: contract.CommitTimedOut, Notice: "bob took a change of yours"},
			turnDone: func() {},
		})
		m = mustModel(t, next)
		line1, line2 := plainLines(&m)
		assert.Equal(t, "► "+contract.CommitTimedOut, line1)
		assert.Equal(t, "► bob took a change of yours", line2)
	})
}

// TestOwnAcceptReplacesTheOutcome ends a window with a command while the screen says that
// its keep failed.
//
// VALIDATES: the answer of `commit accept` and of `commit abort` takes the first message
// line from the earlier outcome, in `ze ssh` and in `ze cli`. No other command does so.
// PREVENTS: "could not be made permanent" over "the configuration is saved permanently".
func TestOwnAcceptReplacesTheOutcome(t *testing.T) {
	for command, answer := range map[string]string{
		"commit accept": contract.CommitAccepted,
		"commit abort":  contract.CommitAborted,
	} {
		t.Run(command, func(t *testing.T) {
			f := newWindowFixture(t)
			alice := f.model(t, "alice")
			require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
			runLine(t, alice, "commit confirmed 60")
			alice.showWindowOutcome("an earlier outcome")
			result, err := alice.dispatchCommand(command)
			require.NoError(t, err)
			next, _ := alice.handleCommandResult(commandResultMsg{result: result})
			m := mustModel(t, next)
			line1, _ := plainLines(&m)
			assert.Equal(t, "► "+answer, line1)
			assert.Equal(t, answer, m.StatusMessage())
		})
	}

	t.Run("ze cli", func(t *testing.T) {
		sess, err := NewRemoteModelSession(t.Context(), openTestProtocolPair(t, newRemoteViewsMockBackend()), RemoteSessionOptions{
			Mode:           "operational",
			SchemaCacheDir: t.TempDir(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Close() })
		m := sess.Model()
		result, err := m.dispatchCommand("commit accept")
		require.NoError(t, err)
		assert.True(t, result.windowEnded)
	})

	for line, ends := range map[string]bool{
		"commit accept":             true,
		"top commit accept":         true,
		"  commit abort ":           true,
		"commit now":                false,
		"commit monitored 60 force": false,
		"commit confirmed 60":       false,
		"commit accept now":         false,
		"set system host commit":    false,
		"show":                      false,
		"":                          false,
	} {
		assert.Equal(t, ends, endsCommitWindow(line), "%q", line)
	}
}

// TestMonitoredCommitReplacesTheCountdown opens a monitored commit inside a confirmed one
// that another session of the same user counts down.
//
// VALIDATES: spec-commit-monitored AC-9: the message line shows the heartbeat and no more
// "Confirm within". The answer to a command stays on that line.
// PREVENTS: a countdown that stands still, over a commit that nobody has to confirm.
func TestMonitoredCommitReplacesTheCountdown(t *testing.T) {
	t.Run("ze ssh", func(t *testing.T) {
		f := newWindowFixture(t)
		alice, second := f.model(t, "alice"), f.model(t, "alice")
		alice.editor.SetMonitoredSession(&reachableSession{})
		require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
		runLine(t, alice, "commit confirmed 300")
		notice, ok := second.pollDaemonWindow()
		require.True(t, ok)
		require.Contains(t, notice, "Confirm within")
		second.statusMessage = notice // As handleDraftPoll does.
		answered := *second
		answered.statusMessage = "2 sessions"

		require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "8.8.8.8"))
		runLine(t, alice, "commit monitored 60 force")
		_, ok = second.pollDaemonWindow()
		assert.False(t, ok)
		line1, _ := plainLines(second)
		assert.Contains(t, line1, "► Monitored commit: ")

		_, ok = answered.pollDaemonWindow()
		assert.False(t, ok)
		line1, line2 := plainLines(&answered)
		assert.Equal(t, "► 2 sessions", line1)
		assert.Contains(t, line2, "► Monitored commit: ")
	})

	t.Run("ze cli", func(t *testing.T) {
		tracker := newRemoteConfirmTracker(t.Context(), nil, nil)
		tracker.heartbeat = func() HeartbeatReading { return HeartbeatReading{Apply: 1, LossLimit: 3} }
		pushConfirm(t, tracker, remoteConfirmStreamPayload{Pending: true, RemainingSec: 300, Own: true})
		m := Model{remoteConfirm: tracker}
		require.NotNil(t, m.handleRemoteConfirmCountdown())
		require.Contains(t, m.statusMessage, "Confirm within")
		answered := m
		answered.statusMessage = "2 sessions"

		pushConfirm(t, tracker, remoteConfirmStreamPayload{Pending: true, RemainingSec: 60, Own: true, Monitored: true, Apply: 1})
		require.NotNil(t, m.handleRemoteConfirmCountdown())
		line1, _ := plainLines(&m)
		assert.Contains(t, line1, "► Monitored commit: ")

		require.NotNil(t, answered.handleRemoteConfirmCountdown())
		line1, line2 := plainLines(&answered)
		assert.Equal(t, "► 2 sessions", line1)
		assert.Contains(t, line2, "► Monitored commit: ")
	})
}

// TestKeepThatFailedInLocalClient pushes that the store did not let Ze make a monitored
// commit permanent.
//
// VALIDATES: spec-commit-monitored AC-9 and AC-10 in `ze cli`: the first message line says
// what failed and what to type, over an earlier error. Leaving asks nothing, because no
// heartbeat decides the commit any more. A new monitored commit takes the line off.
// PREVENTS: "heartbeat ok" with 0 seconds left, for ever, over a commit that is stuck.
func TestKeepThatFailedInLocalClient(t *testing.T) {
	tracker := newRemoteConfirmTracker(t.Context(), nil, nil)
	tracker.heartbeat = func() HeartbeatReading { return HeartbeatReading{Apply: 1, LossLimit: 3} }
	failed := remoteConfirmStreamPayload{
		Pending: true, Own: true, Monitored: true, KeepFailed: true,
		Line: "Connectivity held, but the monitored commit by alice could not be made permanent: the disk is read-only.",
	}
	pushConfirm(t, tracker, failed)
	m := Model{remoteConfirm: tracker}
	m.setError(errors.New("no such peer"))
	require.NotNil(t, m.handleRemoteConfirmCountdown(), "the window is still open")
	line1, line2 := plainLines(&m)
	assert.Equal(t, "► "+failed.Line, line1)
	assert.Equal(t, "Error: no such peer", line2)
	next, _ := m.quitSession()
	assert.True(t, mustModel(t, next).quitting)

	pushConfirm(t, tracker, remoteConfirmStreamPayload{Pending: true, RemainingSec: 60, Own: true, Monitored: true, Apply: 1})
	require.NotNil(t, m.handleRemoteConfirmCountdown())
	line1, line2 = plainLines(&m)
	assert.Equal(t, "Error: no such peer", line1)
	assert.Contains(t, line2, "► Monitored commit: ")
	m.setError(nil)
	line1, _ = plainLines(&m)
	assert.Contains(t, line1, "► Monitored commit: ", "nothing is left of the earlier end")
	next, _ = m.quitSession()
	assert.Contains(t, mustModel(t, next).question, "A monitored commit has ")
}
