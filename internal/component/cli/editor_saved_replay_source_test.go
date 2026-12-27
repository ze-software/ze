// Design: docs/architecture/config/change-file-structural-ops.md -- the creation record of a rename or copy source.
// Related: editor_implicit_create.go -- recordImplicitCreation, dropIdleSources, withoutCommittedSources.
// Related: editor_leaflist.go -- rebaseSessionMemberOps and copySessionMemberOps.
// Related: editor_saved_delete.go -- dropDeletedMemberOps.
// Related: editor_saved_replay_test.go -- the seed and the shared helpers.

package cli

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// TestSavedReuseDiscardRenameOfSetEntry discards the new name of an entry only
// `set` created, saved before the discard or not.
// VALIDATES: nothing of the entry is committed, and an entry the operator
// created, or one whose leaves the discard spared, stays.
// PREVENTS: an empty entry committed under the old name.
func TestSavedReuseDiscardRenameOfSetEntry(t *testing.T) {
	final := savedReuseDummy("final")
	leaves := map[string]string{"description": "new", "mtu": "1500"}
	rename := func(t *testing.T, ed *Editor) {
		t.Helper()
		savedReplaySetFresh(t, ed)
		savedReuseMove(t, ed, "rename", "fresh", "final")
	}
	for _, tc := range []struct {
		name    string
		edit    func(*testing.T, *Editor)
		discard [][]string
		fresh   map[string]string // What the commit holds at fresh, nil for no entry.
	}{
		{name: "rename", edit: rename, discard: [][]string{final}},
		{name: "leaf by leaf", edit: rename, discard: [][]string{
			{"interface", "dummy", "final", "description"}, {"interface", "dummy", "final", "mtu"},
		}},
		{name: "renamed twice", discard: [][]string{final}, edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReplaySetFresh(t, ed)
			savedReuseMove(t, ed, "rename", "fresh", "middle")
			savedReuseMove(t, ed, "rename", "middle", "final")
		}},
		{name: "deactivated", discard: [][]string{final}, edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReplaySetFresh(t, ed)
			require.NoError(t, ed.DeactivatePath(savedReuseDummy("fresh")))
			savedReuseMove(t, ed, "rename", "fresh", "final")
		}},
		{name: "copy", discard: [][]string{final}, fresh: leaves, edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			savedReplaySetFresh(t, ed)
			savedReuseMove(t, ed, "copy", "fresh", "final")
		}},
		{name: "created by the operator", discard: [][]string{final}, fresh: map[string]string{}, edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.CreateEntry(savedReuseDummy("fresh")))
			rename(t, ed)
		}},
	} {
		for _, saved := range []bool{false, true} {
			name := tc.name + "/unsaved"
			if saved {
				name = tc.name + "/saved"
			}
			t.Run(name, func(t *testing.T) {
				ed := savedReplayEditor(t)
				tc.edit(t, ed)
				if saved {
					require.NoError(t, ed.SaveDraft())
				}
				for _, path := range tc.discard {
					require.NoError(t, ed.DiscardSessionPath(path))
				}
				if tc.fresh == nil {
					savedReuseRequireSeed(t, ed)
				}
				tree := savedReplayCommit(t, ed)
				if tc.fresh == nil {
					requireEditorListOrder(t, tree, []string{"sibling", "target"})
					return
				}
				savedReplayRequireLeaves(t, ed, tree, "fresh", tc.fresh)
				assert.Nil(t, walkPath(tree, ed.schema, final))
			})
		}
	}
}

// TestSavedReuseDiscardRenameAfterSave saves an entry only `set` created under
// its first name, renames it, and discards the new name before the next save.
// VALIDATES: the rename is undone and the saved leaves are committed.
// PREVENTS: dropping the creation of an entry whose saved leaves remain.
func TestSavedReuseDiscardRenameAfterSave(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplaySetFresh(t, ed)
	require.NoError(t, ed.SaveDraft())
	savedReuseMove(t, ed, "rename", "fresh", "final")
	require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("final")))
	tree := savedReplayCommit(t, ed)
	savedReplayRequireLeaves(t, ed, tree, "fresh", map[string]string{"description": "new", "mtu": "1500"})
	assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("final")))
}

