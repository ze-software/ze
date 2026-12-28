// Design: docs/architecture/config/change-file-structural-ops.md -- the view is computed as a save computes the draft.
// Related: editor_view.go -- showPending and readPending.
// Related: editor_pending_snapshot.go -- the read of a discard, with no view.
// Related: editor_draft_rebuild_test.go -- the shared helpers.

package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// sessionViewLater opens a second session of the account of ed.
func sessionViewLater(t *testing.T, ed *Editor) *Editor {
	t.Helper()
	later, err := NewEditorWithStorage(ed.store, ed.originalPath)
	require.NoError(t, err)
	t.Cleanup(func() { later.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
	later.SetSession(NewEditSessionAt(ed.session.User, ed.session.Origin, ed.session.StartTime.Add(time.Minute)))
	return later
}

// TestSessionViewRefresh leaves a setting and a rename unsaved, has a colleague
// save and a third party commit, and refreshes the view in each way there is.
// VALIDATES: the view holds the new configuration, what the colleague saved and
// both unsaved changes, and the next change is typed against the new text.
// PREVENTS: a colleague's save that hides what the operator has not saved.
func TestSessionViewRefresh(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refresh func(*testing.T, *Editor)
	}{
		{"open", func(t *testing.T, ed *Editor) {
			t.Helper()
			require.True(t, ed.LoadDraft())
		}},
		{"colleague saved", func(t *testing.T, ed *Editor) {
			t.Helper()
			ed.draftMtime = time.Unix(1, 0) // Older than any draft, so the poll sees a change.
			changed, notice := ed.checkDraftChanged()
			require.True(t, changed)
			require.Contains(t, notice, "Draft updated by another session")
		}},
		{"reload", func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.RefreshCommittedView())
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			draftRebuildSet(t, ed, "sibling", "mtu", "1310")
			savedReuseMove(t, ed, "rename", "target", "moved")
			other := creationReviewOther(t, ed)
			draftRebuildSet(t, other, "theirs", "mtu", "1500")
			draftMarkerSave(t, other, 1)
			committed := strings.Replace(savedReplaySeed, "description untouched", "description replaced", 1)
			require.NotEqual(t, savedReplaySeed, committed)
			require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(committed), 0o600))

			tc.refresh(t, ed)
			assert.Equal(t, draftMarkerWant{
				"sibling": {"description": "replaced", "mtu": "1310"},
				"moved":   draftRebuildTarget(),
				"theirs":  {"mtu": "1500"},
			}, draftRebuildLeaves(t, ed, ed.tree))
			assert.Equal(t, committed, ed.originalContent)
			assert.Len(t, ed.PendingChanges(ed.session.ID), 2)
			assert.Len(t, ed.PendingChanges(other.session.ID), 1)
		})
	}
}

// TestDraftMarkerIsolatedEditor rebuilds the view of an isolated editor, open or
// opened again, beside an entry that a colleague saved.
// VALIDATES: it shows the changes of its own session, saved and not, in the
// order they were typed, and none of the colleague's.
// PREVENTS: a colleague's change in the browser, or entries sorted by name
// after a reload.
func TestDraftMarkerIsolatedEditor(t *testing.T) {
	ed := savedReplayEditor(t)
	draftRebuildSet(t, ed, "theirs", "mtu", "1500")
	draftMarkerSave(t, ed, 1)

	session := NewEditSession("alice", "web")
	open := func() *Editor {
		isolated, err := NewIsolatedEditorWithStorage(ed.store, ed.originalPath)
		require.NoError(t, err)
		t.Cleanup(func() { isolated.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
		isolated.SetSession(session)
		return isolated
	}
	first := open()
	draftRebuildSet(t, first, "zulu", "mtu", "1410")
	draftRebuildSet(t, first, "alpha", "mtu", "1420")
	draftMarkerSave(t, first, 1)
	draftRebuildSet(t, first, "late", "mtu", "1430")

	for name, isolated := range map[string]*Editor{"open": first, "opened again": open()} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, isolated.RefreshCommittedView())
			assert.Equal(t, draftMarkerWant{
				"sibling": draftRebuildSibling(), "target": draftRebuildTarget(),
				"zulu": {"mtu": "1410"}, "alpha": {"mtu": "1420"}, "late": {"mtu": "1430"},
			}, draftRebuildLeaves(t, isolated, isolated.tree))
			requireEditorListOrder(t, isolated.tree, []string{"sibling", "target", "zulu", "alpha", "late"})
		})
	}
}

// TestSessionViewUnparsableChangeFile opens a session whose change file is
// damaged, beside a draft.
// VALIDATES: AC-19: the session opens, shows what is saved, and an edit names
// the damaged file.
// PREVENTS: a damaged file that keeps its owner out of the editor that can
// discard it.
func TestSessionViewUnparsableChangeFile(t *testing.T) {
	ed := savedReplayEditor(t)
	draftRebuildSet(t, ed, "fresh", "mtu", "1500")
	draftMarkerSave(t, ed, 1)
	damaged := []byte("this is no change file\n")
	require.NoError(t, ed.store.WriteFile(ChangePath(ed.originalPath, ed.session.User), damaged, 0o600))

	opened := sessionViewLater(t, ed)
	require.True(t, opened.LoadDraft())
	assert.Empty(t, opened.DraftNotice())
	assert.Equal(t, draftMarkerWant{
		"sibling": draftRebuildSibling(), "target": draftRebuildTarget(), "fresh": {"mtu": "1500"},
	}, draftRebuildLeaves(t, opened, opened.tree))
	require.ErrorIs(t, opened.SetValue(savedReuseDummy("fresh"), "mtu", "1510"), errChangeFileUnparsable)
}

