// Design: docs/architecture/ai-assistant.md -- streaming aiView, candidate marshaling, cancel, and Close tests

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

func pumpAIView(t *testing.T, m Model) Model {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for m.activeView != nil && time.Now().Before(deadline) {
		updated, _ := m.Update(aiPollMsg{})
		var ok bool
		m, ok = updated.(Model)
		require.True(t, ok, "Update must return Model")
		if m.activeView != nil {
			time.Sleep(5 * time.Millisecond)
		}
	}
	require.Nil(t, m.activeView, "aiView did not finish before timeout")
	return m
}

// TestAIViewStreamsAndStagesWithoutCommit verifies that aiView streams events,
// marshals candidate mutations onto Bubble Tea Update, refuses non-set/delete
// verbs like commit, masks secret leaves, appends show config diff with a
// commit reminder, and leaves the committed config file untouched.
//
// VALIDATES: AC-5 -- streaming aiView, candidate staging, secret masking, and
// strict staging-only invariant.
// PREVENTS: auto-commit, unmasked secrets in confirmations or diffs, or
// worker goroutines mutating Editor directly.
func TestAIViewStreamsAndStagesWithoutCommit(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() }) //nolint:errcheck // test cleanup

	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

	const secretValue = "hunter2-ai-view-secret-99"
	var (
		setCommitErr    error
		delCommitErr    error
		setHostOut      string
		setHostErr      error
		setSecretOut    string
		setSecretErr    error
		validateOut     string
		validateErr     error
		diffOut         string
		diffErr         error
		workerCompleted atomic.Bool
	)

	m.SetViewFactory(ViewKeyAI, AIFactory(func(ctx context.Context, prompt string, candidate AICandidateOps, emit func(AIEvent)) error {
		if !strings.Contains(prompt, "configure ai-edge") {
			t.Errorf("unexpected prompt %q", prompt)
		}

		_, setCommitErr = candidate.Set(ctx, "commit")
		_, delCommitErr = candidate.Delete(ctx, "commit")

		emit(AIEvent{Kind: AIEventToolStart, ToolName: "candidate_set"})
		setHostOut, setHostErr = candidate.Set(ctx, "system host ai-edge")
		setSecretOut, setSecretErr = candidate.Set(ctx, "system authentication user alice plaintext-password "+secretValue)
		emit(AIEvent{Kind: AIEventToolResult, ToolName: "candidate_set", Text: "staged"})

		emit(AIEvent{Kind: AIEventToolStart, ToolName: "candidate_validate"})
		validateOut, validateErr = candidate.Validate(ctx)
		emit(AIEvent{Kind: AIEventToolResult, ToolName: "candidate_validate", Text: validateOut})

		emit(AIEvent{Kind: AIEventToolStart, ToolName: "candidate_diff"})
		diffOut, diffErr = candidate.Diff(ctx)
		emit(AIEvent{Kind: AIEventToolResult, ToolName: "candidate_diff", Text: diffOut})

		emit(AIEvent{Kind: AIEventTextDelta, Text: "Staged ai-edge safely."})
		emit(AIEvent{Kind: AIEventDone})
		workerCompleted.Store(true)
		return nil
	}))

	spec, found := resolveView("request ai prompt configure ai-edge")
	require.True(t, found, "ViewKeyAI must be registered via RegisterView")
	cmd := spec.start(&m, "request ai prompt configure ai-edge")
	require.NotNil(t, cmd, "startAIView must schedule poll tick")

	m = pumpAIView(t, m)
	require.True(t, workerCompleted.Load(), "worker did not finish")

	require.Error(t, setCommitErr, "candidate.Set must refuse commit")
	require.Error(t, delCommitErr, "candidate.Delete must refuse commit")
	require.NoError(t, setHostErr)
	require.Contains(t, setHostOut, "ai-edge")
	require.NoError(t, setSecretErr)
	assert.NotContains(t, setSecretOut, secretValue, "candidate.Set confirmation leaked secret")
	assert.Contains(t, setSecretOut, redact.Placeholder, "candidate.Set confirmation must mask secret")
	require.NoError(t, validateErr)
	require.NotEmpty(t, validateOut)
	require.NoError(t, diffErr)
	assert.NotContains(t, diffOut, secretValue, "candidate.Diff leaked secret")
	assert.Contains(t, diffOut, "ai-edge")

	vp := m.ViewportContent()
	assert.Contains(t, vp, "Staged ai-edge safely.")
	assert.Contains(t, vp, "[tool: candidate_set]")
	assert.Contains(t, vp, "show config diff")
	assert.Contains(t, vp, "commit")
	assert.Contains(t, vp, "commit confirmed")
	assert.Contains(t, vp, "ai-edge")
	assert.NotContains(t, vp, secretValue, "viewport transcript leaked secret")

	onDisk, err := os.ReadFile(configPath)
	require.NoError(t, err)
	assert.Equal(t, testValidBGPConfig, string(onDisk), "running/committed config file must stay unchanged (no auto-commit)")
}

