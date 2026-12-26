// Design: docs/guide/logging.md -- SSH commit answer warning for doctor-log-syslog-restart
// Related: model_commands_commit.go -- RegisterPostReloadCommitWarnings, PostReloadCommitWarnings

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// TestCommitAnswerNamesRestart verifies AC-36 on the SSH commit surface:
// `commit now` and `commit confirmed` include the post-reload
// `doctor-log-syslog-restart` advisory warning computed after reload completes,
// omit it when the reload leaves syslog unchanged, and omit it for offline
// commits with no daemon reload notifier.
//
// VALIDATES: AC-36 (SSH commit answers name doctor-log-syslog-restart after
// an accepted reload that changes syslog outputs, clear when reverted, and
// stay silent for offline file commits).
// PREVENTS: post-reload commit warnings being read before reload completes or
// leaking daemon-only restart warnings into offline file edits.
func TestCommitAnswerNamesRestart(t *testing.T) {
	const restartWarning = "doctor-log-syslog-restart: system log syslog still sends to 192.0.2.50:514 until Ze is restarted; " +
		"the configuration says 192.0.2.60:514. fix: run request restart. " +
		"If the environment or CLI that starts Ze sets ze.system.log.syslog.host, " +
		"it wins over the configuration unless overridden on the CLI"

	var currentWarnings []string
	restore := RegisterPostReloadCommitWarnings(func() []string {
		return currentWarnings
	})
	t.Cleanup(restore)

	f := newWindowFixture(t)
	ed, err := NewEditorWithStorage(f.store, f.configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // test cleanup

	nextWarnings := []string{restartWarning}
	ed.SetReloadNotifier(func() error {
		if err := storage.PromoteCandidate(f.store, f.configPath); err != nil {
			return err
		}
		// Simulate hub reconcileLogSyslogRestartFromTree running during reload.
		currentWarnings = nextWarnings
		return nil
	})
	ed.SetConfirmWindow(func() *confirm.Window { return f.window })
	ed.SetSession(NewEditSession("alice", "ssh"))
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	// 1. `commit now` reads warnings AFTER reload completes and includes exact text.
	require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "10.0.0.11"))
	res, err := m.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
	require.NoError(t, err)
	assert.Contains(t, res.statusMessage, "(warning: "+restartWarning+")")

	// 2. `commit confirmed` also carries the restart warning alongside its window prompt.
	require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "10.0.0.12"))
	res, err = m.cmdCommitRequest(confirmedRequest(60, false))
	require.NoError(t, err)
	assert.Contains(t, res.statusMessage, "(warning: "+restartWarning+")")
	assert.Contains(t, res.statusMessage, "Confirm within 60s")
	_, err = m.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitAccept})
	require.NoError(t, err)

	// 3. Reverting back to matching syslog clears the commit warning.
	nextWarnings = nil
	require.NoError(t, m.editor.SetValue([]string{"bgp"}, "router-id", "10.0.0.13"))
	res, err = m.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
	require.NoError(t, err)
	assert.NotContains(t, res.statusMessage, "doctor-log-syslog-restart")

	// 4. Offline editor (no reload notifier) does not emit daemon restart warnings.
	currentWarnings = []string{restartWarning}
	offlineDir := t.TempDir()
	offlinePath := filepath.Join(offlineDir, "offline.conf")
	require.NoError(t, os.WriteFile(offlinePath, []byte(testValidBGPConfigSimplePeer), 0o600))
	offlineEd, err := NewEditorWithStorage(newTestTreeStore(t, offlinePath), offlinePath)
	require.NoError(t, err)
	t.Cleanup(func() { offlineEd.Close() }) //nolint:errcheck,gosec // test cleanup
	offlineEd.SetSession(NewEditSession("alice", "ssh"))
	offlineModel, err := NewModel(offlineEd, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	require.NoError(t, offlineModel.editor.SetValue([]string{"bgp"}, "router-id", "10.0.0.14"))
	res, err = offlineModel.cmdCommitRequest(contract.CommitRequest{Action: contract.CommitNow})
	require.NoError(t, err)
	assert.NotContains(t, res.statusMessage, "doctor-log-syslog-restart")
}
