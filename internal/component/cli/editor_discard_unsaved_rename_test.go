// Design: docs/architecture/config/change-file-structural-ops.md -- a discard between an unsaved rename and the next save
// Related: editor_take_out.go -- savedRule, which finds what was saved at the name before the rename
// Related: editor_take_out_test.go -- discards of what is saved, and takeOutForce

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// unsavedRename saves an mtu of the entry sibling, and then renames the entry to
// moved without a save.
func unsavedRename(t *testing.T, ed *Editor) {
	t.Helper()
	takeOutKeep(t, ed)
	draftRebuildSet(t, ed, "sibling", "mtu", "1310")
	draftMarkerSave(t, ed, 1)
	savedReuseMove(t, ed, "rename", "sibling", "moved")
}

// TestDiscardSettingUnderUnsavedRename saves a setting, renames its entry, and
// discards by path before the next save.
//
// VALIDATES: the setting is found at the name that the screen shows, and at no
// other. It leaves the draft, and the rename and what was typed after it stay
// unsaved: the draft does not have them. The commit publishes what is left.
// PREVENTS: a discard that finds nothing, says that it discarded, and leaves the
// value for the next commit.
func TestDiscardSettingUnderUnsavedRename(t *testing.T) {
	const renamed, set = "rename interface dummy moved", "set interface dummy moved "
	saved := map[string]string{"description": "untouched", "mtu": "1310"}
	for _, tc := range []struct {
		name    string
		later   func(*testing.T, *Editor) // After the rename.
		entry   string                    // Whose mtu is discarded.
		pending []string
		draft   map[string]string // The entry sibling.
		want    map[string]string // The entry moved.
	}{
		{"new name", nil, "moved", []string{renamed}, draftRebuildSibling(), draftRebuildSibling()},
		{"new name, typed again", func(t *testing.T, ed *Editor) {
			t.Helper()
			draftRebuildSet(t, ed, "moved", "mtu", "1320")
			draftRebuildSet(t, ed, "moved", "description", "typed")
		}, "moved", []string{renamed, set + "description"}, draftRebuildSibling(),
			map[string]string{"description": "typed", "mtu": "1300"}},
		{"old name", nil, "sibling", []string{renamed, set + "mtu"}, saved, saved},
		{"old name, made again", func(t *testing.T, ed *Editor) {
			t.Helper()
			draftRebuildSet(t, ed, "sibling", "mtu", "1600")
		}, "sibling", []string{renamed, set + "mtu"}, saved, saved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				unsavedRename(t, ed)
				if tc.later != nil {
					tc.later(t, ed)
				}
				require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy(tc.entry), "mtu")))

				assert.ElementsMatch(t, append([]string{"set bgp router-id"}, tc.pending...), pendingKinds(ed, ed.session.ID))
				draftRebuildRequire(t, ed, draftMarkerWant{"sibling": tc.draft, "target": draftRebuildTarget()})
				assert.NotContains(t, savedDraftText(t, ed), "moved", "the rename is not saved")
				want := draftMarkerWant{"moved": tc.want, "target": draftRebuildTarget()}
				assert.Equal(t, want, draftRebuildLeaves(t, ed, ed.tree), "the view")
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, want, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
			})
		})
	}
}

// TestDiscardUnderUnsavedRenameWriteFails stops the discard of a setting between
// its two writes, and repeats it.
//
// VALIDATES: after the stop the draft has lost the saved value and has nothing
// that was not saved. The value typed since is still pending, and the repeat ends it.
// PREVENTS: a saved value that comes back once the later one is gone.
func TestDiscardUnderUnsavedRenameWriteFails(t *testing.T) {
	ed := savedReplayEditor(t)
	unsavedRename(t, ed)
	draftRebuildSet(t, ed, "moved", "mtu", "1320")
	leaf := append(savedReuseDummy("moved"), "mtu")

	working, changePath := ed.store, ChangePath(ed.originalPath, ed.session.User)
	ed.store = &resumeStopStore{Storage: working, stop: 1, counts: func(path string) bool { return path == changePath }}
	require.ErrorIs(t, ed.DiscardSessionPath(leaf), errResumeStopped)
	ed.store = working
	draftRebuildRequire(t, ed, draftMarkerWant{"sibling": draftRebuildSibling(), "target": draftRebuildTarget()})
	assert.NotContains(t, savedDraftText(t, ed), "moved")
	assert.Contains(t, pendingKinds(ed, ed.session.ID), "set interface dummy moved mtu")

	require.NoError(t, ed.DiscardSessionPath(leaf))
	assert.Equal(t, draftMarkerWant{"moved": draftRebuildSibling(), "target": draftRebuildTarget()},
		draftRebuildLeaves(t, ed, savedReplayCommitted(t, ed)))
}

// unsavedRenameMember is one kind of operation on a member of the group first.
type unsavedRenameMember struct {
	name, member string
	// seed runs on the committed groups and is committed. It can be nil.
	seed, edit func(ed *Editor) error
	committed  []config.MemberState
}

