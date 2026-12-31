// Design: docs/architecture/ai-assistant.md -- multi-turn request ai chat overlay tests
// Related: model_ai_chat.go -- aiChatHistory and aiChatView implementation
// Related: register_view_ai.go -- ViewKeyAIChat registration and types

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/redact"
)

func typeChatText(t *testing.T, m Model, text string) Model {
	t.Helper()
	for _, r := range text {
		var msg tea.KeyPressMsg
		if r == ' ' {
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		} else {
			msg = tea.KeyPressMsg{Code: r, Text: string(r)}
		}
		updated, _ := m.Update(msg)
		next, ok := updated.(Model)
		require.True(t, ok, "Update must return Model")
		m = next
	}
	return m
}

func sendChatKey(t *testing.T, m Model, msg tea.KeyPressMsg) Model {
	t.Helper()
	updated, _ := m.Update(msg)
	next, ok := updated.(Model)
	require.True(t, ok, "Update must return Model")
	return next
}

func pumpAIChatTurn(t *testing.T, m Model) Model {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		updated, _ := m.Update(aiChatPollMsg{})
		next, ok := updated.(Model)
		require.True(t, ok, "Update must return Model")
		m = next
		view, isChat := m.activeView.(*aiChatView)
		require.True(t, isChat, "aiChatView must stay active when turn finishes")
		if !view.turnRunning {
			return m
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("aiChatView turn did not finish before timeout")
	return m
}

func waitForChatPendingConfirm(t *testing.T, m *Model) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		updated, _ := m.Update(aiChatPollMsg{})
		next, ok := updated.(Model)
		require.True(t, ok, "Update must return Model")
		*m = next
		if view, isChat := m.activeView.(*aiChatView); isChat && view.pendingConfirm != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for pending AI chat action confirmation")
}

