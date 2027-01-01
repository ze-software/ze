package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/opererr"
)

// requireNoHeartbeat checks that err is the AC-5 refusal, and that its fix
// names works as the commit to use in the same session.
func requireNoHeartbeat(t *testing.T, err error, works string) {
	t.Helper()
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, "this session has no heartbeat, so Ze cannot monitor the commit", refusal.Problem())
	assert.Contains(t, refusal.Fix(), "'ze cli'")
	assert.Contains(t, refusal.Fix(), "'"+works+"' here")
}

// TestMonitoredCommitRefusedWithoutHeartbeat types `commit monitored` in a
// session of the daemon's own configuration whose client has no heartbeat.
//
// VALIDATES: spec-commit-monitored AC-5: refused with and without force, the
// window saves no record and stays closed, the running configuration does not
// change, and the candidate stays. The commit that the fix names then works.
// PREVENTS: a monitored commit that runs as `commit now` or `commit confirmed`
// with nobody watching it.
func TestMonitoredCommitRefusedWithoutHeartbeat(t *testing.T) {
	f := newWindowFixture(t)
	alice := f.model(t, "alice")
	before := f.active(t)
	require.NoError(t, alice.editor.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

	for _, line := range []string{"commit monitored 60", "commit monitored 60 force"} {
		_, err := alice.dispatchCommand(line)
		requireNoHeartbeat(t, err, "commit confirmed <seconds>")
		assert.Equal(t, before, f.active(t), line)
		assert.Zero(t, f.recorder.saved, line)
		_, open := f.window.Status()
		assert.False(t, open, line)
		assert.Contains(t, alice.editor.WorkingContent(), "9.9.9.9", line)
	}

	_, err := alice.dispatchCommand("commit confirmed 60")
	require.NoError(t, err)
	assert.Contains(t, f.active(t), "9.9.9.9", "the commit that the fix names must work here")
}

// TestMonitoredCommitRefusedWithoutDaemonWindow types `commit monitored` where
// no daemon window runs the configuration, and then the commit the fix names.
//
// VALIDATES: AC-5 for `ze config edit -f` and for a configuration that the
// daemon does not run: nothing is written, the candidate stays, and the fix names
// a commit that the same editor accepts.
// PREVENTS: a fix that sends the operator to `commit confirmed` where it is
// refused too.
func TestMonitoredCommitRefusedWithoutDaemonWindow(t *testing.T) {
	for name, tc := range map[string]struct{ user, works, typed string }{
		"file mode":       {works: "commit confirmed <seconds>", typed: "commit confirmed 60"},
		"offline session": {user: "alice", works: "commit now", typed: "commit now"},
	} {
		t.Run(name, func(t *testing.T) {
			model, store, configPath := newCommitGrammarModel(t, tc.user)
			_, err := model.dispatchCommand("set bgp router-id 5.6.7.8")
			require.NoError(t, err)

			_, err = model.dispatchCommand("commit monitored 60")
			requireNoHeartbeat(t, err, tc.works)
			stored, err := store.ReadFile(configPath)
			require.NoError(t, err)
			assert.NotContains(t, string(stored), "5.6.7.8")
			assert.False(t, model.confirmTimerActive)
			assert.Contains(t, model.editor.WorkingContent(), "5.6.7.8")

			_, err = model.dispatchCommand(tc.typed)
			require.NoError(t, err)
			stored, err = store.ReadFile(configPath)
			require.NoError(t, err)
			assert.Contains(t, string(stored), "5.6.7.8", "the commit that the fix names must work here")
		})
	}
}

// TestMonitoredCommitRefusalWithoutHistory proves the fix where `commit
// confirmed` has no history to go back to.
//
// VALIDATES: AC-5: with no history the fix names `commit now`, in file mode and
// through the daemon's window.
// PREVENTS: the same wrong fix as the test above, for an editor with no store.
func TestMonitoredCommitRefusalWithoutHistory(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "loose.conf")
	require.NoError(t, os.WriteFile(configPath, []byte(testValidBGPConfigSimplePeer), 0o600))
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // test cleanup
	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)

	request := contract.CommitRequest{Action: contract.CommitMonitored, Seconds: 60}
	_, err = model.cmdCommitRequest(request)
	requireNoHeartbeat(t, err, "commit now")

	f := newWindowFixture(t)
	apply := func() error {
		t.Error("a refused commit must not be applied")
		return nil
	}
	requireNoHeartbeat(t, WindowCommit{Window: f.window, User: "alice"}.Run(request, apply), "commit now")
	requireNoHeartbeat(t, WindowCommit{User: "alice", Store: f.store, ConfigPath: f.configPath}.Run(request, apply), "commit now")
}
