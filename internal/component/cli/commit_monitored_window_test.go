package cli

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// reachableSession is a session whose client answers every heartbeat at once, or
// that refuses to be monitored.
type reachableSession struct {
	refusal error
	periods []time.Duration
	sent    atomic.Int64
}

func (s *reachableSession) Admit(period time.Duration) (confirm.Monitor, error) {
	s.periods = append(s.periods, period)
	if s.refusal != nil {
		return confirm.Monitor{}, s.refusal
	}
	return confirm.Monitor{Heartbeat: s, Interval: 5 * time.Second, LossLimit: 3}, nil
}

func (s *reachableSession) Exchange(_ context.Context, apply uint64) (confirm.HeartbeatAnswer, error) {
	s.sent.Add(1)
	return confirm.HeartbeatAnswer{Apply: apply, LoggedIn: true}, nil
}

// TestMonitoredCommitRunsOverItsSession types `commit monitored 60` in a session
// whose client answers heartbeats.
//
// VALIDATES: spec-commit-monitored AC-1 and AC-23 at the Model: the change applies,
// the window watches it, the answer names the values in force, and the owner is never
// told to confirm. `commit abort` then ends it, and the rollback refusal names a
// monitored commit (AC-13).
// PREVENTS: a monitored commit that nothing watches.
func TestMonitoredCommitRunsOverItsSession(t *testing.T) {
	f := newWindowFixture(t)
	alice := f.model(t, "alice")
	session := &reachableSession{}
	alice.editor.SetMonitoredSession(session)
	before := f.active(t)
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

	result, err := alice.dispatchCommand("commit monitored 60")
	require.NoError(t, err)
	assert.Contains(t, result.statusMessage,
		"Monitored for 60s: a heartbeat each 5s, rolled back after 3 lost in a row.")
	assert.NotContains(t, result.statusMessage, "Confirm within")
	assert.Equal(t, []time.Duration{time.Minute}, session.periods)
	assert.Contains(t, f.active(t), "9.9.9.9")
	status, open := f.window.Status()
	require.True(t, open)
	assert.True(t, status.Monitored)
	require.Eventually(t, func() bool { return session.sent.Load() > 0 }, 5*time.Second, time.Millisecond)

	require.ErrorContains(t, alice.editor.Rollback("unused"), "rollback refused while your monitored commit is pending")

	_, err = alice.dispatchCommand("commit abort")
	require.NoError(t, err)
	assert.Equal(t, before, f.active(t))
}

// TestMonitoredCommitRefusedByItsSession proves that a refusal of the session comes
// before anything is written.
//
// VALIDATES: the order of AC-6, AC-7, AC-24 and AC-25: no record, no window, the same
// configuration in use, the candidate kept, and the words of the session unchanged.
// PREVENTS: a change that applies and is then refused.
func TestMonitoredCommitRefusedByItsSession(t *testing.T) {
	f := newWindowFixture(t)
	alice := f.model(t, "alice")
	refusal := opererr.New("the session cannot be monitored", "nothing was applied", "commit confirmed <seconds>")
	alice.editor.SetMonitoredSession(&reachableSession{refusal: refusal})
	before := f.active(t)
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

	_, err := alice.dispatchCommand("commit monitored 60")
	require.ErrorIs(t, err, refusal)
	assert.Equal(t, before, f.active(t))
	assert.Zero(t, f.recorder.saved)
	_, open := f.window.Status()
	assert.False(t, open)
	assert.Contains(t, alice.editor.WorkingContent(), "9.9.9.9")
}

