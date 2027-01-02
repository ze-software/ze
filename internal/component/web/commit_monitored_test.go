// Design: docs/architecture/web-interface.md -- commit subcommands of the web editor
// Related: editor_commit_window_test.go -- the other commits through the daemon's window

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
)

const webNoHeartbeat = "this session has no heartbeat, so Ze cannot monitor the commit"

// TestWebRefusesMonitoredCommit types `commit monitored` in the web editor of
// the daemon, of a server with no daemon, and of another configuration file.
//
// VALIDATES: spec-commit-monitored AC-5: each refuses with the same words before
// anything is written, keeps the candidate, and names a commit that works there.
// PREVENTS: a browser that applies a change nobody monitors.
func TestWebRefusesMonitoredCommit(t *testing.T) {
	t.Run("daemon", func(t *testing.T) {
		mgr, schema, window := newWindowEditorManager(t)
		require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
		for _, args := range [][]string{{"monitored", "60"}, {"monitored", "60", "force"}} {
			output := webCommit(schema, mgr, "alice", args...)
			assert.Contains(t, output, webNoHeartbeat)
			assert.Contains(t, output, "'ze cli'")
			assert.Contains(t, output, "'commit confirmed <seconds>' here")
			requireCommitted(t, mgr, "10.0.0.250", pendingRouterID)
			assert.Equal(t, 1, mgr.ChangeCount("alice"))
			_, open := window.Status()
			assert.False(t, open)
		}
	})
	t.Run("no daemon", func(t *testing.T) {
		mgr, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
		require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
		output := webCommit(schema, mgr, "alice", "monitored", "60")
		assert.Contains(t, output, webNoHeartbeat)
		assert.Contains(t, output, "'commit now' here")
		requireCommitted(t, mgr, "10.0.0.250", pendingRouterID)
	})
	t.Run("another file", func(t *testing.T) {
		other, schema := newPromotingEditorManagerOver(t, windowCommittedConfig)
		serveCommits(t, true, other, schema, nil)
		require.NoError(t, other.SetValue("alice", []string{"bgp"}, "router-id", pendingRouterID))
		_, err := other.runCommit("alice", contract.CommitRequest{Action: contract.CommitMonitored, Seconds: 60})
		require.Error(t, err)
		assert.Contains(t, err.Error(), webNoHeartbeat)
		assert.Contains(t, err.Error(), "'commit now' here")
		requireCommitted(t, other, "10.0.0.250", pendingRouterID)
		assert.Equal(t, 1, other.ChangeCount("alice"))
	})
}

// TestWebCompletionLeavesOutMonitoredCommit asks the completion of the web
// terminal for the commit subcommands.
//
// VALIDATES: AC-5: the web editor does not offer `monitored`, nor `force` after
// it, and still offers every other subcommand.
// PREVENTS: a browser that offers a command it always refuses.
func TestWebCompletionLeavesOutMonitoredCommit(t *testing.T) {
	mgr, schema, _, _ := setupCLITerminalYANGTest(t)
	handler := HandleCLICompleteWithCommandCompleter(newCompleter(t), &fakeCommandCompleter{}, mgr, schema)
	complete := func(input string) []string {
		t.Helper()
		query := url.Values{"input": {input}, "path": {""}, "mode": {terminalModeConfig}}
		w := httptest.NewRecorder()
		handler(w, authedRequest(t, http.MethodGet, "/cli/complete?"+query.Encode(), nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var items []struct {
			Text string `json:"text"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
		texts := make([]string, len(items))
		for i, item := range items {
			texts[i] = item.Text
		}
		return texts
	}

	assert.Equal(t, []string{"now", "confirmed", "accept", "abort", "verify"}, complete("commit "))
	assert.Empty(t, complete("commit mon"))
	assert.Empty(t, complete("commit monitored 60 "))
	assert.Equal(t, []string{"force"}, complete("commit confirmed 60 "))
	assert.Equal(t, []string{"now", "confirmed", "accept", "abort", "verify"}, complete("top commit "))
}
