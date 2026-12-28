// Design: docs/architecture/config/change-file-structural-ops.md -- a save in an artifact tells what the next commit is refused over
// Related: artifact_session.go -- artifactSessionOperation
// Related: artifact_session_advice_test.go -- unfinishedAdviceConfig, unfinishedAdviceProfile

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

// TestArtifactSaveWarnsOfUnfittingChange saves in an artifact a copy whose source
// was removed from the configuration.
//
// VALIDATES: AC-33 for an artifact: each save succeeds, and its warnings name the
// copy, the cause and the discard command of the artifact.
// PREVENTS: a program that learns only at the commit that its change does not fit.
func TestArtifactSaveWarnsOfUnfittingChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.zefs")
	created, err := storage.CreateBlob(path)
	require.NoError(t, err)
	require.NoError(t, created.WriteFile("router.conf", []byte(unfinishedAdviceConfig), 0))
	require.NoError(t, created.Close())
	content, err := os.ReadFile(path)
	require.NoError(t, err)

	server, owner := privateConfigServer(t), artifact.New()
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

	const bfd = "bfd {\n  profile fast { detect-multiplier 3; }\n  single-hop-session 192.0.2.9 { profile fast; }\n}\n"
	without := strings.Replace(unfinishedAdviceConfig, bfd, "", 1)
	require.NotEqual(t, unfinishedAdviceConfig, without)
	require.NoError(t, owner.ChangeStore(t.Context(), "reader", info.ID, func(target storage.Storage) error {
		ed, err := editor.NewIsolatedEditorWithStorage(target, "router.conf")
		if err != nil {
			return err
		}
		ed.SetSession(editor.NewEditSessionAt("reader", "local", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)))
		if err := ed.CopyListEntry([]string{"bfd"}, "profile", "fast", []string{"faster"}); err != nil {
			return err
		}
		if err := ed.Close(); err != nil {
			return err
		}
		return target.WriteFile("router.conf", []byte(without), 0o600)
	}))

	const session = "request config artifact session "
	selection := " artifact " + info.ID + " name router.conf"
	for _, save := range []string{"first save", "nothing new to save"} {
		response, err := privateConfigDispatch(t, server, session+"save"+selection, true)
		require.NoError(t, err, save)
		require.Equal(t, plugin.StatusDone, response.Status, response.Error)
		encoded, err := json.Marshal(response.Data)
		require.NoError(t, err)
		var answer struct {
			Warnings []string `json:"warnings"`
		}
		require.NoError(t, json.Unmarshal(encoded, &answer))
		require.Len(t, answer.Warnings, 1, "%s: %s", save, encoded)
		assert.Contains(t, answer.Warnings[0], "As things stand now, the next commit is refused:\n")
		assert.Contains(t, answer.Warnings[0], "you=copy bfd profile fast to bfd profile faster, committed=copy source missing\n")
		assert.Contains(t, answer.Warnings[0], session+"discard"+selection+" drops every change of the session")
		assert.NotContains(t, answer.Warnings[0], "force")
	}
}
