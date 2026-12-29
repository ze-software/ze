// Design: docs/architecture/config/change-file-structural-ops.md -- the removal of a saved draft that nobody can read
// Related: editor_discard_draft.go -- discardSaved
// Related: editor_commit_note_test.go -- noteStopStore
// Related: editor_unreadable_change_saved_test.go -- unreadSavedDamage

package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/audit"
)

const (
	clearDraftSecret = "draft-secret-value"
	clearDraftHeader = "# ze-draft\n"
	clearDraftNote   = "# ze-publishing thomas@ssh%2024-12-27T10:00:00Z none unknown\n"
	clearDraftHeld   = "# ze-held #marie @ssh %2024-12-27T10:00:00Z rename interface dummy target to moved\n"
	clearDraftSet    = "#alice @ssh %2024-12-27T10:00:00Z set bgp router-id " + noteSecondRouter + "\n"
	clearDraftBroken = "set no-such-setting " + clearDraftSecret + "\n"

	clearDraftOthers = ", and others can be missing from this list, because a line whose start cannot be read names nobody" + clearDraftStays
	clearDraftStays  = ". Changes that were not saved stay pending"
	clearDraftEarly  = ". An earlier commit may already have been applied, and Ze will not ask about it again"
)

// clearDraftStart stores text as the saved draft, and opens a session of thomas
// over it that has a router id of noteFirstRouter pending.
func clearDraftStart(t *testing.T, text string) (*Editor, *resumeStopStore) {
	t.Helper()
	store, stopping, configPath := noteStopStore(t, overriddenStored)
	require.NoError(t, store.WriteFile(DraftPath(configPath), []byte(text), 0o600))
	ed := resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart)
	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	return ed, stopping
}

// clearDraftAsk types `discard saved all`, and checks that it changed nothing.
func clearDraftAsk(t *testing.T, ed *Editor) *contract.DiscardQuestion {
	t.Helper()
	draft := noteStored(t, ed.store, DraftPath(ed.originalPath))
	changes := noteStored(t, ed.store, ChangePath(ed.originalPath, "thomas"))
	warning, err := ed.DiscardPending(contract.DiscardRequest{Saved: true})
	assert.Empty(t, warning)
	question := &contract.DiscardQuestion{}
	require.ErrorAs(t, err, &question)
	assert.Equal(t, draft, noteStored(t, ed.store, DraftPath(ed.originalPath)))
	assert.Equal(t, changes, noteStored(t, ed.store, ChangePath(ed.originalPath, "thomas")))
	assert.Empty(t, ed.TakeDiscardAudit(), "nothing was removed")
	return question
}

