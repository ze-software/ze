// Design: docs/guide/config-editor.md — an exit takes its turn behind the commands in flight.
// Related: model_keys.go, model.go, model_commands.go.

package cli

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// inFlightAnswer is the status the command in flight answers with. It is
// what overwrote the refusal's prompt before an exit waited for its turn.
const inFlightAnswer = "answer of the command in flight"

// exitBehindCommand is what the operator sees of an exit asked for while a
// command is in flight: the model just after the exit was asked for, and the
// model once that command answered and the exit took its turn, with the
// tea.Cmd the decided exit asked the runtime to run.
//
// heldAfterAnswer is whether the dispatch queue was busy once the command in
// flight answered and before the exit took its turn. The queue is shared by
// every copy of the Model (Model.dispatch is a pointer), so asked.dispatch
// read after this helper returns shows the queue after the exit was decided;
// the state is recorded when it is observed. With the command's turn ended,
// a busy queue there is the exit's own turn and nothing else.
type exitBehindCommand struct {
	asked           Model
	decided         Model
	cmd             tea.Cmd
	heldAfterAnswer bool
}

// askExitBehindCommand holds a dispatch turn as executeCommand does, sends
// key through Update, applies the held command's answer, then runs the
// exit's queued tea.Cmd and delivers its message. That is the order Bubble
// Tea delivers them in: the exit's tea.Cmd waits on the held turn, which
// ends when Update applies the answer.
func askExitBehindCommand(t *testing.T, m Model, key tea.KeyPressMsg) exitBehindCommand {
	t.Helper()
	_, done := m.dispatch.reserve()
	next, queued := m.Update(key)
	asked := mustModel(t, next)
	require.NotNil(t, queued, "an exit asked for behind a command in flight MUST queue its turn")

	next, _ = asked.Update(commandResultMsg{result: commandResult{statusMessage: inFlightAnswer}, turnDone: done})
	answered := mustModel(t, next)
	heldAfterAnswer := answered.dispatch.busy()
	msg := queued()
	turn, ok := msg.(exitTurnMsg)
	require.True(t, ok, "the queued exit MUST deliver its turn, got %T", msg)
	next, cmd := answered.Update(turn)
	return exitBehindCommand{asked: asked, decided: mustModel(t, next), cmd: cmd, heldAfterAnswer: heldAfterAnswer}
}

// exitQueueModel is an editor model whose session ends with the test, so a
// turn the test leaves waiting is released.
func exitQueueModel(t *testing.T) Model {
	t.Helper()
	m := newShellKeyEditorModel(t)
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// assertNothingDecided checks that the exit asked for behind a command in
// flight neither quit, nor asked, nor refused, and still held its own turn
// once that command answered.
func assertNothingDecided(t *testing.T, got exitBehindCommand) {
	t.Helper()
	assert.False(t, got.asked.quitting, "the exit MUST wait for the command in flight")
	assert.False(t, got.asked.confirmQuit, "no question is asked before the command in flight answers")
	assert.NotContains(t, got.asked.StatusMessage(), "Pending changes", "a command in flight is not a pending change")
	assert.True(t, got.heldAfterAnswer, "the exit holds its turn until it is decided")
}

// TestQuitTypedBehindCommandInFlightWaitsForItsTurn proves `quit` typed while
// a command is in flight is carried out after that command answers.
//
// VALIDATES: with a command in flight, `quit` is neither refused as "Pending
// changes" nor asked about at once; once the command answered, it quits when
// the editor holds no pending change, and otherwise draws the confirm prompt
// as the last thing on the message line.
// PREVENTS: `show ...` then `quit` pasted together leaving an invisible confirm
// prompt (the command's answer overwrote it) whose next key cancels or
// force-quits, as test/ui/web-discard-preserves-ssh.ci saw.
func TestQuitTypedBehindCommandInFlightWaitsForItsTurn(t *testing.T) {
	t.Run("no pending change quits", func(t *testing.T) {
		m := exitQueueModel(t)
		m.textInput.SetValue(cmdQuit)

		got := askExitBehindCommand(t, m, tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))

		assertNothingDecided(t, got)
		assert.Empty(t, got.asked.InputValue(), "the accepted quit leaves the prompt")
		assert.True(t, got.decided.quitting, "quit MUST end the session once the command answered")
		require.NotNil(t, got.cmd)
		_, isQuit := got.cmd().(tea.QuitMsg)
		assert.True(t, isQuit, "the decided quit MUST be tea.Quit")
		assert.False(t, got.decided.dispatch.busy(), "the exit's turn ends once it is decided")
	})

	t.Run("pending change draws the prompt last", func(t *testing.T) {
		m := exitQueueModel(t)
		require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
		m.textInput.SetValue(cmdQuit)

		got := askExitBehindCommand(t, m, tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))

		assertNothingDecided(t, got)
		assert.False(t, got.decided.quitting, "pending changes MUST be confirmed before quitting")
		assert.True(t, got.decided.confirmQuit, "pending changes MUST ask confirmation")
		assert.False(t, got.decided.confirmExitConfig, "quit asks to end the session")
		assert.Contains(t, got.decided.StatusMessage(), "type y to force quit")
		assert.Contains(t, got.decided.feedbackLine(), "Pending changes", "the prompt MUST be on screen")
		assert.Nil(t, got.cmd)
		assert.False(t, got.decided.dispatch.busy(), "the exit's turn ends once it is decided")
	})
}