// TestChatHistoryBoundAndEviction validates max-message and max-byte bounds,
// oldest-pair eviction, oversized single-turn retention, and copy safety.
//
// VALIDATES: Spec 2 Boundary Tests -- chat history limits (2..200 messages,
// 4096..524288 bytes) and oldest-turn eviction semantics.
// PREVENTS: unbounded chat memory growth, invalid bounds accepted silently, or
// callers mutating retained history through returned slices.
func TestChatHistoryBoundAndEviction(t *testing.T) {
	t.Run("boundary validation", func(t *testing.T) {
		cases := []struct {
			name        string
			maxMessages int
			maxBytes    int
			wantErr     bool
		}{
			{name: "messages below min", maxMessages: 1, maxBytes: DefaultAIChatMaxBytes, wantErr: true},
			{name: "messages at min", maxMessages: 2, maxBytes: DefaultAIChatMaxBytes, wantErr: false},
			{name: "messages at max", maxMessages: 200, maxBytes: DefaultAIChatMaxBytes, wantErr: false},
			{name: "messages above max", maxMessages: 201, maxBytes: DefaultAIChatMaxBytes, wantErr: true},
			{name: "bytes below min", maxMessages: DefaultAIChatMaxMessages, maxBytes: 4095, wantErr: true},
			{name: "bytes at min", maxMessages: DefaultAIChatMaxMessages, maxBytes: 4096, wantErr: false},
			{name: "bytes at max", maxMessages: DefaultAIChatMaxMessages, maxBytes: 524288, wantErr: false},
			{name: "bytes above max", maxMessages: DefaultAIChatMaxMessages, maxBytes: 524289, wantErr: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h, err := newAIChatHistory(tc.maxMessages, tc.maxBytes)
				if tc.wantErr {
					require.Error(t, err)
					assert.Nil(t, h)
					return
				}
				require.NoError(t, err)
				require.NotNil(t, h)
				assert.Equal(t, 0, h.len())
				assert.Equal(t, 0, h.bytes())
			})
		}
	})

	t.Run("oldest-pair eviction on message cap", func(t *testing.T) {
		h, err := newAIChatHistory(4, MinAIChatMaxBytes)
		require.NoError(t, err)

		assert.False(t, h.appendTurn("u1", "a1"))
		assert.False(t, h.appendTurn("u2", "a2"))
		assert.Equal(t, 4, h.len())
		assert.Equal(t, 8, h.bytes())

		assert.True(t, h.appendTurn("u3", "a3"))
		assert.Equal(t, 4, h.len())
		assert.Equal(t, []AIMessage{
			{Role: AIMessageRoleUser, Content: "u2"},
			{Role: AIMessageRoleAssistant, Content: "a2"},
			{Role: AIMessageRoleUser, Content: "u3"},
			{Role: AIMessageRoleAssistant, Content: "a3"},
		}, h.messages())
		assert.Equal(t, 8, h.bytes())
	})

	t.Run("oldest-pair eviction on byte cap and oversized single turn", func(t *testing.T) {
		h, err := newAIChatHistory(DefaultAIChatMaxMessages, MinAIChatMaxBytes)
		require.NoError(t, err)

		big := strings.Repeat("x", 2000)
		assert.False(t, h.appendTurn(big, "ok1"))
		assert.False(t, h.appendTurn(big, "ok2"))
		assert.Equal(t, 4, h.len())
		assert.Equal(t, 4006, h.bytes())

		// Third turn pushes bytes past 4096 and evicts turn 1.
		assert.True(t, h.appendTurn("u3", strings.Repeat("y", 200)))
		msgs := h.messages()
		require.Len(t, msgs, 4)
		assert.Equal(t, "ok2", msgs[1].Content)
		assert.Equal(t, "u3", msgs[2].Content)

		// A single oversized turn evicts all prior turns and is retained cleanly.
		huge := strings.Repeat("z", MinAIChatMaxBytes+500)
		assert.True(t, h.appendTurn(huge, "ack"))
		msgs = h.messages()
		require.Len(t, msgs, 2)
		assert.Equal(t, AIMessage{Role: AIMessageRoleUser, Content: huge}, msgs[0])
		assert.Equal(t, AIMessage{Role: AIMessageRoleAssistant, Content: "ack"}, msgs[1])
		assert.Equal(t, len(huge)+3, h.bytes())
	})

	t.Run("byte cap is inclusive", func(t *testing.T) {
		h, err := newAIChatHistory(DefaultAIChatMaxMessages, MinAIChatMaxBytes)
		require.NoError(t, err)

		half := strings.Repeat("x", MinAIChatMaxBytes/2)
		assert.False(t, h.appendTurn(half, half[1:]))
		assert.False(t, h.appendTurn("y", ""), "a history of exactly the cap keeps every turn")
		assert.Equal(t, MinAIChatMaxBytes, h.bytes())
		assert.Equal(t, 4, h.len())

		assert.True(t, h.appendTurn("z", ""), "one byte over the cap evicts the oldest turn")
		assert.Equal(t, 2, h.bytes())
		assert.Equal(t, 4, h.len())
	})

	t.Run("messages returns a detached copy", func(t *testing.T) {
		h, err := newAIChatHistory(DefaultAIChatMaxMessages, DefaultAIChatMaxBytes)
		require.NoError(t, err)
		require.False(t, h.appendTurn("orig-user", "orig-assistant"))

		snapshot := h.messages()
		snapshot[0].Content = "mutated"
		assert.Equal(t, "orig-user", h.messages()[0].Content)
	})
}

