// Design: docs/architecture/config/change-file-structural-ops.md -- the record of a saved draft, seen from the commands
package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
)

// TestEditBackupUnreadableDraftNamesItsCommand opens a backup whose saved draft
// has no header, and runs the command that the session prints.
//
// VALIDATES: the session opens, says that the draft is not shown, and names the
// backup file in the command. Once that has run, the next session says nothing.
// PREVENTS: a command that removes the draft of the live store, where another
// configuration is edited.
func TestEditBackupUnreadableDraftNamesItsCommand(t *testing.T) {
	path := newBackupArtifact(t)
	store, err := openBackup(path, true)
	require.NoError(t, err)
	require.NoError(t, store.WriteFile("router.conf.draft", []byte("set bgp router-id 192.0.2.99\n"), 0o600))
	require.NoError(t, store.Close())
	t.Setenv("ZE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	notice := "the session never started"
	saved := runBackupSession
	t.Cleanup(func() { runBackupSession = saved })
	runBackupSession = func(ed *editor.Editor) int {
		notice = ed.DraftNotice()
		require.NoError(t, ed.Close())
		return exitOK
	}
	open := func() {
		t.Helper()
		code, stderr := captureStderr(t, func() int {
			return cmdEditWithStorage(nil, []string{"--backup", path, "router.conf"})
		})
		require.Equal(t, exitOK, code, stderr)
	}

	open()
	_, fix, found := strings.Cut(notice, "\nfix: ze data ")
	require.True(t, found, notice)
	require.Equal(t, "--path "+path+" rm file/active/router.conf.draft\n", fix)

	code, stderr := captureStderr(t, func() int { return storagecli.Run(strings.Fields(fix)) })
	require.Equal(t, exitOK, code, stderr)
	open()
	assert.Empty(t, notice)
}

// TestValidatePendingDraftWithRecord validates a saved draft with and without
// its record.
//
// VALIDATES: AC-24: `ze config validate --pending` answers the same for both.
// PREVENTS: the record of a draft reported as an error of the configuration.
func TestValidatePendingDraftWithRecord(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(validConfig)
	require.NoError(t, err)
	draft, err := config.SerializeDraft(tree, config.NewMetaTree(), &config.DraftRecord{Held: []config.StructuralOp{{
		Type: config.StructuralOpRename, User: "thomas", Source: "ssh",
		ParentPath: config.EditTokens{"bgp"}, ListName: "peer", OldKey: "peer0", NewKey: "peer1",
	}}}, schema)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(draft, "# ze-draft\n# ze-held #thomas @ssh rename bgp peer peer0 to peer1\n"), draft)

	path := filepath.Join(t.TempDir(), "router.conf")
	validate := func(content string) string {
		t.Helper()
		require.NoError(t, os.WriteFile(path+".draft", []byte(content), 0o600))
		code, answer := captureDiffStdout(t, func() int { return cmdValidate([]string{"--pending", path}) })
		require.Equal(t, exitOK, code, answer)
		return answer
	}
	// Two plain comments keep the numbers of the lines the same.
	assert.Equal(t, validate("#\n#\n"+config.SerializeSet(tree, schema)), validate(draft))
}