// TestSavedReuseForcedDiscardOfRenamedSetEntry lets another user's forced
// commit take the rename and the only leaf of an entry `set` created.
// VALIDATES: the owner's next commit adds nothing.
// PREVENTS: an empty entry committed under the old name after a forced discard.
func TestSavedReuseForcedDiscardOfRenamedSetEntry(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "unsaved"
		if saved {
			name = "saved"
		}
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(savedReuseDummy("fresh"), "mtu", "1500"))
			savedReuseMove(t, ed, "rename", "fresh", "final")
			other := creationReviewOther(t, ed)
			if saved {
				require.NoError(t, ed.SaveDraft())
				require.True(t, other.LoadDraft(), "an open editor reads the shared draft when it changes")
			}
			require.NoError(t, other.SetValue(savedReuseDummy("final"), "mtu", "1450"))
			result, err := other.CommitSessionForce()
			require.NoError(t, err)
			require.Empty(t, result.Warnings)
			require.NotEmpty(t, ed.TakeDiscardNotice())

			assert.Empty(t, ed.PendingChanges(ed.session.ID))
			tree := savedReplayCommit(t, ed)
			savedReplayRequireLeaves(t, ed, tree, "final", map[string]string{"mtu": "1450"})
			assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("fresh")))
		})
	}
}

// savedReplayCommitFromAPI commits the mtu of `interface dummy fresh` from an
// API session, which checks no other session's pending changes.
func savedReplayCommitFromAPI(t *testing.T, ed *Editor) {
	t.Helper()
	api := openDeltaEditor(t, ed.store, ed.originalPath)
	require.NoError(t, api.SetValue(savedReuseDummy("fresh"), "mtu", "1500"))
	_, err := api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
	require.NoError(t, err)
}

// TestSavedReplayCopyKeepsForeignCommittedLeaves copies an entry this session
// and another one both set leaves in, and commits in both orders.
// VALIDATES: neither order commits while the other session's change is pending,
// and once the other session's leaf is committed the copy holds it.
// PREVENTS: a copy committed without the leaves its source has in the
// configuration, and one committed with no word about the leaf it lacks.
func TestSavedReplayCopyKeepsForeignCommittedLeaves(t *testing.T) {
	open := func(t *testing.T) (*Editor, *Editor) {
		t.Helper()
		ed := savedReplayEditor(t)
		other := creationReviewOther(t, ed)
		require.NoError(t, other.SetValue(savedReuseDummy("fresh"), "mtu", "1500"))
		require.NoError(t, other.SaveDraft())
		require.NoError(t, ed.SetValue(savedReuseDummy("fresh"), "description", "mine"))
		savedReuseMove(t, ed, "copy", "fresh", "final")
		require.NoError(t, ed.SaveDraft())
		return ed, other
	}
	requireRefused := func(t *testing.T, ed *Editor) {
		t.Helper()
		result, err := ed.CommitSession()
		require.NoError(t, err)
		require.NotEmpty(t, result.Conflicts, "a copy conflicts with a pending change to its source")
		assert.Equal(t, ConflictLive, result.Conflicts[0].Type)
		requireEditorListOrder(t, committedLoadTree(t, ed, ed.originalPath), []string{"sibling", "target"})
	}

	t.Run("the other session first", func(t *testing.T) {
		ed, other := open(t)
		requireRefused(t, other)
		// The other user's leaf reaches the configuration by another route.
		require.NoError(t, other.DiscardSessionPath(nil))
		require.True(t, ed.LoadDraft(), "an open editor reads the shared draft when it changes")
		savedReplayCommitFromAPI(t, ed)

		tree := savedReplayCommit(t, ed)
		want := map[string]string{"description": "mine", "mtu": "1500"}
		savedReplayRequireLeaves(t, ed, tree, "fresh", want)
		savedReplayRequireLeaves(t, ed, tree, "final", want)
	})

	t.Run("the copying session first", func(t *testing.T) {
		ed, other := open(t)
		requireRefused(t, ed)
		result, err := ed.CommitSessionForce()
		require.NoError(t, err)
		require.Empty(t, result.Warnings)

		tree := committedLoadTree(t, ed, ed.originalPath)
		want := map[string]string{"description": "mine"}
		savedReplayRequireLeaves(t, ed, tree, "fresh", want)
		savedReplayRequireLeaves(t, ed, tree, "final", want)
		assert.Contains(t, other.TakeDiscardNotice(), "interface dummy fresh mtu", "the owner is told")
	})
}