// TestPendingSnapshotFollowsUnsavedOperations reads what a discard would drop
// after a saved entry was renamed and another one deleted, neither of them
// saved. No other change file can be listed.
// VALIDATES: a saved setting is answered at the new name, one in the deleted
// entry is not answered, and no other account's file is needed.
// PREVENTS: an audit line that names an entry the operator renamed or deleted.
func TestPendingSnapshotFollowsUnsavedOperations(t *testing.T) {
	ed := savedReplayEditor(t)
	draftRebuildSet(t, ed, "fresh", "mtu", "1500")
	draftRebuildSet(t, ed, "target", "mtu", "1450")
	draftMarkerSave(t, ed, 1)
	savedReuseMove(t, ed, "rename", "fresh", "moved")
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
	draftRebuildSet(t, ed, "moved", "description", "late")

	ed.store = &savedReuseListStore{Storage: ed.store, failure: errors.New("injected listing failure")}
	changes, err := ed.PendingDiscardChanges(ed.session.User, ed.session.Origin)
	require.NoError(t, err)
	settings := map[string]string{}
	for _, change := range changes {
		if change.Value != "" {
			settings[change.Path] = change.Value
		}
	}
	assert.Equal(t, map[string]string{
		"interface dummy moved mtu": "1500", "interface dummy moved description": "late",
	}, settings)
}

// TestRenameTwoSessionsOfOneAccount renames an entry in which another session of
// the same account has a setting, typed before the rename or after it.
// VALIDATES: AC-47: the setting stays where that session typed it.
// PREVENTS: a rename that moves what another session of the account typed.
func TestRenameTwoSessionsOfOneAccount(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "typed before, unsaved"
		if saved {
			name = "typed before, saved"
		}
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			later := sessionViewLater(t, ed)
			draftRebuildSet(t, later, "target", "mtu", "1450")
			if saved {
				draftMarkerSave(t, later, 1)
			}
			err := ed.RenameListEntry([]string{"interface"}, "dummy", "target", []string{"moved"})
			require.ErrorContains(t, err, "pending change conflict with "+later.session.ID)
			sessionViewRequireTyped(t, later, "interface dummy target mtu")
		})
	}
	t.Run("typed after", func(t *testing.T) {
		ed := savedReplayEditor(t)
		later := sessionViewLater(t, ed)
		savedReuseMove(t, ed, "rename", "target", "moved")
		draftRebuildSet(t, later, "target", "mtu", "1450")
		require.NoError(t, ed.RefreshCommittedView())
		assert.Equal(t, draftMarkerWant{
			"sibling": draftRebuildSibling(), "moved": draftRebuildTarget(), "target": {"mtu": "1450"},
		}, draftRebuildLeaves(t, ed, ed.tree))
		savedReuseMove(t, ed, "rename", "moved", "final")
		sessionViewRequireTyped(t, later, "interface dummy target mtu")
		sessionViewRequireTyped(t, ed, "")
	})
}

// sessionViewRequireTyped checks that path is the one setting that the session
// of ed holds, on its screen or in a file. An empty path stands for none.
func sessionViewRequireTyped(t *testing.T, ed *Editor, path string) {
	t.Helper()
	var typed []string
	for _, change := range ed.PendingChanges(ed.session.ID) {
		if change.Value != "" {
			typed = append(typed, change.Path)
		}
	}
	if path == "" {
		assert.Empty(t, typed)
		return
	}
	assert.Equal(t, []string{path}, typed)
}

// TestDiscardOneFreeformSetting discards one of two settings of a freeform
// block, saved before the discard or not.
// VALIDATES: that one goes, and the other stays pending and in the view.
// PREVENTS: a discard that finds nothing in the block, or takes all of it.
func TestDiscardOneFreeformSetting(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "unsaved"
		if saved {
			name = "saved"
		}
		// All editors of a test run share one schema, so each case has its own block.
		block := "view-freeform-" + name
		t.Run(name, func(t *testing.T) {
			ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
			ed.schema.Define(block, config.Freeform())
			require.NoError(t, ed.SetValue([]string{block}, "receive", "alpha"))
			require.NoError(t, ed.SetValue([]string{block}, "send", "omega"))
			if saved {
				draftMarkerSave(t, ed, 1)
			}
			require.NoError(t, ed.DiscardSessionPath([]string{block, "receive"}))
			pending := ed.PendingChanges(ed.session.ID)
			require.Len(t, pending, 1)
			assert.Equal(t, block+" send", pending[0].Path)
			shown := config.SerializeSet(ed.tree, ed.schema)
			assert.Contains(t, shown, "omega")
			assert.NotContains(t, shown, "alpha")
		})
	}
}
