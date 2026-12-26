// Design: docs/guide/logging.md -- web commit answer warning for doctor-log-syslog-restart
// Related: editor.go -- commitWithOrigin post-reload commit warnings
// Related: editor_commit_window.go -- runCommitFrom AppendCommitWarnings

package web

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// TestCommitAnswerNamesRestart verifies AC-36 on the web commit surface:
// web `commit now` and `commit confirmed` include the post-reload
// `doctor-log-syslog-restart` advisory warning computed after reload completes,
// omit it when the reload leaves syslog unchanged, and omit it for a standalone
// offline manager without a reload hook.
//
// VALIDATES: AC-36 (web commit answers name doctor-log-syslog-restart with
// hasWarnings=true after an accepted reload that changes syslog outputs, clear
// when reverted, and stay silent when no reload hook is installed).
// PREVENTS: web commits dropping daemon post-reload warnings or reading them
// before the reload hook updates the restart state.
func TestCommitAnswerNamesRestart(t *testing.T) {
	const restartWarning = "doctor-log-syslog-restart: system log syslog still sends to 192.0.2.50:514 until Ze is restarted; " +
		"the configuration says 192.0.2.60:514. fix: run request restart. " +
		"If the environment or CLI that starts Ze sets ze.system.log.syslog.host, " +
		"it wins over the configuration unless overridden on the CLI"

	var currentWarnings []string
	restore := cli.RegisterPostReloadCommitWarnings(func() []string {
		return currentWarnings
	})
	t.Cleanup(restore)

	mgr, _, _ := newWindowEditorManager(t)
	nextWarnings := []string{restartWarning}
	mgr.SetCommitHook(func() error {
		if err := storage.PromoteCandidate(mgr.store, mgr.configPath); err != nil {
			return err
		}
		// Simulate hub reconcileLogSyslogRestartFromTree running during reload.
		currentWarnings = nextWarnings
		return nil
	})

	// 1. Web `commit now` includes exact warning text and sets hasWarnings.
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.21"))
	ans, err := mgr.runCommit("alice", contract.CommitRequest{Action: contract.CommitNow})
	require.NoError(t, err)
	require.True(t, ans.applied)
	assert.True(t, ans.hasWarnings)
	assert.Contains(t, ans.message, "(warning: "+restartWarning+")")

	// 2. Web `commit confirmed` also carries the restart warning and confirm prompt.
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.22"))
	ans, err = mgr.runCommit("alice", contract.CommitRequest{Action: contract.CommitConfirmed, Seconds: 60})
	require.NoError(t, err)
	require.True(t, ans.applied)
	assert.True(t, ans.hasWarnings)
	assert.Contains(t, ans.message, "(warning: "+restartWarning+")")
	assert.Contains(t, ans.message, "Confirm within 60s")

	_, err = mgr.runCommit("alice", contract.CommitRequest{Action: contract.CommitAccept})
	require.NoError(t, err)

	// 3. Clean reload clears the commit warning.
	nextWarnings = nil
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.23"))
	ans, err = mgr.runCommit("alice", contract.CommitRequest{Action: contract.CommitNow})
	require.NoError(t, err)
	require.True(t, ans.applied)
	assert.False(t, ans.hasWarnings)
	assert.NotContains(t, ans.message, "doctor-log-syslog-restart")

	// 4. Standalone web manager without a reload hook gets no daemon warning.
	currentWarnings = []string{restartWarning}
	offlineMgr := newTestEditorManager(t)
	require.NoError(t, offlineMgr.SetValue("alice", []string{"bgp"}, "router-id", "10.0.0.24"))
	msg, err := offlineMgr.CommitNow("alice")
	require.NoError(t, err)
	assert.NotContains(t, msg, "doctor-log-syslog-restart")
}
