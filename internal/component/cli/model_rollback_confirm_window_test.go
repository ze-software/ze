package cli

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFileModeRollbackRefusedInConfirmWindow proves file mode refuses
// `rollback <N>` while its own confirmed-commit window is open, and takes it
// once the window is aborted.
//
// VALIDATES: file mode (`ze config edit -f`) refuses a rollback inside its
// window as the daemon's window does, names `commit abort` as the fix, writes
// nothing and records no backup; after `commit abort` the same rollback runs.
// PREVENTS: a rollback the window's abort or timeout silently wipes, because
// the revert restores the backup the window's first commit recorded.
func TestFileModeRollbackRefusedInConfirmWindow(t *testing.T) {
	model, store, configPath := newCommitGrammarModel(t, "")
	committed := func() string {
		t.Helper()
		data, err := store.ReadFile(configPath)
		require.NoError(t, err)
		return string(data)
	}
	run := func(line string) {
		t.Helper()
		result, err := model.dispatchCommand(line)
		require.NoError(t, err, line)
		model.applyResult(result)
	}
	// originalIndex is the `rollback <N>` number of the backup holding the
	// config as the test wrote it, found by content so no history order is
	// assumed.
	originalIndex := func() int {
		t.Helper()
		backups, err := model.editor.ListBackups()
		require.NoError(t, err)
		for i, backup := range backups {
			content, err := model.editor.readBackupContent(backup.Path)
			require.NoError(t, err)
			if strings.Contains(string(content), "1.2.3.4") {
				return i + 1
			}
		}
		require.FailNow(t, "no backup holds the original router-id 1.2.3.4")
		return 0
	}

	run("set bgp router-id 5.6.7.8")
	run("commit now")
	run("set bgp router-id 9.9.9.9")
	run("commit confirmed 60")
	require.True(t, model.confirmTimerActive, "the window is open")
	require.Contains(t, committed(), "9.9.9.9")
	before, err := model.editor.ListBackups()
	require.NoError(t, err)

	_, err = model.dispatchCommand("rollback " + strconv.Itoa(originalIndex()))
	require.Error(t, err, "a rollback inside the window is refused")
	assert.Contains(t, err.Error(), "rollback refused while your confirmed commit is pending")
	assert.True(t, strings.HasSuffix(err.Error(), "fix: commit abort"), "the fix names commit abort: %q", err.Error())
	assert.Contains(t, committed(), "9.9.9.9", "the refused rollback wrote nothing")
	assert.NotContains(t, committed(), "1.2.3.4")
	after, err := model.editor.ListBackups()
	require.NoError(t, err)
	assert.Len(t, after, len(before), "the refused rollback recorded no backup")
	assert.True(t, model.confirmTimerActive, "the window is still open")

	run("commit abort")
	assert.False(t, model.confirmTimerActive)
	assert.Contains(t, committed(), "5.6.7.8", "the abort restored the config from before the window")

	run("rollback " + strconv.Itoa(originalIndex()))
	assert.Contains(t, committed(), "1.2.3.4", "once the window is closed the rollback runs")
	assert.NotContains(t, committed(), "5.6.7.8")
}
