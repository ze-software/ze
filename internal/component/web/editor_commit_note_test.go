// Design: docs/architecture/web-interface.md -- a commit whose daemon answered an error, or did not answer
// Related: editor.go -- commitWithOrigin
// Related: window_notices.go -- draftNotice

package web

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
)

var errWebAfterPublication = errors.New("the daemon could not finish the reload")

// TestWebCommitErrorAfterPublication commits in the browser, with a daemon that
// publishes the candidate and then answers an error, and commits again.
//
// VALIDATES: AC-38, A-13: the commit reads as applied, with the error as a
// warning. Nothing is pending after it, and the next commit is a clean one of
// the other change.
// PREVENTS: a commit shown as failed while its configuration is in use, with
// changes left in the browser that are committed already.
func TestWebCommitErrorAfterPublication(t *testing.T) {
	mgr, _ := newPromotingEditorManagerOver(t, commitTestConfig)
	answer := errWebAfterPublication
	mgr.SetCommitHook(func() error {
		if err := storage.PromoteCandidate(mgr.store, mgr.configPath); err != nil {
			return err
		}
		return answer
	})
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.9"))
	require.Equal(t, 1, mgr.ChangeCount("alice"))

	first, err := commitNow(mgr, "alice")
	require.NoError(t, err)
	assert.True(t, first.applied)
	assert.True(t, first.hasWarnings)
	assert.Contains(t, first.message, "the commit is stored as the configuration, but an error followed")
	assert.Contains(t, first.message, errWebAfterPublication.Error())
	assert.Zero(t, mgr.ChangeCount("alice"))
	assert.Empty(t, mgr.draftNotice("alice"))
	requireCommitted(t, mgr, "10.0.0.9", "1.2.3.4")

	answer = nil
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.10"))
	second, err := commitNow(mgr, "alice")
	require.NoError(t, err)
	assert.True(t, second.applied)
	assert.NotContains(t, second.message, "an error followed")
	assert.Zero(t, mgr.ChangeCount("alice"))
	requireCommitted(t, mgr, "10.0.0.10", "10.0.0.9")
}

// TestWebCommitRefusedStaysPending commits in the browser, with a daemon that
// refuses the candidate, and commits again.
//
// VALIDATES: AC-41 (a): the answer is the error of the daemon, the change stays
// pending, no candidate is left, and the next commit asks nothing.
// PREVENTS: a refused commit that reads as applied, and a browser told that Ze
// does not know what became of it.
func TestWebCommitRefusedStaysPending(t *testing.T) {
	mgr, _ := newPromotingEditorManagerOver(t, commitTestConfig)
	mgr.SetCommitHook(func() error { return errWebAfterPublication })
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.9"))

	_, err := commitNow(mgr, "alice")
	require.ErrorIs(t, err, errWebAfterPublication)
	assert.Equal(t, 1, mgr.ChangeCount("alice"))
	assert.Empty(t, mgr.draftNotice("alice"))
	requireCommitted(t, mgr, "1.2.3.4", "10.0.0.9")
	_, _, staged, err := storage.ReadCandidateConfig(mgr.store, mgr.configPath)
	require.NoError(t, err)
	assert.False(t, staged)

	mgr.SetCommitHook(func() error { return storage.PromoteCandidate(mgr.store, mgr.configPath) })
	answer, err := commitNow(mgr, "alice")
	require.NoError(t, err)
	assert.True(t, answer.applied)
	requireCommitted(t, mgr, "10.0.0.9", "1.2.3.4")
}

// TestWindowNoticesNameUnfinishedCommit has the daemon stop before it answers a
// commit of alice, and passes the notices until alice forces the commit.
//
// VALIDATES: AC-41 (c): the notification bar of alice says at each pass that the
// commit did not finish, and which commands answer it. Bob is told nothing. The
// forced commit applies the change, and ends the notice.
// PREVENTS: a browser that refuses every edit with nothing on the page that says
// why.
func TestWindowNoticesNameUnfinishedCommit(t *testing.T) {
	mgr, _ := newPromotingEditorManagerOver(t, commitTestConfig)
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	alice, bob := broker.Subscribe("alice"), broker.Subscribe("bob")
	require.NotNil(t, alice)
	require.NotNil(t, bob)
	notices := NewWindowNotices(mgr, broker)
	_, err := mgr.GetOrCreate("bob")
	require.NoError(t, err)
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.9"))
	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	_, _, err = us.editor.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	notices.push()
	assert.Empty(t, drainEvents(alice), "the daemon still applies it")
	require.NoError(t, storage.ClearCandidate(mgr.store, mgr.configPath), "ze starts again")

	for range 2 {
		notices.push()
		events := drainEvents(alice)
		require.Len(t, events, 1)
		assert.Contains(t, events[0], "An earlier commit of yours did not finish.")
		assert.Contains(t, events[0], "commit now force")
		assert.Contains(t, events[0], "discard all")
		assert.Empty(t, drainEvents(bob))
	}
	require.ErrorContains(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.10"), "so this edit was not recorded")

	forced, err := mgr.runCommit("alice", contract.CommitRequest{Action: contract.CommitNow, Force: true})
	require.NoError(t, err)
	require.True(t, forced.applied, forced.message+forced.refusal)
	requireCommitted(t, mgr, "10.0.0.9", "1.2.3.4")
	notices.push()
	assert.Empty(t, drainEvents(alice))
}