// TestSavedReplayMoveReadsLaterCommittedSource moves an entry only `set`
// created, and an API session commits an entry of that name before the commit.
// VALIDATES: the move takes the committed leaves with this session's own, on
// the direct and the candidate commit.
// PREVENTS: a renamed entry that leaves the committed one behind.
func TestSavedReplayMoveReadsLaterCommittedSource(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		for _, candidate := range []bool{false, true} {
			name := verb + "/direct"
			if candidate {
				name = verb + "/candidate"
			}
			t.Run(name, func(t *testing.T) {
				ed := savedReplayEditor(t)
				require.NoError(t, ed.SetValue(savedReuseDummy("fresh"), "description", "mine"))
				savedReuseMove(t, ed, verb, "fresh", "final")
				require.NoError(t, ed.SaveDraft())
				savedReplayCommitFromAPI(t, ed)

				tree := creationReviewCommit(t, ed, candidate)
				want := map[string]string{"description": "mine", "mtu": "1500"}
				savedReplayRequireLeaves(t, ed, tree, "final", want)
				if verb == "copy" {
					savedReplayRequireLeaves(t, ed, tree, "fresh", want)
					return
				}
				assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("fresh")))
			})
		}
	}
}

// savedReuseCommunity is the parent of the leaf-list the member tests edit.
func savedReuseCommunity(group string) []string {
	return []string{"bgp", "group", group, "session", "community"}
}

// savedReuseMoveMemberTwice deactivates a member below the group first, deletes
// the group second, renames first to second, then moves second to third.
func savedReuseMoveMemberTwice(t *testing.T, ed *Editor, verb string) {
	t.Helper()
	bgp := []string{"bgp"}
	require.NoError(t, ed.DeactivateLeafListValue(savedReuseCommunity("first"), "send", "standard"))
	require.NoError(t, ed.DeleteByPath([]string{"bgp", "group", "second"}))
	require.NoError(t, ed.RenameListEntry(bgp, "group", "first", []string{"second"}))
	if verb == "copy" {
		require.NoError(t, ed.CopyListEntry(bgp, "group", "second", []string{"third"}))
		return
	}
	require.NoError(t, ed.RenameListEntry(bgp, "group", "second", []string{"third"}))
}

// savedReuseRequireMemberMoved checks that every group the moves left holds the
// deactivated member.
func savedReuseRequireMemberMoved(t *testing.T, ed *Editor, tree *config.Tree, verb string) {
	t.Helper()
	assert.Nil(t, walkPath(tree, ed.schema, []string{"bgp", "group", "first"}))
	groups := []string{"third"}
	if verb == "copy" {
		groups = append(groups, "second")
	} else {
		assert.Nil(t, walkPath(tree, ed.schema, []string{"bgp", "group", "second"}))
	}
	for _, group := range groups {
		parent := walkPath(tree, ed.schema, savedReuseCommunity(group))
		require.NotNil(t, parent, "group %s", group)
		assert.Equal(t, []config.MemberState{{Value: "standard", Inactive: true}}, parent.GetMultiValuesState("send"), "group %s", group)
	}
}

// TestSavedReuseMemberOpFollowsSecondMove moves an entry with a deactivated
// member onto a deleted name, then moves it again.
// VALIDATES: the member is inactive at every name the entry ends with.
// PREVENTS: the deactivation left behind at the deleted name.
func TestSavedReuseMemberOpFollowsSecondMove(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		t.Run(verb, func(t *testing.T) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(savedReuseCommunity("first"), "send", "standard"))
			savedReplayCommit(t, ed)
			require.NoError(t, ed.SetValue(savedReuseCommunity("second"), "send", "standard"))
			savedReuseMoveMemberTwice(t, ed, verb)
			savedReuseRequireMemberMoved(t, ed, savedReplayCommit(t, ed), verb)
		})
	}
}

