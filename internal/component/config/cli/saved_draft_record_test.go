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
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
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
	require.NoError(t, os.WriteFile(path, []byte(validConfig), 0o600))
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

// TestValidatePendingReadsSavedOperations moves a member of a list by a delete
// and an insert, saves, and reads what validation judges.
//
// VALIDATES: AC-24: validation of a saved draft judges the configuration it
// stands for, with the member that was inserted again.
// PREVENTS: a verdict on the settings in the draft alone, which lack it, or on
// the committed file, which has it at its old place.
func TestValidatePendingReadsSavedOperations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.conf")
	members := []string{"192.0.2.1/24", "192.0.2.2/30"}
	parent := []string{"interface", "ethernet", "eth9", "unit", "0", "ipv4"}
	committed := "set interface ethernet eth9 unit 0 ipv4 address [ " + strings.Join(members, " ") + " ]\n"
	require.NoError(t, os.WriteFile(path, []byte(committed), 0o600))
	store := storage.CreateMemory()
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile("router.conf", []byte(committed), 0o600))
	ed, err := editor.NewEditorWithStorage(store, "router.conf")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	ed.SetSession(editor.NewEditSession("thomas", "ssh"))
	require.NoError(t, ed.DeleteByPath(append(append([]string{}, parent...), "address", members[0])))
	require.NoError(t, ed.InsertLeafListValue(parent, "address", members[0], config.InsertAfter, members[1]))
	require.NoError(t, ed.SaveDraft())
	draft, err := store.ReadFile(editor.DraftPath("router.conf"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path+".draft", draft, 0o600))

	judged, _, refusal := readValidationSource(command.RouteLocal, nil, path, true)
	require.Nil(t, refusal)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewSetParser(schema).Parse(string(judged))
	require.NoError(t, err)
	node := tree.GetContainer("interface")
	require.NotNil(t, node)
	node = node.GetList("ethernet")["eth9"].GetList("unit")["0"].GetContainer("ipv4")
	require.NotNil(t, node)
	assert.Equal(t, []string{members[1], members[0]}, node.GetSlice("address"))
}
