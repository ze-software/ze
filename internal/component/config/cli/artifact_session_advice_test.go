// Design: docs/architecture/config/change-file-structural-ops.md -- an artifact session after a commit that did not finish
// Related: artifact_session.go -- artifactSessionOperation, artifactSessionCommands
// Related: artifact_session_unfinished_test.go -- a candidate in an artifact is no running commit
// Related: config_validation_source.go -- pendingConfiguration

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
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const unfinishedAdviceConfig = `bgp {
  router-id 1.2.3.4;
  session { asn { local 65000; } }
  peer peer1 {
    connection { remote { ip 10.0.0.1; } local { ip auto; } }
    session { asn { remote 65001; } }
  }
}
bfd {
  profile fast { detect-multiplier 3; }
  single-hop-session 192.0.2.9 { profile fast; }
}
`

func unfinishedAdviceProfile(ed *editor.Editor) error {
	if err := ed.CopyListEntry([]string{"bfd"}, "profile", "fast", []string{"faster"}); err != nil {
		return err
	}
	return ed.SetValue([]string{"bfd", "single-hop-session", "192.0.2.9"}, "profile", "faster")
}

func unfinishedAdvicePeer(ed *editor.Editor) error {
	if err := ed.CopyListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"}); err != nil {
		return err
	}
	return ed.SetValue([]string{"bgp", "peer", "peer2", "connection", "remote"}, "ip", "10.0.0.2")
}

// unfinishedAdviceStage has an earlier session of the account in store make
// edit, and stage a commit that nobody publishes.
func unfinishedAdviceStage(store storage.Storage, edit func(ed *editor.Editor) error) error {
	ed, err := editor.NewIsolatedEditorWithStorage(store, "router.conf")
	if err != nil {
		return err
	}
	ed.SetSession(editor.NewEditSessionAt("reader", "local", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)))
	if err := edit(ed); err != nil {
		return err
	}
	if _, _, err := ed.CommitSessionCandidate(time.Now()); err != nil {
		return err
	}
	return ed.Close()
}

// unfinishedAdviceArtifact uploads an artifact of unfinishedAdviceConfig with
// the unfinished commit of edit in it, and answers its id.
func unfinishedAdviceArtifact(t *testing.T, edit func(ed *editor.Editor) error) (*pluginserver.Server, *artifact.Owner, string) {
	t.Helper()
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
	require.NoError(t, owner.ChangeStore(t.Context(), "reader", info.ID, func(target storage.Storage) error {
		return unfinishedAdviceStage(target, edit)
	}))
	return server, owner, info.ID
}

// unfinishedAdviceRefusal runs line, which has to fail, and answers the text of
// the refusal.
func unfinishedAdviceRefusal(t *testing.T, server *pluginserver.Server, line string) string {
	t.Helper()
	response, err := privateConfigDispatch(t, server, line, true)
	if err != nil {
		return err.Error()
	}
	require.NotNil(t, response)
	require.Equal(t, plugin.StatusError, response.Status, line)
	return response.Error
}

// TestArtifactCommitAsksWithItsOwnCommands commits in an artifact after a commit
// that nobody published, and then runs the command that the refusal names.
//
// VALIDATES: the commit asks before it validates, and lists the copy. The fix is
// a command of `ze` that names the artifact and the configuration, and running
// it publishes the copy with the setting that needs it.
// PREVENTS: advice to type `commit now force` or `discard <path>`, which are no
// commands of an artifact, and a forced commit refused over a reference that it
// would have satisfied.
func TestArtifactCommitAsksWithItsOwnCommands(t *testing.T) {
	for _, test := range []struct {
		name   string
		edit   func(ed *editor.Editor) error
		listed string
		copied string
	}{
		{"copied BFD profile and a session on it", unfinishedAdviceProfile, "+ copy bfd profile fast to bfd profile faster", "bfd profile faster detect-multiplier 3"},
		{"copied peer and its address", unfinishedAdvicePeer, "+ copy bgp peer peer1 to bgp peer peer2", "bgp peer peer2 session asn remote 65001"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server, owner, id := unfinishedAdviceArtifact(t, test.edit)
			const session = "request config artifact session "
			selection := " artifact " + id + " name router.conf"
			refusal := unfinishedAdviceRefusal(t, server, session+"commit"+selection)
			require.Contains(t, refusal, "an earlier commit of yours did not finish, so nothing was committed")
			assert.Contains(t, refusal, test.listed)
			assert.NotContains(t, refusal, "commit now")
			assert.NotContains(t, refusal, "discard all")

			_, fix, found := strings.Cut(refusal, "\nfix: ze ")
			require.True(t, found, refusal)
			force, discard, found := strings.Cut(fix, ", or ze ")
			require.True(t, found, fix)
			require.Equal(t, session+"commit"+selection+" force", force)
			require.Equal(t, session+"discard"+selection, strings.TrimSpace(discard))

			response, err := privateConfigDispatch(t, server, force, true)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, response.Status, response.Error)
			encoded, err := json.Marshal(response.Data)
			require.NoError(t, err)
			assert.Contains(t, string(encoded), `"committed":true`)
			committed, err := owner.Config(t.Context(), "reader", id, "router.conf")
			require.NoError(t, err)
			assert.Contains(t, string(committed), test.copied)
		})
	}
}

// TestValidatePendingHasUnfinishedOperations validates a saved draft that holds
// a commit whose end nobody knows.
//
// VALIDATES: `ze config validate --pending` judges the draft with the copy that
// is saved in it.
// PREVENTS: a saved draft reported as invalid, because the setting that names
// the copy is judged without it.
func TestValidatePendingHasUnfinishedOperations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.conf")
	store := storage.CreateMemory()
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile("router.conf", []byte(unfinishedAdviceConfig), 0o600))
	require.NoError(t, unfinishedAdviceStage(store, unfinishedAdviceProfile))
	draft, err := store.ReadFile(editor.DraftPath("router.conf"))
	require.NoError(t, err)
	require.Contains(t, string(draft), "# ze-publishing")
	require.NoError(t, os.WriteFile(path, []byte(unfinishedAdviceConfig), 0o600))
	require.NoError(t, os.WriteFile(path+".draft", draft, 0o600))

	judged, _, refusal := readValidationSource(command.RouteLocal, nil, path, true)
	require.Nil(t, refusal)
	assert.Contains(t, string(judged), "bfd profile faster detect-multiplier 3")
	assert.Contains(t, string(judged), "bfd single-hop-session 192.0.2.9 profile faster")
}

// TestLineCorrectionNamesItsStore: a line this build does not know is corrected
// where the configuration is, which for a backup and an artifact is not the store
// of the daemon.
//
// VALIDATES: AC-49: each text names its own store, and quotes a name with a space.
// PREVENTS: a fix that imports the copy into the configuration of the daemon, or
// that writes it over a file of the same name in the current folder.
func TestLineCorrectionNamesItsStore(t *testing.T) {
	backup := backupLineCorrection("my backup.zefs", "router.conf")
	assert.Contains(t, backup, "`mkdir corrected && ze data --path \"my backup.zefs\" cat file/active/router.conf > corrected/router.conf`")
	assert.Contains(t, backup, "`ze data --path \"my backup.zefs\" import corrected/router.conf`")
	artifact := artifactLineCorrection("a1", "router.conf")
	assert.Contains(t, artifact, "`ze request config artifact import artifact a1 name router.conf transfer <token>`")
}
