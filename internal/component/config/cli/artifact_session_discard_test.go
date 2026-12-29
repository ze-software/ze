// Design: docs/architecture/web-interface.md -- a discard in an artifact that would take somebody else's change
// Related: artifact_session.go -- artifactDiscardRefusal, artifactSessionCommands
// Related: artifact_session_advice_test.go -- unfinishedAdviceConfig, unfinishedAdviceRefusal

package cli

import (
	"encoding/json"
	"errors"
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
	"github.com/ze-software/ze/pkg/zefs"
)

// artifactDiscardFixture uploads an artifact of unfinishedAdviceConfig, runs
// prepare on its store, and answers its id.
func artifactDiscardFixture(t *testing.T, prepare func(store storage.Storage) error) (*pluginserver.Server, *artifact.Owner, string) {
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
	require.NoError(t, owner.ChangeStore(t.Context(), "reader", info.ID, prepare))
	return server, owner, info.ID
}

// artifactDiscardLogin has a login of user from origin make edit in store, on
// top of what everybody saved there.
func artifactDiscardLogin(store storage.Storage, user, origin string, edit func(ed *editor.Editor) error) error {
	ed, err := editor.NewEditorWithStorage(store, "router.conf")
	if err != nil {
		return err
	}
	ed.SetSession(editor.NewEditSessionAt(user, origin, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)))
	ed.SetOfflinePromotion()
	if ed.HasDraft() && !ed.LoadDraft() {
		return errors.New("the saved draft of the fixture was not loaded")
	}
	return errors.Join(edit(ed), ed.Close())
}

// artifactDiscardCopy saves the copy that the tests discard.
func artifactDiscardCopy(store storage.Storage) error {
	return artifactDiscardLogin(store, "reader", "local", func(ed *editor.Editor) error {
		if err := ed.CopyListEntry([]string{"bfd"}, "profile", "fast", []string{"faster"}); err != nil {
			return err
		}
		return ed.SaveDraft()
	})
}

// artifactDiscardSet has a login set the multiplier in the copied entry.
func artifactDiscardSet(store storage.Storage, user, origin, value string, save bool) error {
	return artifactDiscardLogin(store, user, origin, func(ed *editor.Editor) error {
		if err := ed.SetValue([]string{"bfd", "profile", "faster"}, "detect-multiplier", value); err != nil {
			return err
		}
		if !save {
			return nil
		}
		return ed.SaveDraft()
	})
}

// artifactDiscardFiles answers every active file of the artifact, by key.
func artifactDiscardFiles(t *testing.T, owner *artifact.Owner, id string) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, owner.ViewStore(t.Context(), "reader", id, func(store storage.Storage) error {
		keys, err := store.ListKeys(zefs.KeyFileActive.Prefix())
		if err != nil {
			return err
		}
		for _, key := range keys {
			content, err := store.ReadKey(key)
			if err != nil {
				return err
			}
			files[key] = string(content)
		}
		return nil
	}))
	return files
}

// artifactDiscardRun runs line, which has to succeed, and answers its data.
func artifactDiscardRun(t *testing.T, server *pluginserver.Server, line string) string {
	t.Helper()
	response, err := privateConfigDispatch(t, server, line, true)
	require.NoError(t, err, line)
	require.NotNil(t, response)
	require.Equal(t, plugin.StatusDone, response.Status, "%s: %s", line, response.Error)
	encoded, err := json.Marshal(response.Data)
	require.NoError(t, err)
	return string(encoded)
}