// TestAIViewCtrlCCancelsWithoutQuitting verifies that pressing Ctrl+C during
// an active AI turn cancels only that turn, exits the worker cleanly, clears
// activeView, and keeps the editor open.
//
// VALIDATES: AC-5 -- Ctrl+C cancels active AI turn without quitting the editor.
// PREVENTS: Ctrl+C terminating the CLI session or leaking a blocked AI worker.
func TestAIViewCtrlCCancelsWithoutQuitting(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfig), 0o600))

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() }) //nolint:errcheck // test cleanup

	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

	started := make(chan struct{})
	exited := make(chan struct{})
	m.SetViewFactory(ViewKeyAI, AIFactory(func(ctx context.Context, _ string, _ AICandidateOps, _ func(AIEvent)) error {
		close(started)
		defer close(exited)
		<-ctx.Done()
		return ctx.Err()
	}))

	cmd := m.startAIView("request ai prompt wait forever")
	require.NotNil(t, cmd)

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("AI worker did not start")
	}

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	var ok bool
	m, ok = updated.(Model)
	require.True(t, ok, "Update must return Model")

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("AI worker did not exit after Ctrl+C")
	}

	m = pumpAIView(t, m)
	assert.False(t, m.quitting, "Ctrl+C must not quit the editor")
	assert.Nil(t, m.activeView)
	assert.Equal(t, "AI turn canceled", m.statusMessage)
	assert.Contains(t, m.ViewportContent(), "[canceled]")
}

// TestAIViewCloseJoinsWorker verifies that calling Close on an earlier value
// copy of Model cancels the active AI worker and blocks until it exits.
//
// VALIDATES: dispatchQueue.workers WaitGroup joins active AI workers in Close.
// PREVENTS: Model.Close releasing the editor or store while an AI worker runs.
func TestAIViewCloseJoinsWorker(t *testing.T) {
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	orig := m

	started := make(chan struct{})
	var workerExited atomic.Bool
	m.SetViewFactory(ViewKeyAI, AIFactory(func(ctx context.Context, _ string, _ AICandidateOps, _ func(AIEvent)) error {
		close(started)
		<-ctx.Done()
		time.Sleep(40 * time.Millisecond)
		workerExited.Store(true)
		return ctx.Err()
	}))

	cmd := m.startAIView("request ai prompt hold open")
	require.NotNil(t, cmd)

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("AI worker did not start")
	}

	require.NoError(t, orig.Close())
	assert.True(t, workerExited.Load(), "Model.Close returned before active AI worker exited")
}

func waitForPendingConfirm(t *testing.T, m *Model) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		updated, _ := m.Update(aiPollMsg{})
		next, ok := updated.(Model)
		require.True(t, ok, "Update must return Model")
		*m = next
		if view, isAI := m.activeView.(*aiView); isAI && view.pendingConfirm != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for pending AI action confirmation")
}