// TestEditorDeltaMemberOpFollowsSecondMove is the same sequence in an API
// session, where the committed configuration holds the deleted name.
// VALIDATES: the member is inactive at every name the entry ends with.
// PREVENTS: the deactivation applied to the committed entry and deleted with it.
func TestEditorDeltaMemberOpFollowsSecondMove(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		t.Run(verb, func(t *testing.T) {
			seed := savedReplayEditor(t)
			for _, group := range []string{"first", "second"} {
				require.NoError(t, seed.SetValue(savedReuseCommunity(group), "send", "standard"))
			}
			savedReplayCommit(t, seed)
			ed := openDeltaEditor(t, seed.store, seed.originalPath)
			savedReuseMoveMemberTwice(t, ed, verb)
			_, err := ed.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
			require.NoError(t, err)
			tree, _ := readActiveTree(t, seed.store, seed.originalPath)
			savedReuseRequireMemberMoved(t, ed, tree, verb)
		})
	}
}

// TestSavedReuseDiscardRenameOfInsertedMember inserts a member below a group
// nobody created, so the insert creates the container and the group, then
// discards what the operator asked for.
// VALIDATES: nothing stays pending or is committed, before a rename and after
// one, and a group the operator created or a plain insert is committed.
// PREVENTS: the containers an insert created committed without the member.
func TestSavedReuseDiscardRenameOfInsertedMember(t *testing.T) {
	bgp := []string{"bgp"}
	fresh, final := []string{"bgp", "group", "fresh"}, []string{"bgp", "group", "final"}
	insert := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.InsertLeafListValue(savedReuseCommunity("fresh"), "send", "standard", config.InsertFirst, ""))
	}
	insertAndRename := func(t *testing.T, ed *Editor) {
		t.Helper()
		insert(t, ed)
		require.NoError(t, ed.RenameListEntry(bgp, "group", "fresh", []string{"final"}))
	}
	member := func(group string) []string {
		return append(savedReuseCommunity(group), "send", "standard")
	}
	for _, tc := range []struct {
		name    string
		edit    func(*testing.T, *Editor)
		discard []string
		stays   bool // The commit holds the group fresh.
		sends   []string
	}{
		{name: "renamed", edit: insertAndRename, discard: final},
		{name: "renamed, member alone", edit: insertAndRename, discard: member("final")},
		{name: "not renamed, member alone", edit: insert, discard: member("fresh")},
		{name: "container deleted, then renamed", discard: final, edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			insert(t, ed)
			require.NoError(t, ed.DeleteContainer([]string{"bgp", "group", "fresh", "session"}, "community"))
			require.NoError(t, ed.RenameListEntry(bgp, "group", "fresh", []string{"final"}))
		}},
		{name: "group created by the operator", discard: final, stays: true, edit: func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.CreateEntry(fresh))
			insertAndRename(t, ed)
		}},
		{name: "nothing discarded", edit: insert, stays: true, sends: []string{"standard"}},
	} {
		for _, saved := range []bool{false, true} {
			name := tc.name + "/unsaved"
			if saved {
				name = tc.name + "/saved"
			}
			t.Run(name, func(t *testing.T) {
				ed := savedReplayEditor(t)
				tc.edit(t, ed)
				if saved {
					require.NoError(t, ed.SaveDraft())
				}
				if tc.discard != nil {
					require.NoError(t, ed.DiscardSessionPath(tc.discard))
				}
				if !tc.stays {
					assert.Empty(t, ed.PendingChanges(ed.session.ID))
				}
				tree := savedReplayCommit(t, ed)
				assert.Nil(t, walkPath(tree, ed.schema, final))
				if !tc.stays {
					assert.Nil(t, walkPath(tree, ed.schema, fresh))
					return
				}
				require.NotNil(t, walkPath(tree, ed.schema, fresh))
				if len(tc.sends) == 0 {
					return
				}
				parent := walkPath(tree, ed.schema, savedReuseCommunity("fresh"))
				require.NotNil(t, parent)
				assert.Equal(t, tc.sends, parent.GetMultiValues("send"))
			})
		}
	}
}

// savedReuseForeignToggle has another user save the mtu of `interface dummy
// fresh`. The first session then deactivates that entry and copies it to final.
func savedReuseForeignToggle(t *testing.T, saved bool) (*Editor, *Editor) {
	t.Helper()
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	require.NoError(t, other.SetValue(savedReuseDummy("fresh"), "mtu", "1500"))
	require.NoError(t, other.SaveDraft())
	require.True(t, ed.LoadDraft(), "an open editor reads the shared draft when it changes")
	require.NoError(t, ed.DeactivatePath(savedReuseDummy("fresh")))
	savedReuseMove(t, ed, "copy", "fresh", "final")
	if saved {
		require.NoError(t, ed.SaveDraft())
	}
	return ed, other
}