// TestChatOverlayKeyBindings validates key routing inside aiChatView:
// longest-prefix resolution, Ctrl+C cancel/clear without exiting, non-empty
// Ctrl+D forward delete, empty Ctrl+D and Esc exit, and pending [y/N] action
// confirmation approval/denial/redaction.
//
// VALIDATES: AC-1, AC-2 -- chat overlay key contracts and confirmation safety.
// PREVENTS: Ctrl+C quitting the editor, non-empty Ctrl+D closing the overlay,
// Enter/Esc approving actions, or leaked secrets in confirmation prompts.
func TestChatOverlayKeyBindings(t *testing.T) {
	t.Run("longest prefix view resolution", func(t *testing.T) {
		spec, ok := resolveView("request ai chat")
		require.True(t, ok, "ViewKeyAIChat must be registered via RegisterView")
		assert.Equal(t, ViewKeyAIChat, spec.key)

		spec, ok = resolveView("request ai prompt explain bgp")
		require.True(t, ok)
		assert.Equal(t, ViewKeyAI, spec.key)

		_, ok = resolveView("request ai chatter")
		assert.False(t, ok, "word boundary must prevent 'chatter' matching 'chat', and no view answers free text after request ai")

		spec, ok = resolveView("request ai prompt chat about bgp")
		require.True(t, ok)
		assert.Equal(t, ViewKeyAI, spec.key, "a prompt that starts with the word chat stays a prompt")
	})

	t.Run("ctrl+c clears idle input and does not exit", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup
		m.SetViewFactory(ViewKeyAIChat, AIChatFactory(func(_ context.Context, _ []AIMessage, _ string, _ AICandidateOps, _ func(AIEvent)) error {
			return nil
		}))

		require.NotNil(t, m.startAIChatView("request ai chat"))
		m = typeChatText(t, m, "hello world")
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

		view, isChat := m.activeView.(*aiChatView)
		require.True(t, isChat, "ctrl+c when idle must keep overlay open")
		assert.Empty(t, view.input, "ctrl+c when idle must clear input")
		assert.Equal(t, 0, view.cursor)
		assert.False(t, m.quitting, "ctrl+c must never quit the editor")
	})

	t.Run("non-empty ctrl+d deletes forward, empty ctrl+d exits", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup
		m.SetViewFactory(ViewKeyAIChat, AIChatFactory(func(_ context.Context, _ []AIMessage, _ string, _ AICandidateOps, _ func(AIEvent)) error {
			return nil
		}))

		require.NotNil(t, m.startAIChatView("request ai chat"))
		m = typeChatText(t, m, "abc")
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyHome})
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})

		view, isChat := m.activeView.(*aiChatView)
		require.True(t, isChat, "non-empty ctrl+d must not exit overlay")
		assert.Equal(t, "bc", string(view.input), "non-empty ctrl+d must forward-delete rune at cursor")

		// Clear remaining characters so input is empty, then Ctrl+D exits.
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		require.NotNil(t, m.activeView, "overlay stays open while last rune was deleted")
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
		assert.Nil(t, m.activeView, "empty ctrl+d must close overlay")
		assert.False(t, m.quitting, "empty ctrl+d must return to editor without quitting")
	})

	t.Run("ctrl+c cancels active streaming turn without closing overlay or losing history", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

		var turnCount atomic.Int32
		turn2Started := make(chan struct{})
		turn2Exited := make(chan struct{})
		m.SetViewFactory(ViewKeyAIChat, AIChatFactory(func(ctx context.Context, history []AIMessage, _ string, _ AICandidateOps, emit func(AIEvent)) error {
			n := turnCount.Add(1)
			if n == 1 {
				emit(AIEvent{Kind: AIEventTextDelta, Text: "first reply"})
				return nil
			}
			assert.Len(t, history, 2, "turn 2 must see turn 1 history")
			emit(AIEvent{Kind: AIEventTextDelta, Text: "partial..."})
			close(turn2Started)
			defer close(turn2Exited)
			<-ctx.Done()
			return ctx.Err()
		}))

		require.NotNil(t, m.startAIChatView("request ai chat"))
		m = typeChatText(t, m, "turn one")
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
		m = pumpAIChatTurn(t, m)

		m = typeChatText(t, m, "turn two")
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
		select {
		case <-turn2Started:
		case <-time.After(5 * time.Second):
			t.Fatal("turn 2 did not start")
		}

		m = sendChatKey(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		select {
		case <-turn2Exited:
		case <-time.After(5 * time.Second):
			t.Fatal("turn 2 did not cancel after ctrl+c")
		}

		m = pumpAIChatTurn(t, m)
		view, isChat := m.activeView.(*aiChatView)
		require.True(t, isChat, "ctrl+c during streaming must keep overlay open")
		assert.False(t, m.quitting, "ctrl+c must never quit the editor")
		assert.Equal(t, 2, view.history.len(), "canceled turn must leave prior history intact")
		assert.Contains(t, m.ViewportContent(), "first reply")
		assert.Contains(t, m.ViewportContent(), "[canceled]")

		m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
		assert.Nil(t, m.activeView, "esc must close overlay")
	})

	t.Run("pending confirmation approves on y and denies on n, esc, and enter", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

		const secretToken = "super-secret-chat-token-77"
		var (
			gotDenyN     bool
			gotDenyEsc   bool
			gotDenyEnter bool
			gotApproveY  bool
			errDenyN     error
			errDenyEsc   error
			errDenyEnter error
			errApproveY  error
		)
		m.SetViewFactory(ViewKeyAIChat, AIChatFactory(func(ctx context.Context, _ []AIMessage, _ string, ops AICandidateOps, _ func(AIEvent)) error {
			gotDenyN, errDenyN = ops.ConfirmAction(ctx, "request test token "+secretToken)
			gotDenyEsc, errDenyEsc = ops.ConfirmAction(ctx, "clear bgp peer edge1")
			gotDenyEnter, errDenyEnter = ops.ConfirmAction(ctx, "request reload")
			gotApproveY, errApproveY = ops.ConfirmAction(ctx, "request peer edge1 flush")
			return nil
		}))

		require.NotNil(t, m.startAIChatView("request ai chat"))
		m = typeChatText(t, m, "run checks")
		m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

		steps := []struct {
			key   tea.KeyPressMsg
			check func(vp string)
		}{
			{
				key: tea.KeyPressMsg{Code: 'n', Text: "n"},
				check: func(vp string) {
					assert.NotContains(t, vp, secretToken, "confirmation prompt leaked secret token")
					assert.Contains(t, vp, redact.Placeholder, "confirmation prompt must redact secret token")
				},
			},
			{key: tea.KeyPressMsg{Code: tea.KeyEsc}},
			{key: tea.KeyPressMsg{Code: tea.KeyEnter}},
			{key: tea.KeyPressMsg{Code: 'y', Text: "y"}},
		}
		for _, step := range steps {
			waitForChatPendingConfirm(t, &m)
			if step.check != nil {
				step.check(m.ViewportContent())
			}
			// Unrelated keys must be absorbed while confirmation is pending.
			m = sendChatKey(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
			view, isChat := m.activeView.(*aiChatView)
			require.True(t, isChat)
			require.NotNil(t, view.pendingConfirm, "unrelated key must not dismiss confirmation")

			m = sendChatKey(t, m, step.key)
		}

		m = pumpAIChatTurn(t, m)
		require.NoError(t, errDenyN)
		require.NoError(t, errDenyEsc)
		require.NoError(t, errDenyEnter)
		require.NoError(t, errApproveY)
		assert.False(t, gotDenyN, "'n' must deny")
		assert.False(t, gotDenyEsc, "esc must deny and must not exit overlay")
		assert.False(t, gotDenyEnter, "enter must deny")
		assert.True(t, gotApproveY, "'y' must approve")
		assert.NotNil(t, m.activeView, "esc during pending confirmation must not exit overlay")
	})
}