// TestExitTypedInConfigBehindCommandInFlightWaitsForItsTurn proves `exit`
// typed in config mode while a command is in flight leaves config mode after
// that command answers.
//
// VALIDATES: with a command in flight, `exit` in config mode stays in config
// mode without asking; once the command answered, it moves to operational
// mode when nothing is pending, and otherwise asks to force the exit with
// the prompt on screen.
// PREVENTS: `exit` behind a command in flight refused as "Pending changes"
// with a prompt the command's answer then hid.
func TestExitTypedInConfigBehindCommandInFlightWaitsForItsTurn(t *testing.T) {
	t.Run("no pending change leaves config mode", func(t *testing.T) {
		m := exitQueueModel(t)
		m.textInput.SetValue(cmdExit)

		got := askExitBehindCommand(t, m, tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))

		assertNothingDecided(t, got)
		assert.Equal(t, ModeConfig, got.asked.Mode(), "config mode is left only once the command answered")
		assert.Equal(t, ModeOperational, got.decided.Mode(), "exit MUST leave config mode once the command answered")
		assert.False(t, got.decided.confirmQuit)
		assert.False(t, got.decided.quitting, "exit in config mode does not end the session")
		assert.False(t, got.decided.dispatch.busy(), "the exit's turn ends once it is decided")
	})

	t.Run("pending change draws the prompt last", func(t *testing.T) {
		m := exitQueueModel(t)
		require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
		m.textInput.SetValue(cmdExit)

		got := askExitBehindCommand(t, m, tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))

		assertNothingDecided(t, got)
		assert.Equal(t, ModeConfig, got.decided.Mode(), "must stay in config mode until confirmed")
		assert.True(t, got.decided.confirmQuit, "pending changes MUST ask confirmation")
		assert.True(t, got.decided.confirmExitConfig, "the confirmation is for leaving config mode")
		assert.Contains(t, got.decided.StatusMessage(), "type y to force exit")
		assert.Contains(t, got.decided.feedbackLine(), "Pending changes", "the prompt MUST be on screen")
		assert.False(t, got.decided.dispatch.busy(), "the exit's turn ends once it is decided")
	})
}

// TestEscapeBehindCommandInFlightAsksAfterItsAnswer proves Escape on an empty
// prompt while a command is in flight asks to quit after that command answers.
//
// VALIDATES: with a command in flight, Escape asks nothing at once; once the
// command answered, it asks "Quit?" when nothing is pending and warns of the
// pending changes otherwise, with the question on screen.
// PREVENTS: Escape behind a command in flight answered as "Pending changes"
// for a change that does not exist, in a prompt the command's answer hid.
func TestEscapeBehindCommandInFlightAsksAfterItsAnswer(t *testing.T) {
	t.Run("no pending change asks to quit", func(t *testing.T) {
		m := exitQueueModel(t)

		got := askExitBehindCommand(t, m, tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))

		assertNothingDecided(t, got)
		assert.True(t, got.decided.confirmQuit, "Escape MUST ask before quitting")
		assert.False(t, got.decided.quitting)
		assert.Contains(t, got.decided.feedbackLine(), "Quit?", "the question MUST be on screen")
		assert.False(t, got.decided.dispatch.busy(), "the exit's turn ends once it is decided")
	})

	t.Run("pending change warns", func(t *testing.T) {
		m := exitQueueModel(t)
		require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

		got := askExitBehindCommand(t, m, tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))

		assertNothingDecided(t, got)
		assert.True(t, got.decided.confirmQuit, "pending changes MUST ask confirmation")
		assert.False(t, got.decided.quitting)
		assert.Contains(t, got.decided.feedbackLine(), "Pending changes", "the warning MUST be on screen")
		assert.False(t, got.decided.dispatch.busy(), "the exit's turn ends once it is decided")
	})
}