// TestAIViewConfirmActionApproveDenyAndCancel verifies secret redaction in the
// confirmation prompt, fail-closed denial on 'n'/Esc/Enter, approval on 'y',
// Ctrl+C turn cancel without quitting, and Model.Close joining a pending prompt.
//
// VALIDATES: AC-4, AC-6 -- interactive [y/N] action confirmation lifecycle.
// PREVENTS: leaked credentials in confirmation prompts, accidental approval on
// Enter/Esc, or deadlocks when canceling or closing mid-prompt.
func TestAIViewConfirmActionApproveDenyAndCancel(t *testing.T) {
	t.Run("approve deny and secret redaction", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

		const secretToken = "super-secret-action-token-42"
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
		m.SetViewFactory(ViewKeyAI, AIFactory(func(ctx context.Context, _ string, ops AICandidateOps, _ func(AIEvent)) error {
			gotDenyN, errDenyN = ops.ConfirmAction(ctx, "request test token "+secretToken)
			gotDenyEsc, errDenyEsc = ops.ConfirmAction(ctx, "clear bgp peer edge1")
			gotDenyEnter, errDenyEnter = ops.ConfirmAction(ctx, "request reload")
			gotApproveY, errApproveY = ops.ConfirmAction(ctx, "request peer edge1 flush")
			return nil
		}))

		require.NotNil(t, m.startAIView("request ai prompt run actions"))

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
			waitForPendingConfirm(t, &m)
			if step.check != nil {
				step.check(m.ViewportContent())
			}
			// Unrelated key must be absorbed while confirmation is pending.
			updated, _ := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
			next, ok := updated.(Model)
			require.True(t, ok, "Update must return Model")
			m = next
			view, isAI := m.activeView.(*aiView)
			require.True(t, isAI)
			require.NotNil(t, view.pendingConfirm, "unrelated key must not dismiss confirmation")

			updated, _ = m.Update(step.key)
			next, ok = updated.(Model)
			require.True(t, ok, "Update must return Model")
			m = next
		}

		m = pumpAIView(t, m)
		require.NoError(t, errDenyN)
		require.NoError(t, errDenyEsc)
		require.NoError(t, errDenyEnter)
		require.NoError(t, errApproveY)
		assert.False(t, gotDenyN, "'n' must deny")
		assert.False(t, gotDenyEsc, "Esc must deny")
		assert.False(t, gotDenyEnter, "Enter must deny")
		assert.True(t, gotApproveY, "'y' must approve")
	})

	t.Run("ctrl+c cancels pending confirmation without quitting", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		t.Cleanup(func() { _ = m.Close() }) //nolint:errcheck // test cleanup

		var confirmErr error
		exited := make(chan struct{})
		m.SetViewFactory(ViewKeyAI, AIFactory(func(ctx context.Context, _ string, ops AICandidateOps, _ func(AIEvent)) error {
			defer close(exited)
			_, confirmErr = ops.ConfirmAction(ctx, "request reload")
			return confirmErr
		}))

		require.NotNil(t, m.startAIView("request ai prompt reload"))
		waitForPendingConfirm(t, &m)

		updated, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		next, ok := updated.(Model)
		require.True(t, ok, "Update must return Model")
		m = next

		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Fatal("AI worker did not exit after Ctrl+C on pending confirmation")
		}
		require.ErrorIs(t, confirmErr, context.Canceled)
		m = pumpAIView(t, m)
		assert.False(t, m.quitting, "Ctrl+C must not quit the editor")
		assert.Nil(t, m.activeView)
	})

	t.Run("Close unblocks pending confirmation and joins worker", func(t *testing.T) {
		m := NewCommandModel(FilesystemAuthorityOperatorLocal)
		orig := m

		var workerExited atomic.Bool
		m.SetViewFactory(ViewKeyAI, AIFactory(func(ctx context.Context, _ string, ops AICandidateOps, _ func(AIEvent)) error {
			_, err := ops.ConfirmAction(ctx, "request reload")
			time.Sleep(40 * time.Millisecond)
			workerExited.Store(true)
			return err
		}))

		require.NotNil(t, m.startAIView("request ai prompt close pending"))
		waitForPendingConfirm(t, &m)

		require.NoError(t, orig.Close())
		assert.True(t, workerExited.Load(), "Model.Close returned before pending confirmation worker exited")
	})
}
