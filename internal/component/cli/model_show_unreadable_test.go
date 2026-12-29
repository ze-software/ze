// Related: model_commands_show.go -- the show and compare commands
// Related: editor_saved_draft.go -- the one reader of the shared draft

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// showDraftKey and showStoredKey are TCP MD5 keys, which every display masks.
const (
	showDraftKey  = "draft-md5-key-7f3e91"
	showStoredKey = "stored-md5-key-0c2a5d"
)

// showUnknownFieldSet is a configuration with a key and one field that this
// build does not know: the lenient parse reads it. No parse reads
// showUnparsedSet, which has a value out of its type, or showUnparsedTree,
// because the block form has no lenient parse.
const (
	showUnknownFieldSet = "set bgp router-id 1.2.3.4\n" +
		"set bgp peer peer1 connection md5 password " + showStoredKey + "\n" +
		"set bgp not-a-real-leaf 1\n"
	showUnparsedSet  = "set bgp router-id not-an-address\nset bgp session asn local 65000\n"
	showUnparsedTree = "bgp {\n\trouter-id 1.2.3.4\n\tnot-a-real-leaf 1\n}\n"
)

// showStoreFault is a store that does not answer for one name.
type showStoreFault struct {
	storage.Storage
	path string
}

func (s showStoreFault) ReadFile(path string) ([]byte, error) {
	if path == s.path {
		return nil, errDraftMedium
	}
	return s.Storage.ReadFile(path)
}

// showCommand is one command line of the editor, as its dispatcher splits it.
type showCommand struct {
	line    string
	args    []string
	filters []PipeFilter
}

func (c showCommand) run(m *Model) (commandResult, error) {
	if len(c.filters) == 0 {
		return m.cmdShow(c.args)
	}
	return m.cmdShowPipe(c.args, c.filters)
}

func showSavedCommands() []showCommand {
	compare := func(target string) PipeFilter { return PipeFilter{Type: cmdCompare, Arg: target} }
	set := PipeFilter{Type: cmdFormat, Arg: fmtConfig}
	saved := []string{srcSaved}
	return []showCommand{
		{"show saved", saved, nil},
		{"show saved | format config", saved, []PipeFilter{set}},
		{"show saved | implied", saved, []PipeFilter{{Type: cmdImplied}}},
		{"show saved | compare confirmed", saved, []PipeFilter{compare(srcConfirmed)}},
		{"show saved | compare confirmed | format config", saved, []PipeFilter{compare(srcConfirmed), set}},
		{"show | compare saved", nil, []PipeFilter{compare(srcSaved)}},
		{"show | compare saved | format config", nil, []PipeFilter{compare(srcSaved), set}},
		{"show confirmed | compare saved", []string{srcConfirmed}, []PipeFilter{compare(srcSaved)}},
	}
}

// showContexts are the root and an edit context that holds the key.
func showContexts() [][]string {
	return [][]string{nil, {"bgp", "peer", "peer1"}}
}

func showModelOf(t *testing.T, ed *Editor) *Model {
	t.Helper()
	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	return &model
}

// showDraftModel answers a session that saved a key and a new entry.
func showDraftModel(t *testing.T) (*Model, string) {
	t.Helper()
	ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
	require.NoError(t, ed.SetValue([]string{"bgp", "peer", "peer1", "connection", "md5"}, "password", showDraftKey))
	require.NoError(t, ed.CreateEntry(savedReuseDummy("extra")))
	require.NoError(t, ed.SaveDraft())
	draft := savedDraftText(t, ed)
	require.Contains(t, draft, "md5 password $9$", "the draft holds the key")
	require.Contains(t, draft, "\n# ze-held ", "the draft holds a record line")
	return showModelOf(t, ed), draft
}

// requireNothingShown checks that a refused command shows nothing.
func requireNothingShown(t *testing.T, result *commandResult) {
	t.Helper()
	assert.Empty(t, result.output)
	assert.Nil(t, result.configView)
}