// TestDraftUnreadable damages a saved draft in one place, and removes it as the
// refusals say.
//
// VALIDATES: AC-20: every refusal names `discard saved all`. Its question gives the
// line, the users that are named, and the earlier commit exactly when one can be
// noted. The confirmed command removes the draft, keeps what was not saved, and
// a save works again.
// PREVENTS: a draft that only a stopped daemon lets go, a question that shows a
// secret, and a commit that Ze forgets without a word.
func TestDraftUnreadable(t *testing.T) {
	for _, tt := range []struct {
		name, text, why, users string
	}{
		{
			"broken setting", clearDraftHeader + clearDraftHeld + clearDraftSet + clearDraftBroken,
			"line 4 of it cannot be read. It names alice, marie" + clearDraftOthers, "alice, marie",
		},
		{
			"broken setting and a readable note", clearDraftHeader + clearDraftNote + clearDraftHeld + clearDraftSet + clearDraftBroken,
			"line 5 of it cannot be read. It names alice, marie, thomas" + clearDraftOthers + clearDraftEarly, "alice, marie, thomas",
		},
		{
			"broken record line", clearDraftHeader + strings.Replace(clearDraftHeld, "#marie", "marie", 1) + clearDraftSet,
			"line 2 of it cannot be read. It names alice" + clearDraftOthers + clearDraftEarly, "alice",
		},
		{
			"broken note", clearDraftHeader + strings.Replace(clearDraftNote, " unknown", "", 1) + clearDraftSet,
			"line 2 of it cannot be read. It names alice, thomas" + clearDraftOthers + clearDraftEarly, "alice, thomas",
		},
		{
			"no header", clearDraftSet,
			"it does not start as a saved draft does. It names alice" + clearDraftOthers + clearDraftEarly, "alice",
		},
		{
			"no user", clearDraftHeader + clearDraftBroken,
			"line 2 of it cannot be read. It names no user that can be read" + clearDraftStays, "no user that can be read",
		},
		{
			"a name that is no user", clearDraftHeader + strings.Replace(clearDraftSet, "alice", "al/ice", 1) + clearDraftBroken,
			"line 3 of it cannot be read. It names no user that can be read" + clearDraftStays, "no user that can be read",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ed, _ := clearDraftStart(t, tt.text)
			path := DraftPath(ed.originalPath)
			assert.True(t, strings.HasSuffix(ed.DraftNotice(), "\nfix: discard saved all\n"), ed.DraftNotice())
			for name, err := range map[string]error{"save": ed.SaveDraft(), "discard all": ed.DiscardSessionPath(nil)} {
				require.ErrorIs(t, err, errDraftUnreadable, name)
				assert.True(t, strings.HasSuffix(err.Error(), "\nfix: discard saved all"), err.Error())
				assert.NotContains(t, err.Error(), "daemon", name)
			}

			question := clearDraftAsk(t, ed)
			assert.Equal(t, "removing the saved draft "+path+" drops what every user saved in it, so nothing was removed", question.Problem)
			assert.Equal(t, tt.why, question.Why)
			assert.Equal(t, "discard force saved all", question.Command)
			assert.NotContains(t, question.Error(), clearDraftSecret)

			warning, err := ed.DiscardPending(question.Request.Forced())
			require.NoError(t, err)
			assert.Empty(t, warning)
			assert.Empty(t, noteStored(t, ed.store, path))
			assert.Equal(t, "cleared the unreadable saved draft "+path+"; settings of: "+tt.users, ed.TakeDiscardAudit())
			assert.Empty(t, ed.TakeDiscardAudit(), "once")
			assert.Empty(t, ed.DraftNotice())
			assert.Equal(t, []string{noteFirstRouter}, overriddenRouters(ed))
			changed, _ := ed.checkDraftChanged()
			assert.False(t, changed, "its own removal is no news")

			_, err = ed.DiscardPending(contract.DiscardRequest{Saved: true, Force: true})
			require.ErrorContains(t, err, "there is no saved draft to remove\n")
			require.NoError(t, ed.SaveDraft())
			saved := noteStored(t, ed.store, path)
			assert.Contains(t, saved, noteFirstRouter)
			assert.NotContains(t, saved, noteSecondRouter)
		})
	}
}

// TestDraftUnreadableKeepsItsOwnCommand names another command for the removal, as
// an artifact session does.
//
// VALIDATES: the refusal names that command, and an earlier commit exactly when
// one can be noted, because that command asks nothing.
// PREVENTS: `discard saved all` in a session where nobody can type it.
func TestDraftUnreadableKeepsItsOwnCommand(t *testing.T) {
	for note, early := range map[string]bool{"": false, clearDraftNote: true} {
		ed, _ := clearDraftStart(t, clearDraftHeader+note+clearDraftBroken)
		ed.SetDraftClearCommand("remove-it")
		for _, text := range []string{ed.DraftNotice(), ed.SaveDraft().Error()} {
			assert.Contains(t, text, "\nfix: remove-it")
			assert.Equal(t, early, strings.Contains(text, clearDraftEarly), text)
		}
	}
}

