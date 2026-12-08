package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/audit"
)

// TestFileModeCommitNothingPending proves a file-mode commit with nothing
// pending is no commit, with and without a daemon to reload.
//
// VALIDATES: AC-29 parity in file mode (`ze config edit`, the headless
// editor): `commit now`, `commit now force` and `commit confirmed <seconds>`
// with nothing pending answer contract.NothingToCommit, the words the session
// editor and the web terminal give; the active config is unchanged, no
// backup is recorded, no config-commit audit row is written, the daemon is
// not asked to reload and no confirm window opens.
// PREVENTS: "Configuration committed (daemon not running)" and an audit row
// for a commit that wrote nothing, a reload staged over no change, and a
// confirm window over no change that reverts nothing.
func TestFileModeCommitNothingPending(t *testing.T) {
	cases := []struct {
		line string
		want string
	}{
		{"commit now", contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitNow})},
		{"commit now force", contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitNow, Force: true})},
		{"commit confirmed 60", contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitConfirmed, Seconds: 60})},
	}
	for _, daemon := range []bool{false, true} {
		for _, tc := range cases {
			name := tc.line + " standalone"
			if daemon {
				name = tc.line + " with daemon"
			}
			t.Run(name, func(t *testing.T) {
				model, store, configPath := newCommitGrammarModel(t, "")
				require.False(t, model.editor.Dirty(), "the fixture must start with nothing pending")
				reloaded := false
				if daemon {
					model.editor.SetReloadNotifier(func() error {
						reloaded = true
						return nil
					})
				}
				recorder, err := audit.NewMemory(100)
				require.NoError(t, err)
				model.SetAuditRecorder(recorder, audit.SSH, "alice", "192.0.2.10:2222")
				backupsBefore, err := model.editor.ListBackups()
				require.NoError(t, err)

				result, err := model.dispatchCommand(tc.line)
				require.NoError(t, err)
				assert.Equal(t, tc.want, result.statusMessage)
				assert.False(t, result.setConfirmTimer, "nothing pending opens no window")
				model.applyResult(result)
				assert.False(t, model.confirmTimerActive, "nothing pending opens no window")

				assert.False(t, reloaded, "nothing pending asks the daemon for no reload")
				assert.Empty(t, recorder.Query(audit.Filter{Action: audit.ActionConfigCommit}),
					"nothing pending records no commit")
				backupsAfter, err := model.editor.ListBackups()
				require.NoError(t, err)
				assert.Len(t, backupsAfter, len(backupsBefore), "nothing pending records no backup")
				active, err := store.ReadFile(configPath)
				require.NoError(t, err)
				assert.Equal(t, testValidBGPConfig, string(active), "nothing pending writes nothing")
			})
		}
	}
}