// TestShowRefusesUnreadableDraft shows and compares a saved draft that cannot
// be read as one.
//
// VALIDATES: every command that shows or compares the draft answers the refusal
// of its one reader, with the command that clears the draft.
// PREVENTS: the raw file on the screen with every saved secret in it, and an
// unreadable draft shown as an empty or an absent one.
func TestShowRefusesUnreadableDraft(t *testing.T) {
	for _, tt := range []struct {
		name   string
		damage func(good string) (text string, line int)
	}{
		{"broken setting", func(good string) (string, int) {
			return good + "set no-such-setting 1\n", strings.Count(good, "\n") + 1
		}},
		{"empty text", func(string) (string, int) { return "", 0 }},
		{"no header", func(good string) (string, int) { return savedDraftSettings(good), 0 }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, good := showDraftModel(t)
			text, line := tt.damage(good)
			require.NotEqual(t, good, text)
			require.NoError(t, m.editor.store.WriteFile(DraftPath(m.editor.originalPath), []byte(text), 0o600))
			for _, context := range showContexts() {
				m.contextPath = context
				for _, command := range showSavedCommands() {
					t.Run(strings.Join(slices.Concat(context, []string{command.line}), " "), func(t *testing.T) {
						result, err := command.run(m)
						requireNothingShown(t, &result)
						savedDraftRefused(t, m.editor, err, line)
						assert.NotContains(t, err.Error(), showDraftKey)
						assert.NotContains(t, err.Error(), "$9$")
					})
				}
			}
		})
	}
}

// TestShowAbsentDraft asks for a draft that nobody saved.
//
// VALIDATES: "no saved draft" is the answer for a draft that is not there.
func TestShowAbsentDraft(t *testing.T) {
	ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
	m := showModelOf(t, ed)
	for _, command := range showSavedCommands() {
		t.Run(command.line, func(t *testing.T) {
			result, err := command.run(m)
			require.NoError(t, err)
			assert.Equal(t, noSavedDraft, result.output)
			assert.Nil(t, result.configView)
		})
	}
}

// TestShowDraftStoreFault asks for a draft from a store that does not answer.
//
// VALIDATES: the command is refused with the failure and the next step.
// PREVENTS: a store that fails taken for one with no saved draft.
func TestShowDraftStoreFault(t *testing.T) {
	m, _ := showDraftModel(t)
	m.editor.store = showStoreFault{Storage: m.editor.store, path: DraftPath(m.editor.originalPath)}
	for _, command := range showSavedCommands() {
		t.Run(command.line, func(t *testing.T) {
			result, err := command.run(m)
			requireNothingShown(t, &result)
			require.ErrorIs(t, err, errDraftMedium)
			refusal, found := errors.AsType[*opererr.Error](err)
			require.True(t, found)
			assert.Equal(t, "run show doctor", refusal.Fix())
		})
	}
}

// TestShowReadableDraftMasked shows a draft with a key and a record.
//
// VALIDATES: the draft is shown at the root and in a context, in each format,
// with the key masked and without the lines of the record.
func TestShowReadableDraftMasked(t *testing.T) {
	m, _ := showDraftModel(t)
	for _, context := range showContexts() {
		for _, format := range []string{fmtTree, fmtConfig} {
			for _, compareTarget := range []string{"", srcConfirmed} {
				t.Run(strings.Join(slices.Concat(context, []string{format, compareTarget}), " "), func(t *testing.T) {
					m.contextPath = context
					result, err := m.cmdShowDisplayWithSource(format, compareTarget, srcSaved)
					require.NoError(t, err)
					require.NotNil(t, result.configView)
					content := result.configView.content
					assert.Contains(t, content, config.SecretDataPlaceholder)
					assert.NotContains(t, content, showDraftKey)
					assert.NotContains(t, content, "$9$")
					assert.NotContains(t, content, "# ze-")
				})
			}
		}
	}
}