// TestDraftUnreadableWithChangeFile damages the draft and then the own change
// file, in a session that shows a saved setting of alice.
//
// VALIDATES: AC-20: the draft goes all the same, and the warning names
// `discard all`, which then works.
// PREVENTS: two damaged files that each wait for the other, and a screen that
// goes on showing what was removed.
func TestDraftUnreadableWithChangeFile(t *testing.T) {
	ed, _ := clearDraftStart(t, clearDraftHeader+clearDraftSet)
	require.NoError(t, ed.SaveDraft())
	draftRebuildSet(t, ed, "sibling", "mtu", "1450")
	path := DraftPath(ed.originalPath)
	require.NoError(t, ed.store.WriteFile(path, []byte(noteStored(t, ed.store, path)+clearDraftBroken), 0o600))
	require.Contains(t, ed.WorkingContent(), noteFirstRouter, "the saved router id is on the screen")
	changes := unreadSavedDamage(t, ed.store, ed.originalPath, "thomas")

	warning, err := ed.DiscardPending(clearDraftAsk(t, ed).Request.Forced())
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(warning, "the saved draft was removed, but your own pending changes cannot be read\n"), warning)
	assert.True(t, strings.HasSuffix(warning, "\nfix: discard all"), warning)
	assert.NotContains(t, warning, "private-unparseable-secret")
	assert.NotEmpty(t, ed.TakeDiscardAudit())
	assert.Empty(t, noteStored(t, ed.store, path))
	assert.Equal(t, changes, noteStored(t, ed.store, ChangePath(ed.originalPath, "thomas")))
	assert.NotContains(t, ed.WorkingContent(), noteFirstRouter)
	assert.True(t, ed.Dirty())

	require.NoError(t, ed.DiscardSessionPath(nil))
	assert.Empty(t, noteStored(t, ed.store, ChangePath(ed.originalPath, "thomas")))
	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	require.NoError(t, ed.SaveDraft())
}

// TestDraftUnreadableRemovalFails stops the one write of the command.
//
// VALIDATES: the refusal says so, the draft is as it was, and the same command
// works once the store does.
// PREVENTS: a removal that is reported and did not happen.
func TestDraftUnreadableRemovalFails(t *testing.T) {
	text := clearDraftHeader + clearDraftSet + clearDraftBroken
	ed, stopping := clearDraftStart(t, text)
	path := DraftPath(ed.originalPath)
	request := clearDraftAsk(t, ed).Request.Forced()

	stopping.counts = func(written string) bool { return written == path }
	stopping.writes, stopping.stop = 0, 1
	_, err := ed.DiscardPending(request)
	stopping.stop = 0
	require.ErrorIs(t, err, errResumeStopped)
	assert.Contains(t, err.Error(), "the saved draft could not be removed\n")
	assert.Equal(t, text, noteStored(t, ed.store, path))
	assert.Empty(t, ed.TakeDiscardAudit())

	_, err = ed.DiscardPending(request)
	require.NoError(t, err)
	assert.Empty(t, noteStored(t, ed.store, path))
}

// TestDraftUnreadableOfUnknownPlugin opens an editor over a draft with a setting of
// an external plugin that did not answer Ze.
//
// VALIDATES: the refusal and the question name the plugin and say to start it
// first. A line that no plugin explains names none.
// PREVENTS: the good work of every user removed because a plugin did not start.
func TestDraftUnreadableOfUnknownPlugin(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	require.NoError(t, config.PublishExternalModules(nil))
	store, _, configPath := noteStopStore(t, overriddenStored)
	createConfig(t, store, configPath, draftPluginConfig)
	for line, doubt := range map[string]bool{"set acme-section speed 1\n": true, "# ze-held nothing\n": false} {
		require.NoError(t, store.WriteFile(DraftPath(configPath), []byte(clearDraftHeader+line), 0o600))
		ed := resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart)
		assert.Equal(t, doubt, strings.Contains(ed.DraftNotice(), draftPluginDoubt), ed.DraftNotice())
		why := clearDraftAsk(t, ed).Why
		assert.Equal(t, doubt, strings.Contains(why, draftPluginDoubt), why)
	}
}