// TestSavedReuseDiscardKeepsToggleOfForeignEntry discards the only thing that
// needed the creation of an entry somebody else also holds.
// VALIDATES: the deactivation of another session's saved entry stays pending and
// is committed. A rename that moved this session's own entry, beside one another
// session saved later, goes with it.
// PREVENTS: a change of the operator that vanishes with the discard of another,
// and a rename kept for an entry it never moved.
func TestSavedReuseDiscardKeepsToggleOfForeignEntry(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "unsaved"
		if saved {
			name = "saved"
		}
		t.Run("deactivated/"+name, func(t *testing.T) {
			ed, other := savedReuseForeignToggle(t, saved)
			require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("final")))
			pending := ed.PendingChanges(ed.session.ID)
			require.Len(t, pending, 1)
			assert.Equal(t, config.PendingChangeDeactivate, pending[0].Kind)

			savedReplayCommit(t, other)
			tree := savedReplayCommit(t, ed)
			savedReplayRequireLeaves(t, ed, tree, "fresh", map[string]string{"mtu": "1500"})
			assert.True(t, walkPath(tree, ed.schema, savedReuseDummy("fresh")).IsInactive())
			assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("final")))
		})
		t.Run("renamed, saved by the other session/"+name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.SetValue(savedReuseDummy("fresh"), "description", "mine"))
			savedReuseMove(t, ed, "rename", "fresh", "final")
			if saved {
				require.NoError(t, ed.SaveDraft())
			}
			// Saved first, the other session's leaf would refuse the rename.
			other := creationReviewOther(t, ed)
			require.NoError(t, other.SetValue(savedReuseDummy("fresh"), "mtu", "1500"))
			require.NoError(t, other.SaveDraft())
			require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy("final"), "description")))
			assert.Empty(t, ed.PendingChanges(ed.session.ID))

			savedReplayCommit(t, other)
			tree := savedReplayCommit(t, ed)
			savedReplayRequireLeaves(t, ed, tree, "fresh", map[string]string{"mtu": "1500"})
			assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("final")))
		})
	}
}

// TestSavedReuseDiscardKeepsRenameOfCommittedEntry renames an entry only `set`
// created. An API session then commits an entry of the old name, and the only
// leaf of the renamed one is discarded.
// VALIDATES: the rename stays pending, the session can still save, and the
// commit moves the committed entry, whatever the shared draft holds and whoever
// else edits that entry.
// PREVENTS: a discard that leaves a rename no reload or save can replay.
func TestSavedReuseDiscardKeepsRenameOfCommittedEntry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		drafted bool // Another user saved an unrelated change, so a draft without fresh exists.
		saved   bool // The session saved the rename.
		foreign bool // Another user has an unsaved leaf in the committed fresh.
	}{
		{name: "no draft"},
		{name: "saved", saved: true},
		{name: "draft without the entry", drafted: true},
		{name: "edited by another user", foreign: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			if tc.drafted {
				require.NoError(t, other.SetValue(savedReuseDummy("target"), "mtu", "1450"))
				require.NoError(t, other.SaveDraft())
			}
			require.NoError(t, ed.SetValue(savedReuseDummy("fresh"), "description", "mine"))
			savedReuseMove(t, ed, "rename", "fresh", "final")
			if tc.saved {
				require.NoError(t, ed.SaveDraft())
			}
			savedReplayCommitFromAPI(t, ed)
			if tc.foreign {
				require.NoError(t, other.SetValue(savedReuseDummy("fresh"), "description", "theirs"))
			}
			require.NoError(t, ed.DiscardSessionPath(append(savedReuseDummy("final"), "description")))
			pending := ed.PendingChanges(ed.session.ID)
			kinds := make([]config.PendingChangeKind, 0, len(pending))
			for _, change := range pending {
				kinds = append(kinds, change.Kind)
			}
			assert.ElementsMatch(t, []config.PendingChangeKind{config.PendingChangeSet, config.PendingChangeRename}, kinds)

			require.NoError(t, ed.SaveDraft())
			if tc.foreign {
				// Their pending leaf would refuse the commit of a rename above it.
				require.NoError(t, other.DiscardSessionPath(nil))
			}
			tree := savedReplayCommit(t, ed)
			savedReplayRequireLeaves(t, ed, tree, "final", map[string]string{"mtu": "1500"})
			assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("fresh")))
		})
	}
}