// requireSourceMasked checks one side of a view of showUnknownFieldSet.
func requireSourceMasked(t *testing.T, side string) {
	t.Helper()
	assert.Contains(t, side, config.SecretDataPlaceholder, "the setting of the key is shown")
	assert.NotContains(t, side, showStoredKey)
	assert.NotContains(t, side, "not-a-real-leaf", "a masked tree leaves the unknown field out")
}

// showCommittedModel answers a session whose committed configuration became
// text after the session opened.
func showCommittedModel(t *testing.T, text string) *Model {
	t.Helper()
	ed, _, configPath := newLoadSessionEditor(t, validBGPConfig)
	require.NoError(t, ed.store.WriteFile(configPath, []byte(text), 0o600))
	return showModelOf(t, ed)
}

// showFileModel answers an editor of a loose file that holds text.
func showFileModel(t *testing.T, text string) *Model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.conf")
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	ed, err := NewLooseFileEditor(nil, path)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck // Best effort cleanup.
	return showModelOf(t, ed)
}

// showRollbackModel answers a session whose rollback version 1 is text.
func showRollbackModel(t *testing.T, text string) *Model {
	t.Helper()
	ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
	require.NoError(t, ed.createBackup(text, nil))
	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.NotEmpty(t, backups)
	stored, err := ed.readBackupContent(backups[0].Path)
	require.NoError(t, err)
	require.Equal(t, text, string(stored), "rollback 1 is the version under test")
	return showModelOf(t, ed)
}

// TestShowUnknownFieldMasked shows and compares a committed configuration and a
// rollback version with one field that this build does not know.
//
// VALIDATES: the source is shown at the root and in a context, in each format,
// with its key masked.
// PREVENTS: one unknown field that puts the raw text on the screen with every
// secret in it.
func TestShowUnknownFieldMasked(t *testing.T) {
	committed := showCommittedModel(t, showUnknownFieldSet)
	rollback := showRollbackModel(t, showUnknownFieldSet)
	for _, context := range showContexts() {
		for _, format := range []string{fmtTree, fmtConfig} {
			t.Run(strings.Join(slices.Concat(context, []string{format}), " "), func(t *testing.T) {
				committed.contextPath, rollback.contextPath = context, context

				shown, err := committed.cmdShowDisplayWithSource(format, "", srcConfirmed)
				require.NoError(t, err)
				require.NotNil(t, shown.configView)
				requireSourceMasked(t, shown.configView.content)

				compared, err := committed.cmdShowDisplay(format, srcConfirmed)
				require.NoError(t, err)
				require.NotNil(t, compared.configView)
				requireSourceMasked(t, compared.configView.originalContent)

				version, err := rollback.cmdShowDisplay(format, "rollback 1")
				require.NoError(t, err)
				require.NotNil(t, version.configView)
				requireSourceMasked(t, version.configView.originalContent)
			})
		}
	}

	t.Run("in a file", func(t *testing.T) {
		shown, err := showFileModel(t, showUnknownFieldSet).cmdShow([]string{srcConfirmed})
		require.NoError(t, err)
		require.NotNil(t, shown.configView)
		requireSourceMasked(t, shown.configView.content)
	})
}

// TestShowUnparsedStaysVisible shows and compares a committed configuration and
// a rollback version that no parse accepts.
//
// VALIDATES: the operator sees the text as it is, to repair it: the rule that
// Editor.displayTreeOf states.
// PREVENTS: a broken configuration refused, or shown as an empty one.
func TestShowUnparsedStaysVisible(t *testing.T) {
	for name, text := range map[string]string{"set lines": showUnparsedSet, "blocks": showUnparsedTree} {
		t.Run(name, func(t *testing.T) {
			committed := showCommittedModel(t, text)
			rollback := showRollbackModel(t, text)
			for _, format := range []string{fmtTree, fmtConfig} {
				shown, err := committed.cmdShowDisplayWithSource(format, "", srcConfirmed)
				require.NoError(t, err)
				require.NotNil(t, shown.configView)
				assert.Equal(t, text, shown.configView.content)

				compared, err := committed.cmdShowDisplay(format, srcConfirmed)
				require.NoError(t, err)
				require.NotNil(t, compared.configView)
				assert.Equal(t, text, compared.configView.originalContent)

				version, err := rollback.cmdShowDisplay(format, "rollback 1")
				require.NoError(t, err)
				require.NotNil(t, version.configView)
				assert.Equal(t, text, version.configView.originalContent)
			}
		})
	}
}