// TestMonitoredCommitStoppedInItsReloadIsUndone has a Ze defect stop the reload of a
// commit that is staged already, as a session's commit is.
//
// VALIDATES: AC-18 over a real store: the answer says that Ze rolled the commit back,
// the configuration from before it is active, no candidate is left, the change is still
// pending, and the next commit works.
// PREVENTS: a revert that fails on the candidate of the commit that it undoes.
// MUTATION: without the deferred SettleFailedCommit in reloadStagedCommit, the revert
// answers "candidate config already staged".
func TestMonitoredCommitStoppedInItsReloadIsUndone(t *testing.T) {
	t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
	f := newWindowFixture(t)
	alice := f.model(t, "alice")
	alice.editor.SetMonitoredSession(&reachableSession{})
	before := f.active(t)
	defect := true
	alice.editor.SetReloadWithOriginNotifier(func(sourceaccess.CommitOrigin) error {
		if defect {
			panic("boom: reload defect")
		}
		return storage.PromoteCandidate(f.store, f.configPath)
	})
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

	_, err := alice.dispatchCommand("commit monitored 60")
	require.ErrorContains(t, err, "before it was complete, so Ze rolled it back")
	require.ErrorContains(t, err, "fix: ze show crashes | limit name ")
	assert.Equal(t, before, f.active(t))
	_, open := f.window.Status()
	assert.False(t, open)
	_, _, staged, err := storage.ReadCandidateConfig(f.store, f.configPath)
	require.NoError(t, err)
	assert.False(t, staged)
	assert.Contains(t, alice.editor.WorkingContent(), "9.9.9.9")

	defect = false
	_, err = alice.dispatchCommand("commit now")
	require.NoError(t, err)
	assert.Contains(t, f.active(t), "9.9.9.9")
}

// TestMonitoredOriginPassesRiskNotLockout takes the origin that a monitored commit
// gives to the daemon, and judges it with the lockout guard.
//
// VALIDATES: AC-19 and A-4: the origin passes the gate of the risk warnings by Force,
// is not a confirmed one, and a change that excludes the session is refused with
// `commit confirmed <seconds>` in its fix. `commit now` keeps its origin.
// PREVENTS: a monitored commit that passes the lockout guard, or one that a risk
// warning stops.
func TestMonitoredOriginPassesRiskNotLockout(t *testing.T) {
	f := newWindowFixture(t)
	alice := f.model(t, "alice")
	alice.editor.SetMonitoredSession(&reachableSession{})
	alice.SetCommitOrigin(sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "203.0.113.2:40000", false, true))
	var origins []sourceaccess.CommitOrigin
	alice.editor.SetReloadWithOriginNotifier(func(origin sourceaccess.CommitOrigin) error {
		origins = append(origins, origin)
		return storage.PromoteCandidate(f.store, f.configPath)
	})

	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	_, err := alice.dispatchCommand("commit now")
	require.NoError(t, err)
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "8.8.8.8"))
	_, err = alice.dispatchCommand("commit monitored 60")
	require.NoError(t, err)

	require.Len(t, origins, 2)
	assert.False(t, origins[0].Force, "commit now is unchanged")
	monitored := origins[1]
	assert.True(t, monitored.ToVerifyOrigin().Force)
	assert.False(t, monitored.Confirmed)

	excludes := map[string]any{"environment": map[string]any{"ssh": map[string]any{"allow-from": []string{"192.0.2.0/24"}}}}
	refused := sourceaccess.CheckCommitLockout(monitored, map[string]any{}, excludes)
	var refusal *opererr.Error
	require.ErrorAs(t, refused, &refusal)
	assert.Contains(t, refusal.Fix(), contract.CommitCommand(contract.CommitConfirmed))
	require.NoError(t, sourceaccess.CheckCommitLockout(monitored.WithConfirmed(true), map[string]any{}, excludes))
}

// TestWindowWatchTellsHowAMonitoredCommitEnded polls as another session of the owner.
//
// VALIDATES: AC-1 and AC-11: the session that saw the window open reads why it ended,
// in the words of the window.
// PREVENTS: "closed by another session" or "Timeout" for a window that ended itself.
func TestWindowWatchTellsHowAMonitoredCommitEnded(t *testing.T) {
	f := newWindowFixture(t)
	alice := f.model(t, "alice")
	alice.editor.SetMonitoredSession(&reachableSession{})
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	_, err := alice.dispatchCommand("commit monitored 60")
	require.NoError(t, err)

	var watch WindowWatch
	news, ok := watch.Poll(f.window, "alice")
	require.True(t, ok)
	assert.Contains(t, news.Line, "Monitored commit: ")
	require.NoError(t, f.window.Abort("alice"))
	news, ok = watch.Poll(f.window, "alice")
	require.True(t, ok)
	assert.Equal(t, WindowNews{Line: contract.CommitAborted, Ended: true}, news)
}