// TestSavedReuseDiscardRefusesUnknownOwners discards while the other sessions'
// change files cannot be listed.
// VALIDATES: the discard is refused with the cause and drops no pending change.
// PREVENTS: a failed listing read as "nobody else holds this entry".
func TestSavedReuseDiscardRefusesUnknownOwners(t *testing.T) {
	ed, _ := savedReuseForeignToggle(t, false)
	before := ed.PendingChanges(ed.session.ID)
	store := ed.store
	failure := errors.New("injected listing failure")
	ed.store = &savedReuseListStore{Storage: store, failure: failure}
	err := ed.DiscardSessionPath(savedReuseDummy("final"))
	ed.store = store
	require.ErrorIs(t, err, failure)
	assert.Equal(t, before, ed.PendingChanges(ed.session.ID))
}

// savedReuseDeletedAbove is one member operation of the group first that the
// deletion of its container ends. set is what the operator assigns there again.
type savedReuseDeletedAbove struct {
	name   string
	insert bool
	set    string
}

func savedReuseDeletedAboveCases() []savedReuseDeletedAbove {
	return []savedReuseDeletedAbove{
		{name: "deactivated"},
		{name: "inserted, container set again", insert: true, set: "large"},
	}
}

// savedReuseSeedGroups commits the groups first and second, each with a member
// and a description that tells them apart.
func savedReuseSeedGroups(t *testing.T) *Editor {
	t.Helper()
	ed := savedReplayEditor(t)
	for _, group := range []string{"first", "second"} {
		require.NoError(t, ed.SetValue([]string{"bgp", "group", group}, "description", "from "+group))
		require.NoError(t, ed.SetValue(savedReuseCommunity(group), "send", "standard"))
	}
	savedReplayCommit(t, ed)
	return ed
}

// savedReuseDeleteAboveMember edits a member, deletes its container, and
// renames the group first onto the deleted name second.
func savedReuseDeleteAboveMember(t *testing.T, ed *Editor, tc savedReuseDeletedAbove) {
	t.Helper()
	parent := savedReuseCommunity("first")
	if tc.insert {
		require.NoError(t, ed.InsertLeafListValue(parent, "send", "extended", config.InsertFirst, ""))
	} else {
		require.NoError(t, ed.DeactivateLeafListValue(parent, "send", "standard"))
	}
	require.NoError(t, ed.DeleteContainer([]string{"bgp", "group", "first", "session"}, "community"))
	if tc.set != "" {
		require.NoError(t, ed.SetValue(parent, "send", tc.set))
	}
	require.NoError(t, ed.DeleteByPath([]string{"bgp", "group", "second"}))
	require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "group", "first", []string{"second"}))
}

// savedReuseRequireDeletedAbove checks that second is the renamed group without
// what the deleted container held.
func savedReuseRequireDeletedAbove(t *testing.T, ed *Editor, tree *config.Tree, tc savedReuseDeletedAbove) {
	t.Helper()
	assert.Nil(t, walkPath(tree, ed.schema, []string{"bgp", "group", "first"}))
	group := walkPath(tree, ed.schema, []string{"bgp", "group", "second"})
	require.NotNil(t, group)
	description, _ := group.Get("description")
	assert.Equal(t, "from first", description)
	parent := walkPath(tree, ed.schema, savedReuseCommunity("second"))
	if tc.set == "" {
		assert.Nil(t, parent, "the operator deleted this container")
		return
	}
	require.NotNil(t, parent)
	assert.Equal(t, []string{tc.set}, parent.GetMultiValues("send"))
}