// TestExitQueuedWhenSessionEndsIsDropped proves an exit waiting for its turn
// does nothing once the session is over.
//
// VALIDATES: the queued exit's tea.Cmd delivers no message after Close, as a
// queued command does (dispatchQueue.await).
// PREVENTS: an exit decided against an editor whose session already ended,
// or a turn that blocks forever when the program ends first.
func TestExitQueuedWhenSessionEndsIsDropped(t *testing.T) {
	// The test ends the session itself, so it takes the model whose session
	// it does not end in a cleanup.
	m := newShellKeyEditorModel(t)
	_, done := m.dispatch.reserve()
	t.Cleanup(done)
	m.textInput.SetValue(cmdQuit)

	next, queued := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	asked := mustModel(t, next)
	require.NotNil(t, queued, "an exit asked for behind a command in flight MUST queue its turn")
	require.NoError(t, asked.Close())

	assert.Nil(t, queued(), "an exit whose session ended MUST deliver nothing")
	assert.False(t, asked.quitting)
}

// laterAnswer and laterRefusal are what a command typed after the exit
// answers with, once the exit's question is already on screen.
const (
	laterAnswer  = "answer of the command typed after the exit"
	laterRefusal = "refusal of the command typed after the exit"
)

// questionBehindLaterCommand drives `quit` with a pending change behind a
// command in flight, a second command typed after the quit, the in-flight
// answer, the quit's turn, and then the second command's answer, built by
// later from the turn that command holds. It returns the model once that
// answer landed under the quit's question.
func questionBehindLaterCommand(t *testing.T, later func(turnDone func()) commandResultMsg) Model {
	t.Helper()
	m := exitQueueModel(t)
	require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	m.textInput.SetValue(cmdQuit)

	_, inFlightDone := m.dispatch.reserve()
	next, queued := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	asked := mustModel(t, next)
	require.NotNil(t, queued, "an exit asked for behind a command in flight MUST queue its turn")
	// The command typed after the quit takes the turn behind the quit's.
	_, laterDone := asked.dispatch.reserve()

	next, _ = asked.Update(commandResultMsg{result: commandResult{statusMessage: inFlightAnswer}, turnDone: inFlightDone})
	answered := mustModel(t, next)
	turn, ok := queued().(exitTurnMsg)
	require.True(t, ok, "the queued exit MUST deliver its turn")
	next, _ = answered.Update(turn)
	decided := mustModel(t, next)
	require.True(t, decided.confirmQuit, "pending changes MUST ask confirmation")
	require.Contains(t, decided.feedbackLine(), "type y to force quit")

	next, _ = decided.Update(later(laterDone))
	return mustModel(t, next)
}

// TestQuestionStaysDrawnOverAnswersTypedAfterTheExit proves the answer of a
// command typed after an exit leaves the exit's question on screen.
//
// VALIDATES: once `quit` asked "Pending changes ... type y to force quit",
// the status or the error of a command typed after it lands beneath the
// question: the feedback row still draws the question while confirmQuit
// waits, a cancelling key then shows that answer, and y still quits.
// PREVENTS: the later command's status (handleCommandResult wrote it over the
// question) or its error (feedbackLine drew it before the status) replacing
// the question while confirmQuit stayed set, so the next key answered a
// question the operator could no longer see.
func TestQuestionStaysDrawnOverAnswersTypedAfterTheExit(t *testing.T) {
	cases := []struct {
		name  string
		later func(turnDone func()) commandResultMsg
		shown string
	}{
		{
			name: "status",
			later: func(turnDone func()) commandResultMsg {
				return commandResultMsg{result: commandResult{statusMessage: laterAnswer}, turnDone: turnDone}
			},
			shown: laterAnswer,
		},
		{
			name: "error",
			later: func(turnDone func()) commandResultMsg {
				return commandResultMsg{err: errors.New(laterRefusal), turnDone: turnDone}
			},
			shown: laterRefusal,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name+" stays under the question", func(t *testing.T) {
			landed := questionBehindLaterCommand(t, tc.later)

			assert.True(t, landed.confirmQuit, "the question still waits for its answer")
			assert.Contains(t, landed.feedbackLine(), "type y to force quit", "the question MUST stay on screen")
			assert.NotContains(t, landed.feedbackLine(), tc.shown, "the later answer MUST NOT replace the question")
			assert.Contains(t, landed.StatusMessage(), "Pending changes")
			assert.False(t, landed.dispatch.busy(), "the later command's turn ends once its answer is applied")
		})

		t.Run(tc.name+" is shown once the question is cancelled", func(t *testing.T) {
			landed := questionBehindLaterCommand(t, tc.later)

			next, cmd := landed.Update(tea.KeyPressMsg(tea.Key{Code: 'n', Text: "n"}))
			cancelled := mustModel(t, next)

			assert.Nil(t, cmd)
			assert.False(t, cancelled.confirmQuit, "a key other than y cancels the question")
			assert.False(t, cancelled.quitting)
			assert.Contains(t, cancelled.feedbackLine(), tc.shown, "cancelling MUST show the answer that landed under the question")
			assert.NotContains(t, cancelled.feedbackLine(), "Pending changes")
		})

		t.Run(tc.name+" leaves y answering the question", func(t *testing.T) {
			landed := questionBehindLaterCommand(t, tc.later)

			next, cmd := landed.Update(tea.KeyPressMsg(tea.Key{Code: 'y', Text: "y"}))
			quit := mustModel(t, next)

			assert.True(t, quit.quitting, "y MUST answer the question drawn: force quit")
			require.NotNil(t, cmd)
			_, isQuit := cmd().(tea.QuitMsg)
			assert.True(t, isQuit, "the confirmed quit MUST be tea.Quit")
		})
	}
}

