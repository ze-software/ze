// Tests for what the session editor's two-second draft poll does to the
// viewport: its notices take the status line, and it redraws the viewport
// only while the viewport shows the config.
//
// METHOD: two or three session editors over one store and a real daemon
// confirm.Window (windowFixture, model_commit_window_test.go); commands run
// through dispatchCommand and applyResult, and the poll through
// handleDraftPoll on the Model the previous step returned.
package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
)

// runLine dispatches one command line and applies its answer, as Update does.
func runLine(t *testing.T, m *Model, line string) {
	t.Helper()
	result, err := m.dispatchCommand(line)
	require.NoError(t, err, line)
	m.applyResult(result)
}

// draftPoll runs one draft poll and returns the Model it answered, which
// carries the window watch the poll updated.
func draftPoll(t *testing.T, m *Model) *Model {
	t.Helper()
	next, _ := m.handleDraftPoll()
	polled, ok := next.(Model)
	require.True(t, ok)
	return &polled
}

// openAliceWindow commits a router-id change of alice's through `commit
// confirmed 60`, leaving the daemon window open.
func openAliceWindow(t *testing.T, f *windowFixture) *Model {
	t.Helper()
	alice := f.model(t, "alice")
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "5.6.7.8"))
	result, err := alice.cmdCommitRequest(confirmedRequest(60, false))
	require.NoError(t, err)
	alice.applyResult(result)
	_, open := f.window.Status()
	require.True(t, open, "alice's confirmed commit opened the window")
	return alice
}

// TestDraftPollKeepsConflictsAfterWindowClosedElsewhere replays the steps of
// test/draft/plugin/session-editor-stale-conflict.ci at the Model.
//
// VALIDATES: when another session's `commit abort` closes the window this
// session saw open, the poll's "closed by another session" notice takes the
// status line and the conflict list this session's `commit now` answered stays
// on screen.
// PREVENTS: the poll replacing the answer with the config view in the frame
// the answer was applied in, so the operator never sees the conflicts.
// Against the old poll, the "STALE" and showingConfig assertions after the
// poll fail: the viewport holds the config view.
func TestDraftPollKeepsConflictsAfterWindowClosedElsewhere(t *testing.T) {
	f := newWindowFixture(t)
	alice := openAliceWindow(t, f)

	// bob opens after the commit, so his change records 5.6.7.8 as the value
	// it replaces; the abort then makes it STALE.
	bob := f.model(t, "bob")
	require.NoError(t, bob.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	bob = draftPoll(t, bob)
	require.Contains(t, bob.statusMessage, "A confirmed commit by alice is pending", "bob saw the window open")

	result, err := alice.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitAbort})
	require.NoError(t, err)
	alice.applyResult(result)

	runLine(t, bob, "commit now")
	require.Contains(t, bob.ViewportContent(), "STALE", "bob's commit answers its conflict list")
	require.False(t, bob.showingConfig)
	answer := bob.ViewportContent()

	bob = draftPoll(t, bob)
	assert.Equal(t, contract.CommitClosedElsewhere, bob.statusMessage, "the notice takes the status line")
	assert.Contains(t, bob.ViewportContent(), "STALE", "the conflict list stays on screen")
	assert.Equal(t, answer, bob.ViewportContent())
	assert.False(t, bob.showingConfig, "the poll did not draw the config view")
}

// TestDraftPollPendingLineKeepsCommandAnswer:
//
// VALIDATES: while another user's window is open, the poll that answers "A
// confirmed commit by <user> is pending: Ns left." puts that line on the status
// line and leaves the answer of this session's command on screen.
// PREVENTS: every poll during a window (one each two seconds) wiping any
// command output in every other session.
// Against the old poll, the viewport equality and showingConfig assertions
// fail: the viewport holds the config view.
func TestDraftPollPendingLineKeepsCommandAnswer(t *testing.T) {
	f := newWindowFixture(t)
	openAliceWindow(t, f)
	bob := f.model(t, "bob")

	runLine(t, bob, "show sessions")
	answer := bob.ViewportContent()
	require.NotEmpty(t, answer)
	require.False(t, bob.showingConfig, "show sessions answers output, not the config view")

	bob = draftPoll(t, bob)
	assert.Contains(t, bob.statusMessage, "A confirmed commit by alice is pending")
	assert.Equal(t, answer, bob.ViewportContent(), "the command's answer stays on screen")
	assert.False(t, bob.showingConfig)
}