// TestArtifactSessionDiscardRefused discards in an artifact a copy in which
// somebody else has a change, runs each command that the refusal prints, and
// discards again.
//
// VALIDATES: AC-35, the artifact: the refusal changes nothing, lists the change,
// and prints one command for each file that holds it, the draft last. Each of
// them is needed, and after the last one the same discard succeeds.
// PREVENTS: advice to type `discard force`, which an artifact session cannot
// take, a promise to tell the others, and the removal of a draft that holds
// nothing of theirs.
func TestArtifactSessionDiscardRefused(t *testing.T) {
	const (
		draft     = "file/active/router.conf.draft"
		changes   = "file/active/router.conf.change."
		draftGoes = "the saved draft, with every setting saved in it, yours and those of others"
		damaged   = "#marie @ssh %2026-10-10T01:02:03Z create-entry\n"
	)
	for _, test := range []struct {
		name    string
		prepare func(store storage.Storage) error
		says    []string
		keys    []string
	}{
		{
			name: "not saved",
			prepare: func(store storage.Storage) error {
				return artifactDiscardSet(store, "marie", "local", "5", false)
			},
			says: []string{"in which marie changed settings", "these changes of marie would be lost with it:\n",
				"bfd profile faster detect-multiplier 5", "run the command below, and then the same discard again",
				"the command removes the change file of marie"},
			keys: []string{changes + "marie"},
		},
		{
			name: "saved",
			prepare: func(store storage.Storage) error {
				return artifactDiscardSet(store, "marie", "local", "5", true)
			},
			says: []string{"in which marie changed settings", "bfd profile faster detect-multiplier 5",
				"the command removes " + draftGoes},
			keys: []string{draft},
		},
		{
			name: "one saved, one not",
			prepare: func(store storage.Storage) error {
				return artifactDiscardLogin(store, "marie", "local", func(ed *editor.Editor) error {
					copied := []string{"bfd", "profile", "faster"}
					if err := ed.SetValue(copied, "detect-multiplier", "5"); err != nil {
						return err
					}
					if err := ed.SaveDraft(); err != nil {
						return err
					}
					return ed.SetValue(copied, "detect-multiplier", "7")
				})
			},
			says: []string{"in which marie changed settings", "bfd profile faster detect-multiplier 7",
				"to remove the change file of marie", "the last command removes " + draftGoes},
			keys: []string{changes + "marie", draft},
		},
		{
			name: "two colleagues",
			prepare: func(store storage.Storage) error {
				if err := artifactDiscardSet(store, "bob", "local", "5", true); err != nil {
					return err
				}
				return artifactDiscardSet(store, "marie", "local", "7", false)
			},
			says: []string{"in which bob and marie changed settings", "these changes of bob would be lost with it:\n",
				"these changes of marie would be lost with it:\n", "the last command removes " + draftGoes},
			keys: []string{changes + "marie", draft},
		},
		{
			name: "another login of the account",
			prepare: func(store storage.Storage) error {
				return artifactDiscardSet(store, "reader", "ssh", "5", false)
			},
			says: []string{"in which another login of yours changed settings",
				"the command removes your change file, with every change that is not saved, in any login of yours"},
			keys: []string{changes + "reader"},
		},
		{
			name: "a change file that cannot be read",
			prepare: func(store storage.Storage) error {
				return store.WriteFile(editor.ChangePath("router.conf", "marie"), []byte(damaged), 0o600)
			},
			says: []string{"the pending changes of marie cannot be read",
				"the change file of marie cannot be read, so what is in it cannot be listed"},
			keys: []string{changes + "marie"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			server, owner, id := artifactDiscardFixture(t, func(store storage.Storage) error {
				if err := artifactDiscardCopy(store); err != nil {
					return err
				}
				return test.prepare(store)
			})
			selection := " artifact " + id + " name router.conf"
			discard := "request config artifact session discard" + selection
			before := artifactDiscardFiles(t, owner, id)

			refusal := unfinishedAdviceRefusal(t, server, discard)
			assert.Equal(t, before, artifactDiscardFiles(t, owner, id), "a refused discard changes nothing")
			assert.Contains(t, refusal, "takes away the entry bfd profile faster, ")
			for _, text := range test.says {
				assert.Contains(t, refusal, text)
			}
			for _, text := range []string{"discard force", "discard all", "confirm", "They are told", "stays as it is", "create-entry", "show doctor"} {
				assert.NotContains(t, refusal, text)
			}

			var commands, expected []string
			for line := range strings.Lines(refusal) {
				if _, typed, found := strings.Cut(line, ": ze "); found {
					commands = append(commands, strings.TrimSpace(typed))
				}
			}
			for _, key := range test.keys {
				expected = append(expected, "request config artifact key delete artifact "+id+" key "+key)
			}
			require.Equal(t, expected, commands, refusal)
			for i, line := range commands {
				if i != 0 {
					unfinishedAdviceRefusal(t, server, discard) // The commands before are not enough.
				}
				artifactDiscardRun(t, server, line)
			}

			artifactDiscardRun(t, server, discard)
			assert.NotContains(t, artifactDiscardRun(t, server, "request config artifact session changes"+selection), "faster")
			committed, err := owner.Config(t.Context(), "reader", id, "router.conf")
			require.NoError(t, err)
			assert.Equal(t, unfinishedAdviceConfig, string(committed))
		})
	}
}

