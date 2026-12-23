// Tests for a configuration that holds a line this build of Ze does not know.
//
// VALIDATES: the editor opens such a file and names the line, no commit drops
// it unless the operator forces the commit, and a file with no such line
// commits as before.
// PREVENTS: a line written by another Ze release disappearing from the file at
// the next commit, with no refusal and no warning.
// METHOD: a loose file on disk, opened as `ze config edit -f` opens it, with
// the commands typed through the Model. Each assertion on a loss reads the
// file, never the editor.
package cli

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
)

const (
	knownSetConfig = `set bgp router-id 1.2.3.4
set bgp session asn local 65000
set bgp peer peer1 connection remote ip 1.1.1.1
set bgp peer peer1 session asn remote 65001
`
	unknownSetLine = "set bgp peer peer1 no-such-setting red"
	// unknownSetConfig holds unknownSetLine on its line 5.
	unknownSetConfig = knownSetConfig + unknownSetLine + "\n"

	changeRouterID = "set bgp router-id 9.9.9.9"
)

// openLooseModel opens path as `ze config edit -f` does, and gives the model
// the terminal size that draws its first view. store may be nil.
func openLooseModel(t *testing.T, store storage.Storage, path string) *Model {
	t.Helper()
	ed, err := NewLooseFileEditor(store, path)
	require.NoError(t, err, "a file with an unknown line still opens")
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	model, ok := sized.(Model)
	require.True(t, ok)
	return &model
}

func typeCommand(t *testing.T, m *Model, line string) commandResult {
	t.Helper()
	result, err := m.dispatchCommand(line)
	require.NoError(t, err, line)
	return result
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// TestUnknownSetLineIsNamedAndKept is the SET file.
//
// MUTATION: without m.showUnknownLines() in NewModel the opening assertion is
// red. Without the append in validateCommit, `commit verify` calls the
// configuration valid. Without the refusal in commitContent and that append,
// `commit now` writes the file without the line.
func TestUnknownSetLineIsNamedAndKept(t *testing.T) {
	path := writeTestConfig(t, unknownSetConfig)
	m := openLooseModel(t, nil, path)

	assert.Contains(t, m.ViewportContent(), "line 5: "+unknownSetLine, "the opening view names the line")
	assert.Contains(t, m.ViewportContent(), commitNowForce, "the opening view says how to go on")
	assert.Len(t, m.ValidationWarnings(), 1)

	typeCommand(t, m, changeRouterID)
	assert.Contains(t, typeCommand(t, m, "commit verify").output, "line 5: "+unknownSetLine)

	refused := typeCommand(t, m, "commit now")
	assert.Contains(t, refused.output, "line 5: "+unknownSetLine)
	assert.Contains(t, refused.output, "commit blocked")
	assert.Equal(t, unknownSetConfig, fileText(t, path), "a refused commit leaves the file as it was")

	typeCommand(t, m, "save")
	assert.Equal(t, unknownSetConfig, fileText(t, path), "save writes the snapshot, never the file")
}

// TestUnknownSetLineForcedCommit accepts the loss.
//
// MUTATION: with false for true at commitSaveAndReload in cmdCommitForce the
// forced commit is refused. Without the warnings append in commitContent the
// status does not name the line. Without the reset in MarkCommittedContent the
// second commit is refused.
func TestUnknownSetLineForcedCommit(t *testing.T) {
	path := writeTestConfig(t, unknownSetConfig)
	m := openLooseModel(t, nil, path)

	typeCommand(t, m, changeRouterID)
	forced := typeCommand(t, m, commitNowForce)
	assert.Contains(t, forced.statusMessage, "line 5", "the forced commit says what it left out")
	written := fileText(t, path)
	assert.Contains(t, written, "9.9.9.9")
	assert.Contains(t, written, "65001", "every known line is kept")
	assert.NotContains(t, written, "no-such-setting")

	typeCommand(t, m, "set bgp router-id 8.8.8.8")
	typeCommand(t, m, "commit now")
	assert.Contains(t, fileText(t, path), "8.8.8.8", "the line is gone, so nothing blocks the next commit")
}

// TestUnknownLineCommitConfirmed proves the confirmed commit asks too, and that
// its abort brings the line back with its warning.
//
// MUTATION: without the append in validateCommit the first commit reaches the
// writer, whose refusal has no "commit blocked" header. With config.NewParser
// for parseEditingLines in Editor.rollback the last two assertions are red: the
// SET text is not parsed and no line is recorded.
func TestUnknownLineCommitConfirmed(t *testing.T) {
	path := writeTestConfig(t, unknownSetConfig)
	m := openLooseModel(t, newTestTreeStore(t, path), path)
	typeCommand(t, m, changeRouterID)

	_, err := m.dispatchCommand("commit confirmed 60")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "commit blocked")
	assert.Contains(t, err.Error(), "line 5: "+unknownSetLine)
	assert.Equal(t, unknownSetConfig, fileText(t, path))

	m.applyResult(typeCommand(t, m, "commit confirmed 60 force"))
	assert.NotContains(t, fileText(t, path), "no-such-setting")

	typeCommand(t, m, "commit abort")
	assert.Equal(t, unknownSetConfig, fileText(t, path))
	assert.True(t, m.editor.treeValid)
	assert.Len(t, m.editor.unknownLines, 1)
}