// TestDraftPollRedrawsConfigView:
//
// VALIDATES: a poll with news still redraws the viewport from the current tree
// when it shows the config, including the "(empty configuration)" view of an
// empty context.
// PREVENTS: the fix for command output leaving a stale config view on screen
// after the tree under it changed.
// METHOD: the tree changes through the editor without a redraw, so only the
// poll can bring the new value onto the screen.
func TestDraftPollRedrawsConfigView(t *testing.T) {
	timer := []string{"bgp", "peer", "peer1", "timer"}
	t.Run("config view", func(t *testing.T) {
		f := newWindowFixture(t)
		openAliceWindow(t, f)
		bob := f.model(t, "bob")
		bob.showConfigContent()
		require.True(t, bob.showingConfig)
		require.NoError(t, bob.editor.SetValue([]string{"bgp"}, "router-id", "7.7.7.7"))
		require.NotContains(t, bob.ViewportContent(), "7.7.7.7", "the view is stale before the poll")

		bob = draftPoll(t, bob)
		assert.Contains(t, bob.statusMessage, "A confirmed commit by alice is pending")
		assert.Contains(t, bob.ViewportContent(), "7.7.7.7", "the poll redrew the config view")
		assert.True(t, bob.showingConfig)
	})
	t.Run("empty context", func(t *testing.T) {
		f := newWindowFixture(t)
		openAliceWindow(t, f)
		bob := f.model(t, "bob")
		bob.contextPath = timer
		bob.showConfigContent()
		require.Equal(t, emptyConfiguration, bob.ViewportContent(), "the fixture's peer1 sets no timer")
		assert.True(t, bob.showingConfig, "the empty placeholder is the config view")
		require.NoError(t, bob.editor.SetValue(timer, "receive-hold-time", "60"))

		bob = draftPoll(t, bob)
		assert.Contains(t, bob.ViewportContent(), "receive-hold-time", "the poll redrew the empty view")
		assert.True(t, bob.showingConfig)
	})
}

// TestDraftPollDraftChangeKeepsCommandAnswer covers the draft branch of the
// poll (Editor.checkDraftChanged), with no window open: bob's forced commit
// discards alice's change, and alice's next poll reports it (AC-32).
//
// VALIDATES: the draft notice takes the status line; a command's answer on
// screen stays, and a config view on screen is redrawn.
// PREVENTS: the draft branch wiping command output, as the window branch did.
// Against the old poll, the "answer on screen" subtest fails its viewport
// equality and showingConfig assertions.
func TestDraftPollDraftChangeKeepsCommandAnswer(t *testing.T) {
	const discarded = "discarded by bob's forced commit"
	setup := func(t *testing.T) *Model {
		t.Helper()
		f := newWindowFixture(t)
		alice := f.model(t, "alice")
		bob := f.model(t, "bob")
		require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))
		require.NoError(t, bob.editor.SetValue([]string{"bgp"}, "router-id", "10.0.0.2"))
		// Prime alice's poll so the notice, not the first-seen mtime, answers.
		alice = draftPoll(t, alice)
		forced, err := bob.editor.CommitSessionForce()
		require.NoError(t, err)
		require.Empty(t, forced.Conflicts)
		return alice
	}

	t.Run("answer on screen", func(t *testing.T) {
		alice := setup(t)
		runLine(t, alice, "show sessions")
		answer := alice.ViewportContent()
		require.NotEmpty(t, answer)
		require.False(t, alice.showingConfig)

		alice = draftPoll(t, alice)
		assert.Contains(t, alice.statusMessage, discarded)
		assert.Equal(t, answer, alice.ViewportContent(), "the command's answer stays on screen")
		assert.False(t, alice.showingConfig)
	})
	t.Run("config on screen", func(t *testing.T) {
		alice := setup(t)
		alice.showConfigContent()
		require.True(t, alice.showingConfig)
		// A leaf away from the discarded router-id, so the edit cannot touch
		// the notice.
		timer := []string{"bgp", "peer", "peer1", "timer"}
		require.NoError(t, alice.editor.SetValue(timer, "receive-hold-time", "4321"))
		require.NotContains(t, alice.ViewportContent(), "4321", "the view is stale before the poll")

		alice = draftPoll(t, alice)
		assert.Contains(t, alice.statusMessage, discarded)
		assert.Contains(t, alice.ViewportContent(), "4321", "the poll redrew the config view")
		assert.True(t, alice.showingConfig)
	})
}
