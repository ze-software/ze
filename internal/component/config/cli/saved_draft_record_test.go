// Design: docs/architecture/config/change-file-structural-ops.md -- the record of a saved draft, seen from the commands
package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// TestEditBackupUnreadableDraftNamesItsCommand opens a backup whose saved draft
// has no header, and types the commands that the session prints.
//
// VALIDATES: AC-20: the session opens, says that the draft is not shown, and names
// the command. Typed in that session, it asks and removes nothing. The command that
// the question names removes the draft from the backup, and the next session says
// nothing.
// PREVENTS: a command that a backup session does not take, and one that leaves the
// draft in the backup.
func TestEditBackupUnreadableDraftNamesItsCommand(t *testing.T) {
	const unreadable = "set bgp router-id 192.0.2.99\n"
	path := newBackupArtifact(t)
	store, err := openBackup(path, true)
	require.NoError(t, err)
	require.NoError(t, store.WriteFile("router.conf.draft", []byte(unreadable), 0o600))
	require.NoError(t, store.Close())
	t.Setenv("ZE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	var notice, line string
	var answer error
	saved := runBackupSession
	t.Cleanup(func() { runBackupSession = saved })
	runBackupSession = func(ed *editor.Editor) int {
		notice = ed.DraftNotice()
		if line != "" {
			answer = typeInBackupSession(t, ed, line)
		}
		require.NoError(t, ed.Close())
		return exitOK
	}
	// open runs one session that types typed, unless it is empty.
	open := func(typed string) {
		t.Helper()
		notice, line, answer = "the session never started", typed, nil
		code, stderr := captureStderr(t, func() int {
			return cmdEditWithStorage(nil, []string{"--backup", path, "router.conf"})
		})
		require.Equal(t, exitOK, code, stderr)
	}
	readDraft := func() (string, error) {
		t.Helper()
		backup, err := openBackup(path, false)
		require.NoError(t, err)
		defer func() { require.NoError(t, backup.Close()) }()
		draft, err := backup.ReadFile("router.conf.draft")
		return string(draft), err
	}

	open("")
	assert.Contains(t, notice, "router.conf.draft cannot be read")
	_, fix, found := strings.Cut(notice, "\nfix: ")
	require.True(t, found, notice)
	require.Equal(t, "discard saved all\n", fix)

	open(strings.TrimSuffix(fix, "\n"))
	require.Error(t, answer, "it asks first")
	_, confirm, found := strings.Cut(answer.Error(), "\nfix: ")
	require.True(t, found, answer.Error())
	require.Equal(t, "discard force saved all", confirm)
	draft, err := readDraft()
	require.NoError(t, err)
	require.Equal(t, unreadable, draft, "the question removes nothing")

	open(confirm)
	require.NoError(t, answer)
	_, err = readDraft()
	require.ErrorIs(t, err, fs.ErrNotExist)

	open("")
	assert.Empty(t, notice)
}

// typeInBackupSession types line in the model that a backup session runs
// (runBackupModel), and answers the error on its screen.
func typeInBackupSession(t *testing.T, ed *editor.Editor, line string) error {
	t.Helper()
	model, err := editor.NewModel(ed, editor.FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	defer func() { require.NoError(t, model.Close()) }()
	model.SetInput(line)
	next, run := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	entered, ok := next.(editor.Model)
	require.True(t, ok, "Enter returned %T", next)
	require.NotNil(t, run, "Enter ran no command")
	next, _ = entered.Update(run())
	answered, ok := next.(editor.Model)
	require.True(t, ok, "the result returned %T", next)
	return answered.Error()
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