// TestRequestAIChatMultiTurnOverlay drives a real two-turn request ai chat
// conversation against a fake AIChatFactory, proves turn 2 receives turn 1's
// history, proves candidate.Set stages an edit without committing, proves Esc
// returns to the editor displaying pending show config diff, proves rendering
// fits the terminal width, and proves Model.Close joins active turn workers.
//
// VALIDATES: AC-1 -- end-to-end multi-turn chat overlay, history propagation,
// candidate staging, diff on exit, and clean shutdown.
// PREVENTS: lost conversation history across turns, auto-commit, overflowing
// alt-screen lines, or leaked goroutines on Model.Close.
func TestRequestAIChatMultiTurnOverlay(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() }) //nolint:errcheck // test cleanup

	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	m.width = altViewTerminalWidth
	m.height = 30

	var (
		turn2History []AIMessage
		setOut       string
		setErr       error
		workerCount  atomic.Int32
	)
	m.SetViewFactory(ViewKeyAIChat, AIChatFactory(func(ctx context.Context, history []AIMessage, prompt string, candidate AICandidateOps, emit func(AIEvent)) error {
		n := workerCount.Add(1)
		if n == 1 {
			emit(AIEvent{Kind: AIEventTextDelta, Text: "Current host is ready."})
			emit(AIEvent{Kind: AIEventDone})
			return nil
		}
		turn2History = history
		emit(AIEvent{Kind: AIEventToolStart, ToolName: "candidate_set"})
		setOut, setErr = candidate.Set(ctx, "system host chat-edge")
		emit(AIEvent{Kind: AIEventToolResult, ToolName: "candidate_set", Text: setOut})
		emit(AIEvent{Kind: AIEventTextDelta, Text: "Staged chat-edge for " + prompt})
		emit(AIEvent{Kind: AIEventDone})
		return nil
	}))

	spec, found := resolveView("request ai chat")
	require.True(t, found)
	cmd := spec.start(&m, "request ai chat")
	require.NotNil(t, cmd, "startAIChatView must schedule polling")

	// Turn 1
	m = typeChatText(t, m, "check host")
	m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pumpAIChatTurn(t, m)

	// Confirm rendered alt-view fits terminal width.
	assertAltViewFits(t, "ai-chat", m.View().Content)

	// Turn 2
	m = typeChatText(t, m, "rename it")
	m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pumpAIChatTurn(t, m)

	require.NoError(t, setErr)
	assert.Contains(t, setOut, "chat-edge")
	assert.Equal(t, []AIMessage{
		{Role: AIMessageRoleUser, Content: "check host"},
		{Role: AIMessageRoleAssistant, Content: "Current host is ready."},
	}, turn2History, "turn 2 must receive turn 1 user+assistant history")

	// Esc exits overlay and displays pending show config diff.
	m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	assert.Nil(t, m.activeView, "esc must exit overlay back to editor")
	vp := m.ViewportContent()
	assert.Contains(t, vp, "Current host is ready.")
	assert.Contains(t, vp, "[tool: candidate_set]")
	assert.Contains(t, vp, "Staged chat-edge for rename it")
	assert.Contains(t, vp, "show config diff")
	assert.Contains(t, vp, "chat-edge")

	onDisk, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, testValidBGPConfig, string(onDisk), "committed config must remain untouched")

	// Verify Model.Close cancels an active chat turn and joins the worker.
	orig := m
	started := make(chan struct{})
	var exited atomic.Bool
	m.SetViewFactory(ViewKeyAIChat, AIChatFactory(func(ctx context.Context, _ []AIMessage, _ string, _ AICandidateOps, _ func(AIEvent)) error {
		close(started)
		<-ctx.Done()
		time.Sleep(40 * time.Millisecond)
		exited.Store(true)
		return ctx.Err()
	}))
	require.NotNil(t, m.startAIChatView("request ai chat"))
	m = typeChatText(t, m, "hold open")
	m = sendChatKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("chat worker did not start")
	}

	require.NoError(t, orig.Close())
	assert.True(t, exited.Load(), "Model.Close returned before active AI chat worker exited")
}