// TestArtifactSessionCheckCommand runs the command that an artifact session names
// when something is wrong with the store.
//
// VALIDATES: the dispatcher takes it, and it checks this artifact.
// PREVENTS: `run show doctor`, which checks the store of the daemon.
func TestArtifactSessionCheckCommand(t *testing.T) {
	server, _, id := artifactDiscardFixture(t, artifactDiscardCopy)
	line, found := strings.CutPrefix(artifactSessionCommands(id, "router.conf").Check, "ze ")
	require.True(t, found)
	require.Equal(t, "show config artifact check artifact "+id, line)
	assert.Contains(t, artifactDiscardRun(t, server, line), `"path":"artifact `+id+`"`)
}

// TestArtifactSessionOwnChangeFileUnreadable damages the change file of the user,
// who also saved a change, and runs a save and then the command that its refusal
// prints.
//
// VALIDATES: AC-19: the refusal names the file and `session discard`, holds nothing
// of the damaged line, and changes nothing. That discard drops the damaged file
// and the saved change, as the refusal says, and a save works after it.
// PREVENTS: an artifact session that names only commands of the browser and of the
// configuration editor, and has no way out of its own, and a saved change that a
// later commit publishes after its owner dropped it.
func TestArtifactSessionOwnChangeFileUnreadable(t *testing.T) {
	const secret = "private-unparseable-secret"
	changeKey := zefs.KeyFileActive.Key("router.conf.change.reader")
	server, owner, id := artifactDiscardFixture(t, func(store storage.Storage) error {
		if err := artifactDiscardCopy(store); err != nil {
			return err
		}
		if err := artifactDiscardSet(store, "reader", "local", "7", false); err != nil {
			return err
		}
		content, err := store.ReadKey(changeKey)
		if err != nil {
			return err
		}
		return store.WriteKey(changeKey, append(content, "set \""+secret+"\n"...))
	})
	before := artifactDiscardFiles(t, owner, id)
	commands := artifactSessionCommands(id, "router.conf")

	refusal := unfinishedAdviceRefusal(t, server, strings.TrimPrefix(commands.Save, "ze "))
	assert.Contains(t, refusal, changeKey+" cannot be read")
	assert.True(t, strings.HasSuffix(refusal, "\nfix: "+commands.DiscardAll), refusal)
	assert.NotContains(t, refusal, secret)
	assert.NotContains(t, refusal, "/show/")
	assert.Equal(t, before, artifactDiscardFiles(t, owner, id))

	artifactDiscardRun(t, server, strings.TrimPrefix(commands.DiscardAll, "ze "))
	after := artifactDiscardFiles(t, owner, id)
	assert.NotContains(t, after, changeKey)
	assert.NotContains(t, after, zefs.KeyFileActive.Key("router.conf.draft"), "the saved copy is dropped too")
	artifactDiscardRun(t, server, strings.TrimPrefix(commands.Save, "ze "))
}