func unsavedRenameMembers() []unsavedRenameMember {
	first := savedReuseCommunity("first")
	deactivate := func(ed *Editor) error { return ed.DeactivateLeafListValue(first, "send", "standard") }
	return []unsavedRenameMember{
		{"insert", "extended", nil, func(ed *Editor) error {
			return ed.InsertLeafListValue(first, "send", "extended", config.InsertFirst, "")
		}, []config.MemberState{{Value: "standard"}}},
		{"deactivate", "standard", nil, deactivate, []config.MemberState{{Value: "standard"}}},
		{"activate", "standard", deactivate, func(ed *Editor) error {
			return ed.ActivateLeafListValue(first, "send", "standard")
		}, []config.MemberState{{Value: "standard", Inactive: true}}},
	}
}

// TestDiscardMemberUnderUnsavedRename saves an operation on a member, renames the
// group around it, and discards by path before the next save.
//
// VALIDATES: the operation goes from the draft and the change file together, with
// the group or alone. Its path at the old name takes it from neither.
// PREVENTS: an operation that everybody sees in the draft, that is pending for
// nobody, and that no commit applies.
func TestDiscardMemberUnderUnsavedRename(t *testing.T) {
	for _, kind := range unsavedRenameMembers() {
		for _, tc := range []struct {
			name  string
			path  []string
			group string // The name of the group in the commit.
			stays bool
		}{
			{"group", []string{"bgp", "group", "moved"}, "first", false},
			{"group at the old name", []string{"bgp", "group", "first"}, "first", false},
			{"member", append(savedReuseCommunity("moved"), "send", kind.member), "moved", false},
			{"member at the old name", append(savedReuseCommunity("first"), "send", kind.member), "moved", true},
		} {
			t.Run(kind.name+"/"+tc.name, func(t *testing.T) {
				ed := savedReuseSeedGroups(t)
				if kind.seed != nil {
					require.NoError(t, kind.seed(ed))
					savedReplayCommitted(t, ed)
				}
				require.NoError(t, kind.edit(ed))
				takeOutKeep(t, ed)
				require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "group", "first", []string{"moved"}))
				before := pendingKinds(ed, ed.session.ID)

				require.NoError(t, ed.DiscardSessionPath(tc.path))
				draft := savedDraftText(t, ed)
				assert.NotContains(t, draft, "moved", "the rename is not saved")
				if tc.stays {
					assert.Contains(t, draft, "# ze-held ")
					assert.Equal(t, before, pendingKinds(ed, ed.session.ID))
					return
				}
				assert.NotContains(t, draft, "# ze-held ")
				states := func(tree *config.Tree, group string) []config.MemberState {
					list := walkPath(tree, ed.schema, savedReuseCommunity(group))
					require.NotNil(t, list, group)
					return list.GetMultiValuesState("send")
				}
				assert.Equal(t, kind.committed, states(draftMarkerSaved(t, ed), "first"), "draft")
				assert.Equal(t, kind.committed, states(ed.tree, tc.group), "view")
				assert.Equal(t, kind.committed, states(savedReplayCommitted(t, ed), tc.group), "commit")
			})
		}
	}
}

// TestDiscardBesideUnsavedDeletion saves two settings, deletes the entry of one of
// them without a save, and discards that one by its path.
//
// VALIDATES: the screen has the setting no more, so the discard takes nothing. The
// draft keeps it until the deletion is saved, and the deletion stays pending.
// PREVENTS: a discard that shows colleagues half of a deletion nobody saved.
func TestDiscardBesideUnsavedDeletion(t *testing.T) {
	ed := savedReplayEditor(t)
	takeOutKeep(t, ed)
	draftRebuildSet(t, ed, "target", "mtu", "1500")
	draftMarkerSave(t, ed, 1)
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
	draft, pending := savedDraftText(t, ed), pendingKinds(ed, ed.session.ID)

	require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy("target"), "mtu")))
	assert.Equal(t, draft, savedDraftText(t, ed))
	assert.Equal(t, pending, pendingKinds(ed, ed.session.ID))
	assert.Equal(t, draftMarkerWant{"sibling": draftRebuildSibling()}, draftRebuildLeaves(t, ed, savedReplayCommitted(t, ed)))
}

// TestForcedCommitTakesMemberUnderUnsavedRename forces a commit over a rename that
// a colleague did not save. She had saved an operation on a member of the group.
//
// VALIDATES: the operation goes with the rename from her change file and from the
// draft. She is told, and her other change stays.
// PREVENTS: an operation left in the draft that its owner has no more.
func TestForcedCommitTakesMemberUnderUnsavedRename(t *testing.T) {
	ed := savedReuseSeedGroups(t)
	other := creationReviewOther(t, ed)
	require.NoError(t, other.DeactivateLeafListValue(savedReuseCommunity("first"), "send", "standard"))
	takeOutKeep(t, other)
	require.NoError(t, other.RenameListEntry([]string{"bgp"}, "group", "first", []string{"moved"}))
	require.NoError(t, ed.SetValue([]string{"bgp", "group", "first"}, "description", "mine"))

	takeOutForce(t, ed)
	assert.NotContains(t, savedDraftText(t, ed), "# ze-held ")
	savedReuseRequireGroupSends(t, ed, draftMarkerSaved(t, ed), "first")
	assert.NotEmpty(t, other.TakeDiscardNotice())
	assert.Equal(t, []string{"set bgp router-id"}, pendingKinds(other, other.session.ID))
	savedReuseRequireGroupSends(t, other, savedReplayCommitted(t, other), "first")
}