// TestDraftUnreadableRemovedByAnother removes the draft while marie has a session
// open that showed the settings she saved.
//
// VALIDATES: she is told once that her saved settings are gone.
// PREVENTS: "Draft updated by another session" over a loss, and a commit of hers
// that applies half of her work.
func TestDraftUnreadableRemovedByAnother(t *testing.T) {
	ed, _ := clearDraftStart(t, clearDraftHeader)
	path := DraftPath(ed.originalPath)
	marie := resumeSessionEditor(t, ed.store, ed.originalPath, overriddenOwner, resumeEarlierStart)
	require.NoError(t, noteSetRouter(marie, noteSecondRouter))
	require.NoError(t, marie.SaveDraft())
	require.NoError(t, ed.store.WriteFile(path, []byte(noteStored(t, ed.store, path)+clearDraftBroken), 0o600))
	marie.sawDraft(false, time.Time{}) // The clock of a store can be too coarse for the second write.
	changed, _ := marie.checkDraftChanged()
	require.True(t, changed)
	require.True(t, IsUnreadableDraft(marie.draftProblem))

	_, err := ed.DiscardPending(clearDraftAsk(t, ed).Request.Forced())
	require.NoError(t, err)
	changed, notice := marie.checkDraftChanged()
	assert.True(t, changed)
	assert.Equal(t, "The saved draft could not be read, and another session removed it. "+
		"Settings that you had saved are gone: set them again", notice)
	assert.NotContains(t, marie.WorkingContent(), noteSecondRouter)
	changed, _ = marie.checkDraftChanged()
	assert.False(t, changed, "once")
}

// clearReleaseStore fails the release of a lock under which path was removed.
type clearReleaseStore struct {
	storage.Storage
	path string
}

func (s *clearReleaseStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &clearReleaseGuard{WriteGuard: guard, path: s.path}, nil
}

type clearReleaseGuard struct {
	storage.WriteGuard
	path    string
	removed bool
}

func (g *clearReleaseGuard) Remove(path string) error {
	if path == g.path {
		g.removed = true
	}
	return g.WriteGuard.Remove(path)
}

func (g *clearReleaseGuard) Release() error {
	err := g.WriteGuard.Release()
	if g.removed {
		return errors.Join(err, errNoteRelease)
	}
	return err
}

// TestDraftUnreadableReleaseFails fails the release of the lock, which is when a
// store in a file writes the removal.
//
// VALIDATES: the command says that the draft could not be removed, and leaves no
// audit text.
// PREVENTS: "Saved draft removed" on a full disk.
func TestDraftUnreadableReleaseFails(t *testing.T) {
	ed, _ := clearDraftStart(t, clearDraftHeader+clearDraftBroken)
	request := clearDraftAsk(t, ed).Request.Forced()
	ed.store = &clearReleaseStore{Storage: ed.store, path: DraftPath(ed.originalPath)}
	warning, err := ed.DiscardPending(request)
	require.ErrorIs(t, err, errNoteRelease)
	assert.ErrorContains(t, err, "the saved draft could not be removed\n")
	assert.Empty(t, warning)
	assert.Empty(t, ed.TakeDiscardAudit())
}

