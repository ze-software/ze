// Design: docs/architecture/config/change-file-structural-ops.md -- a candidate in an artifact is no running commit
// Related: artifact_session.go -- artifactSessionOperation
// Related: backup_flag_test.go -- newBackupArtifact

package cli

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/artifact"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestArtifactSessionBesideCandidate runs session commands over an artifact that
// holds the candidate and the note of an earlier session of the account.
//
// VALIDATES: AC-41 (b), the artifact: each command takes the earlier session
// over. The change is still listed after a save, and a discard drops it.
// PREVENTS: an artifact whose every session command says to wait for a daemon,
// when no daemon will ever answer.
func TestArtifactSessionBesideCandidate(t *testing.T) {
	content, err := os.ReadFile(newBackupArtifact(t))
	require.NoError(t, err)
	server := privateConfigServer(t)
	owner := artifact.New()
	require.NoError(t, AttachArtifactOwner(server, owner))
	upload, err := owner.Begin(t.Context(), "reader", "backup.zefs", int64(len(content)), false)
	require.NoError(t, err)
	for next := 0; next < len(content); {
		end := min(next+command.ContentOctetsMax, len(content))
		_, err := owner.Append(t.Context(), "reader", upload.ID, int64(next), content[next:end])
		require.NoError(t, err)
		next = end
	}
	info, _, err := owner.Finish(t.Context(), "reader", upload.ID)
	require.NoError(t, err)
	require.NoError(t, owner.ChangeStore(t.Context(), "reader", info.ID, func(target storage.Storage) error {
		ed, err := editor.NewIsolatedEditorWithStorage(target, "router.conf")
		if err != nil {
			return err
		}
		ed.SetSession(editor.NewEditSessionAt("reader", "local", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)))
		if err := ed.SetValue([]string{"bgp"}, "router-id", "192.0.2.77"); err != nil {
			return err
		}
		if _, _, err := ed.CommitSessionCandidate(time.Now()); err != nil {
			return err
		}
		return ed.Close()
	}))
	run := func(action string) string {
		t.Helper()
		response, err := privateConfigDispatch(t, server,
			"request config artifact session "+action+" artifact "+info.ID+" name router.conf", true)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, response.Status, response.Error)
		encoded, err := json.Marshal(response.Data)
		require.NoError(t, err)
		return string(encoded)
	}

	assert.Contains(t, run("changes"), "192.0.2.77")
	run("save")
	assert.Contains(t, run("changes"), "192.0.2.77")
	run("discard")
	assert.NotContains(t, run("changes"), "192.0.2.77")
	committed, err := owner.Config(t.Context(), "reader", info.ID, "router.conf")
	require.NoError(t, err)
	assert.Equal(t, backupTestConfig, string(committed))
}