// TestStopQuestionStaysDrawnOverAnswerInFlight proves `stop` typed while a
// command is in flight keeps its question on screen when that command fails.
//
// VALIDATES: the stop question is asked at once and stays drawn over the
// error of the command that was in flight, and Escape then cancels it and
// shows that error.
// PREVENTS: the in-flight command's error drawn over "This will shut down the
// daemon. Continue? [y/N]" while confirmStop waited, so y stopped the daemon
// in answer to a question the operator could not see.
func TestStopQuestionStaysDrawnOverAnswerInFlight(t *testing.T) {
	m := exitQueueModel(t)
	m.SetCommandExecutor(func(string) (CommandOutput, error) { return CommandOutput{}, nil })
	m.textInput.SetValue(cmdStop)

	_, inFlightDone := m.dispatch.reserve()
	next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	asked := mustModel(t, next)
	require.True(t, asked.confirmStop, "stop MUST ask before it runs")

	next, _ = asked.Update(commandResultMsg{err: errors.New(laterRefusal), turnDone: inFlightDone})
	landed := mustModel(t, next)

	assert.True(t, landed.confirmStop, "the question still waits for its answer")
	assert.Contains(t, landed.feedbackLine(), "shut down the daemon", "the question MUST stay on screen")
	assert.NotContains(t, landed.feedbackLine(), laterRefusal, "the error MUST NOT replace the question")

	next, cmd := landed.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	cancelled := mustModel(t, next)
	assert.Nil(t, cmd)
	assert.False(t, cancelled.confirmStop, "Escape cancels the stop question")
	assert.Contains(t, cancelled.feedbackLine(), laterRefusal, "cancelling MUST show the error that landed under the question")
}

// TestQuitQuestionReplacesStopAskedWhileQuitWaits proves one question waits
// at a time: a `stop` asked while a queued `quit` waits for its turn is
// replaced by the quit's question when that turn comes.
//
// VALIDATES: once the quit's turn asks "Pending changes ... type y to force
// quit", confirmStop is cleared, the row draws the quit's question, and y
// answers it by quitting.
// PREVENTS: confirmStop left set under the quit's question, so the y that
// answered "force quit" stopped the daemon instead (the lifecycle arm reads
// confirmStop before confirmQuit).
func TestQuitQuestionReplacesStopAskedWhileQuitWaits(t *testing.T) {
	m := exitQueueModel(t)
	require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	m.SetCommandExecutor(func(string) (CommandOutput, error) { return CommandOutput{}, nil })
	m.textInput.SetValue(cmdQuit)

	_, inFlightDone := m.dispatch.reserve()
	next, queued := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	asked := mustModel(t, next)
	require.NotNil(t, queued, "an exit asked for behind a command in flight MUST queue its turn")

	asked.textInput.SetValue(cmdStop)
	next, _ = asked.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	stopAsked := mustModel(t, next)
	require.True(t, stopAsked.confirmStop, "stop asks at once")

	next, _ = stopAsked.Update(commandResultMsg{result: commandResult{statusMessage: inFlightAnswer}, turnDone: inFlightDone})
	answered := mustModel(t, next)
	turn, ok := queued().(exitTurnMsg)
	require.True(t, ok, "the queued exit MUST deliver its turn")
	next, _ = answered.Update(turn)
	decided := mustModel(t, next)

	assert.False(t, decided.confirmStop, "the stop question is replaced, not left armed")
	assert.True(t, decided.confirmQuit, "pending changes MUST ask confirmation")
	assert.Contains(t, decided.feedbackLine(), "type y to force quit", "the row draws the question y answers")

	next, cmd := decided.Update(tea.KeyPressMsg(tea.Key{Code: 'y', Text: "y"}))
	quit := mustModel(t, next)
	require.True(t, quit.quitting, "y MUST answer the question drawn: force quit, never stop")
	require.NotNil(t, cmd)
	_, isQuit := cmd().(tea.QuitMsg)
	assert.True(t, isQuit, "the confirmed quit MUST be tea.Quit")
}