// TestDiscardForms types the forms of discard over a draft that cannot be read.
//
// VALIDATES: AC-44: a form with a word missing or too many is refused with what
// to type. Every form asks for the permission of discard first. The question
// writes no audit row, and the removal writes one. Tab offers the keywords, and
// the help lists the forms.
// PREVENTS: `force` or `saved` read as the start of a path.
func TestDiscardForms(t *testing.T) {
	text := clearDraftHeader + clearDraftSet + clearDraftBroken
	open := func(t *testing.T) (*Model, *audit.Log, storage.Storage, string) {
		t.Helper()
		ed, _ := clearDraftStart(t, text)
		recorder, err := audit.NewMemory(100)
		require.NoError(t, err)
		m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
		require.NoError(t, err)
		m.SetAuditRecorder(recorder, audit.SSH, "thomas", "192.0.2.10:2222")
		return &m, recorder, ed.store, DraftPath(ed.originalPath)
	}

	t.Run("refusals", func(t *testing.T) {
		m, recorder, store, path := open(t)
		for line, want := range map[string]string{
			"discard":                 "\nfix: discard all",
			"discard force":           "discard force needs what to discard\n",
			"discard saved":           "\nfix: discard saved all",
			"discard saved bgp":       "\nfix: discard saved all",
			"discard force saved":     "\nfix: discard saved all",
			"discard force session":   "\nfix: show sessions",
			"discard force all bgp":   "discard force all takes no further word\n",
			"discard saved all force": "discard saved takes only the word all\n",
		} {
			_, err := m.dispatchCommand(line)
			require.ErrorContains(t, err, want, line)
		}
		assert.Equal(t, text, noteStored(t, store, path))
		assert.Empty(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}))
	})

	t.Run("permission", func(t *testing.T) {
		m, _, store, path := open(t)
		m.SetConfigAuthorizer(func(string) bool { return false }, "")
		for _, line := range []string{"discard saved all", "discard force saved all", "discard force all", "discard force"} {
			_, err := m.dispatchCommand(line)
			requireConfigRefusal(t, err, "config discard")
		}
		assert.Equal(t, text, noteStored(t, store, path))
	})

	t.Run("question, then the removal", func(t *testing.T) {
		m, recorder, store, path := open(t)
		_, err := m.dispatchCommand("discard saved all")
		question := &contract.DiscardQuestion{}
		require.ErrorAs(t, err, &question)
		assert.Empty(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}))

		result, err := m.dispatchCommand(question.Command)
		require.NoError(t, err)
		assert.Equal(t, "Saved draft removed", result.statusMessage)
		assert.Empty(t, noteStored(t, store, path))
		rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
		require.Len(t, rows, 1)
		assert.Equal(t, "cleared the unreadable saved draft "+path+"; settings of: alice", rows[0].Detail)
	})

	t.Run("completion", func(t *testing.T) {
		completer := newTestCompleter(t)
		words := func(input string) []string { return completionTexts(completer.Complete(nil, input, nil)) }
		first, forced := words("discard "), words("discard force ")
		for _, word := range []string{"all", "session", "saved", "bgp"} {
			assert.Contains(t, first, word)
			assert.Contains(t, forced, word)
		}
		assert.Contains(t, first, "force")
		assert.NotContains(t, forced, "force")
		assert.Contains(t, words("discard fo"), "force")
		assert.Contains(t, words("discard force sa"), "saved")
		for _, input := range []string{"discard saved ", "discard saved a", "discard force saved "} {
			assert.Equal(t, []string{"all"}, words(input), input)
		}
		assert.Empty(t, words("discard saved all "))
		assert.Equal(t, words("discard bgp "), words("discard force bgp "))
	})

	t.Run("help", func(t *testing.T) {
		var forms []string
		for _, entry := range EditorHelpEntries() {
			forms = append(forms, entry.Name)
		}
		assert.Subset(t, forms, []string{"discard saved all", "discard force <words>"})
	})
}

// TestDiscardKeywordsAreNoRootNode compares the keywords of discard with the
// root of the configuration.
//
// VALIDATES: A-10: no keyword hides a node, and the parser takes each of them as
// a keyword.
// PREVENTS: a part of the configuration that `discard <path>` cannot name.
func TestDiscardKeywordsAreNoRootNode(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	roots := schema.Children()
	require.Contains(t, roots, "bgp")
	for _, keyword := range contract.DiscardKeywords(false) {
		assert.NotContains(t, roots, keyword.Word)
		request, err := contract.ParseDiscard([]string{keyword.Word})
		if err == nil {
			assert.Empty(t, request.Path, keyword.Word)
		}
	}
}
