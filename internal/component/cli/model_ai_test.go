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

	spec, found := resolveView("request ai configure ai-edge")
	require.True(t, found, "ViewKeyAI must be registered via RegisterView")
	cmd := spec.start(&m, "request ai configure ai-edge")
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

	cmd := m.startAIView("request ai wait forever")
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

	cmd := m.startAIView("request ai hold open")
	require.NotNil(t, cmd)

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("AI worker did not start")
	}

	require.NoError(t, orig.Close())
	assert.True(t, workerExited.Load(), "Model.Close returned before active AI worker exited")
}