// TestUnknownHierarchicalLineIsNamedAndKept is the hierarchical file. Its
// parser refuses an unknown field, so the editor shows the text as it is and
// the refusal is an error, which force does not pass. It was so before the
// SET file was corrected: this test holds it there.
//
// MUTATION: without the commitValidationRefusal check in cmdCommit or in
// cmdCommitForce, that commit answers with no refusal in its output.
func TestUnknownHierarchicalLineIsNamedAndKept(t *testing.T) {
	content := strings.Replace(testValidBGPConfigSimplePeer, "  peer peer1 {\n",
		"  peer peer1 {\n    no-such-setting red\n", 1)
	require.Contains(t, content, "no-such-setting")
	path := writeTestConfig(t, content)
	m := openLooseModel(t, nil, path)

	assert.Contains(t, m.ViewportContent(), "no-such-setting red", "the opening view shows the line")
	require.NotEmpty(t, m.ValidationErrors())
	assert.Contains(t, m.ValidationErrors()[0].Message, "no-such-setting")

	m.editor.MarkDirty()
	for _, command := range []string{"commit now", commitNowForce} {
		assert.Contains(t, typeCommand(t, m, command).output, "no-such-setting", command)
		assert.Equal(t, content, fileText(t, path), command)
	}
	typeCommand(t, m, "save")
	assert.Equal(t, content, fileText(t, path))
}

// TestKnownSetFileCommitsWithoutNotice is the file with no unknown line.
//
// MUTATION: without the empty check in unknownLinesRefusal the view opens on a
// notice of 0 lines and the commit is refused.
func TestKnownSetFileCommitsWithoutNotice(t *testing.T) {
	path := writeTestConfig(t, knownSetConfig)
	m := openLooseModel(t, nil, path)
	assert.NotContains(t, m.ViewportContent(), "does not know")
	assert.Empty(t, m.ValidationWarnings())

	typeCommand(t, m, changeRouterID)
	typeCommand(t, m, "commit now")
	assert.Contains(t, fileText(t, path), "9.9.9.9")
}

// TestStoredWriteRefusesUnknownLine is the write with no operator at a prompt:
// `update bgp config` opens the stored configuration, edits it and calls Save.
//
// MUTATION: without the refusal in commitContent the writer publishes the
// configuration without the line.
func TestStoredWriteRefusesUnknownLine(t *testing.T) {
	path := writeTestConfig(t, unknownSetConfig)
	ed, err := NewEditorWithStorage(newTestTreeStore(t, path), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	published := false
	ed.SetCommitWriter(func(_, _ []byte) error {
		published = true
		return nil
	})
	require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))

	_, err = ed.Save()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "line 5: "+unknownSetLine)
	assert.False(t, published)
}

// TestDiscardWithUnknownLine: a discard drops the edit and keeps the warning.
//
// MUTATION: with parseConfigWithFormat for parseEditingLines in Discard the
// tree keeps the edit, and the next commit would write it.
func TestDiscardWithUnknownLine(t *testing.T) {
	ed, err := NewLooseFileEditor(nil, writeTestConfig(t, unknownSetConfig))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	require.Contains(t, ed.WorkingContent(), "9.9.9.9")

	require.NoError(t, ed.Discard())
	assert.NotContains(t, ed.WorkingContent(), "9.9.9.9")
	assert.Len(t, ed.unknownLines, 1)
}

// TestLoadReplaceDropsUnknownLines: the operator supplied the whole
// configuration, so the old file's unknown line blocks nothing.
//
// MUTATION: without the reset in LoadReplace the save is refused.
func TestLoadReplaceDropsUnknownLines(t *testing.T) {
	path := writeTestConfig(t, unknownSetConfig)
	ed, err := NewLooseFileEditor(nil, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	loaded, err := ed.ParseLoad(strings.Replace(knownSetConfig, "1.2.3.4", "9.9.9.9", 1), nil)
	require.NoError(t, err)
	require.NoError(t, ed.LoadReplace(nil, loaded))

	_, err = ed.Save()
	require.NoError(t, err)
	assert.Contains(t, fileText(t, path), "9.9.9.9")
}

// TestUnknownLineMasksSecret: the schema cannot mark the leaf, so the words do.
//
// MUTATION: without the IsCredentialKeyword branch of displayUnknownLine the
// second word of the quoted secret is shown; without the IsEncoded branch the
// recoverable $9$ value is.
func TestUnknownLineMasksSecret(t *testing.T) {
	quoted := displayUnknownLine(`set bgp peer peer1 old-secret "first second"`)
	assert.Contains(t, quoted, "set bgp peer peer1 old-secret ")
	assert.NotContains(t, quoted, "first")
	assert.NotContains(t, quoted, "second")

	encoded := displayUnknownLine(`set snmp old-community "$9$abcdef"`)
	assert.Contains(t, encoded, "set snmp old-community ")
	assert.NotContains(t, encoded, "abcdef")
}