// TestShowUnparsedHidesSecrets shows, by every route, a configuration that no
// parse accepts and that holds a key.
//
// VALIDATES: the damaged line stays on the screen and the key does not.
// PREVENTS: a broken configuration that puts every secret of the file on the
// screen.
func TestShowUnparsedHidesSecrets(t *testing.T) {
	const broken = "bgp {\n\trouter-id 1.2.3.4\n\tnot-a-real-leaf 1\n\tpeer peer1 { connection { md5 { password " +
		showStoredKey + "; } } }\n}\n"
	masked := func(t *testing.T, text string) {
		t.Helper()
		assert.Contains(t, text, "not-a-real-leaf 1")
		assert.Contains(t, text, config.SecretDataPlaceholder)
		assert.NotContains(t, text, showStoredKey)
	}

	committed := showCommittedModel(t, broken)
	shown, err := committed.cmdShowDisplayWithSource(fmtTree, "", srcConfirmed)
	require.NoError(t, err)
	masked(t, shown.configView.content)
	compared, err := committed.cmdShowDisplay(fmtTree, srcConfirmed)
	require.NoError(t, err)
	masked(t, compared.configView.originalContent)

	rollback, err := showRollbackModel(t, broken).cmdShowDisplay(fmtTree, "rollback 1")
	require.NoError(t, err)
	masked(t, rollback.configView.originalContent)

	path := filepath.Join(t.TempDir(), "broken.conf")
	require.NoError(t, os.WriteFile(path, []byte(broken), 0o600))
	ed, err := NewLooseFileEditor(nil, path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	masked(t, ed.DisplayContentAtPath(nil))
	masked(t, ed.DisplayOriginalContentAtPath(nil))
	masked(t, ed.activeContentAtPath(nil))
	assert.Contains(t, ed.WorkingContent(), showStoredKey, "what is written keeps the key")
}

// TestCompareWithUserOverRefusedValue compares with the changes of one user
// taken out, while the candidate holds a value that no parser accepts.
//
// VALIDATES: the baseline is the candidate without the changes of that user.
// PREVENTS: a baseline read back from its own text, which fails on such a value
// and put the whole text on the screen with its secrets.
func TestCompareWithUserOverRefusedValue(t *testing.T) {
	withKey := strings.Replace(validBGPConfig, "\t\tconnection {\n",
		"\t\tconnection {\n\t\t\tmd5 { password "+showStoredKey+"; }\n", 1)
	require.Contains(t, withKey, showStoredKey)
	ed, _, _ := newLoadSessionEditor(t, withKey)
	require.NoError(t, ed.SetValue([]string{"bgp", "peer", "peer1"}, "description", "changed-by-thomas"))
	ed.tree.GetContainer("bgp").Set("router-id", "not-an-address")

	result, err := showModelOf(t, ed).cmdShowDisplay(fmtTree, "thomas")
	require.NoError(t, err)
	require.NotNil(t, result.configView)
	assert.Contains(t, result.configView.content, "changed-by-thomas")
	assert.NotContains(t, result.configView.originalContent, "changed-by-thomas")
	for _, side := range []string{result.configView.content, result.configView.originalContent} {
		assert.NotContains(t, side, showStoredKey)
		assert.NotContains(t, side, "not-an-address", "what the user did not change is left out")
	}
}