// TestSavedReuseMemberOpEndsWithItsContainer deletes the container of an edited
// member, then renames the group onto a deleted committed name.
// VALIDATES: the commit is accepted and holds what the operator left.
// PREVENTS: a member operation that outlives its container and makes the
// commit stale with nobody else involved.
func TestSavedReuseMemberOpEndsWithItsContainer(t *testing.T) {
	for _, tc := range savedReuseDeletedAboveCases() {
		t.Run("session/"+tc.name, func(t *testing.T) {
			ed := savedReuseSeedGroups(t)
			savedReuseDeleteAboveMember(t, ed, tc)
			savedReuseRequireDeletedAbove(t, ed, savedReplayCommit(t, ed), tc)
		})
		t.Run("delta/"+tc.name, func(t *testing.T) {
			seed := savedReuseSeedGroups(t)
			ed := openDeltaEditor(t, seed.store, seed.originalPath)
			savedReuseDeleteAboveMember(t, ed, tc)
			_, err := ed.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
			require.NoError(t, err)
			tree, _ := readActiveTree(t, seed.store, seed.originalPath)
			savedReuseRequireDeletedAbove(t, ed, tree, tc)
		})
	}
}

// TestSavedReuseMemberOpEndsWithItsEntry deletes an entry below a group, not
// the group itself, after an edit of a member in that entry.
// VALIDATES: the group can still be renamed onto a deleted name and committed.
// PREVENTS: the rename carrying an operation on the deleted entry.
func TestSavedReuseMemberOpEndsWithItsEntry(t *testing.T) {
	parent := []string{"bgp", "group", "first", "peer", "inner", "session", "community"}
	edit := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.DeactivateLeafListValue(parent, "send", "standard"))
		require.NoError(t, ed.DeleteListEntry([]string{"bgp", "group", "first"}, "peer", "inner"))
		require.NoError(t, ed.DeleteByPath([]string{"bgp", "group", "second"}))
		require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "group", "first", []string{"second"}))
	}
	requireGone := func(t *testing.T, ed *Editor, tree *config.Tree) {
		t.Helper()
		savedReuseRequireGroupSends(t, ed, tree, "second")
		assert.Nil(t, walkPath(tree, ed.schema, []string{"bgp", "group", "second", "peer", "inner"}))
	}
	open := func(t *testing.T) *Editor {
		t.Helper()
		ed := savedReuseSeedGroups(t)
		require.NoError(t, ed.SetValue(parent, "send", "standard"))
		savedReplayCommit(t, ed)
		return ed
	}
	t.Run("session", func(t *testing.T) {
		ed := open(t)
		edit(t, ed)
		requireGone(t, ed, savedReplayCommit(t, ed))
	})
	t.Run("delta", func(t *testing.T) {
		seed := open(t)
		ed := openDeltaEditor(t, seed.store, seed.originalPath)
		edit(t, ed)
		_, err := ed.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
		require.NoError(t, err)
		tree, _ := readActiveTree(t, seed.store, seed.originalPath)
		requireGone(t, ed, tree)
	})
}

// savedReuseRequireGroupSends checks that group holds its committed member,
// active.
func savedReuseRequireGroupSends(t *testing.T, ed *Editor, tree *config.Tree, group string) {
	t.Helper()
	parent := walkPath(tree, ed.schema, savedReuseCommunity(group))
	require.NotNil(t, parent)
	assert.Equal(t, []config.MemberState{{Value: "standard"}}, parent.GetMultiValuesState("send"))
}

// TestSavedReuseDiscardDeleteAboveMemberOp discards the deletion of a container
// that held an edited member, saved before the deletion, after it, or not.
// VALIDATES: nothing stays pending, and the view and the commit hold the
// committed container.
// PREVENTS: a member edit the discard leaves in the draft with no owner.
func TestSavedReuseDiscardDeleteAboveMemberOp(t *testing.T) {
	for _, save := range []string{"unsaved", "before the delete", "after the delete"} {
		t.Run(save, func(t *testing.T) {
			ed := savedReuseSeedGroups(t)
			require.NoError(t, ed.DeactivateLeafListValue(savedReuseCommunity("first"), "send", "standard"))
			if save == "before the delete" {
				require.NoError(t, ed.SaveDraft())
			}
			require.NoError(t, ed.DeleteContainer([]string{"bgp", "group", "first", "session"}, "community"))
			if save == "after the delete" {
				require.NoError(t, ed.SaveDraft())
			}
			require.NoError(t, ed.DiscardSessionPath(savedReuseCommunity("first")))
			assert.Empty(t, ed.PendingChanges(ed.session.ID))
			savedReuseRequireGroupSends(t, ed, ed.tree, "first")
			savedReuseRequireGroupSends(t, ed, savedReplayCommit(t, ed), "first")
		})
	}
}
