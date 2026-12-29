// Design: docs/architecture/config/change-file-structural-ops.md -- saved operations of several sessions in one draft, up to the commit.
// Related: editor_draft_rebuild_test.go -- the same sequences up to the save.
// Related: editor_take_out_test.go -- what a discard takes out of the draft.

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestTwoLoginsOfOneAccountCommit has two logins of one account change an entry
// each, and commits one after the other. They share one change file.
//
// VALIDATES: AC-10, the commit: each publishes only its own operation and setting.
// What the other login has, saved or not, stays pending for it, and the draft goes
// with the last of them.
// PREVENTS: a commit that takes everything of the account, which publishes or
// loses the work of the other login.
func TestTwoLoginsOfOneAccountCommit(t *testing.T) {
	for name, saved := range map[string]bool{"the other one typed": false, "the other one saved": true} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				later := sessionViewLater(t, ed)
				savedReuseMove(t, ed, "rename", "sibling", "moved")
				draftRebuildSet(t, ed, "moved", "mtu", "1310")
				draftRebuildSet(t, later, "target", "mtu", "1500")
				require.NoError(t, later.DeactivatePath(savedReuseDummy("target")))
				draftMarkerSave(t, ed, 1)
				if saved {
					draftMarkerSave(t, later, 1)
				}
				theirs := []string{"set interface dummy target mtu", "deactivate interface dummy target"}
				require.ElementsMatch(t, theirs, pendingKinds(later, later.session.ID))

				savedDraftCommit(t, ed, staged)
				moved := map[string]string{"description": "untouched", "mtu": "1310"}
				tree := committedLoadTree(t, ed, ed.originalPath)
				assert.Equal(t, draftMarkerWant{"moved": moved, "target": draftRebuildTarget()}, draftRebuildLeaves(t, ed, tree))
				assert.False(t, walkPath(tree, ed.schema, savedReuseDummy("target")).IsInactive(), "the other login did not commit")
				assert.Empty(t, ed.PendingChanges(ed.session.ID))
				assert.ElementsMatch(t, theirs, pendingKinds(later, later.session.ID))

				want := draftMarkerWant{"moved": moved, "target": {"description": "original", "mtu": "1500"}}
				if saved {
					draftRebuildRequire(t, later, want)
					target := walkPath(draftMarkerSaved(t, later), later.schema, savedReuseDummy("target"))
					assert.True(t, target.IsInactive())
				}
				savedDraftCommit(t, later, staged)
				tree = committedLoadTree(t, later, later.originalPath)
				assert.Equal(t, want, draftRebuildLeaves(t, later, tree))
				assert.True(t, walkPath(tree, later.schema, savedReuseDummy("target")).IsInactive())
				assert.False(t, takeOutDraftExists(later), "nobody has anything saved")
			})
		})
	}
}

// TestDiscardSecondRenameKeepsTheFirst renames an entry, saves, renames it again,
// and discards the last name, before the second save and after it.
//
// VALIDATES: AC-12: two changes are pending before and after the second save. The
// discard takes the second one alone: the draft, the view and the commit hold the
// name of the first, with the content of the entry.
// PREVENTS: a second rename joined into the saved one, whose discard brings back
// the committed name and loses the first rename.
func TestDiscardSecondRenameKeepsTheFirst(t *testing.T) {
	for name, saves := range map[string]int{"before the second save": 0, "after the second save": 1} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				first := draftMarkerWant{"second": draftRebuildSibling(), "target": draftRebuildTarget()}
				savedReuseMove(t, ed, "rename", "sibling", "second")
				draftMarkerSave(t, ed, 1)
				draftRebuildRequire(t, ed, first)

				savedReuseMove(t, ed, "rename", "second", "third")
				both := []string{"rename interface dummy second", "rename interface dummy third"}
				require.ElementsMatch(t, both, pendingKinds(ed, ed.session.ID))
				if saves != 0 {
					draftMarkerSave(t, ed, saves)
					draftRebuildRequire(t, ed, draftMarkerWant{"third": draftRebuildSibling(), "target": draftRebuildTarget()})
					require.ElementsMatch(t, both, pendingKinds(ed, ed.session.ID))
				}

				require.NoError(t, ed.DiscardSessionPath(savedReuseDummy("third")))
				assert.Equal(t, both[:1], pendingKinds(ed, ed.session.ID))
				draftRebuildRequire(t, ed, first)
				assert.Equal(t, first, draftRebuildLeaves(t, ed, ed.tree))
				savedDraftCommit(t, ed, staged)
				assert.Equal(t, first, draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
			})
		})
	}
}

// draftPeopleRequireGroup checks that the group name of tree has the setting and
// the members of TestRenamedEntryKeepsMarksAndMembers, with their marks.
func draftPeopleRequireGroup(t *testing.T, ed *Editor, tree *config.Tree, name string) {
	t.Helper()
	group := walkPath(tree, ed.schema, []string{"bgp", "group", name})
	require.NotNil(t, group, name)
	assert.True(t, group.IsInactive(), name)
	description, _ := group.Get("description")
	assert.Equal(t, "ours", description, name)
	assert.True(t, group.IsLeafInactive("description"), name)

	members := walkPath(tree, ed.schema, savedReuseCommunity(name))
	require.NotNil(t, members, name)
	present, inactive := members.MultiValueMemberState("send", "standard")
	assert.True(t, present, name)
	assert.True(t, inactive, name)
	present, inactive = members.MultiValueMemberState("send", "extended")
	assert.True(t, present, name)
	assert.False(t, inactive, name)
}

// TestRenamedEntryKeepsMarksAndMembers saves an entry that `set` made, with a
// deactivated setting and a deactivated member, and then renames or copies it. In
// the last case it copies a committed entry in which a colleague saved a setting.
//
// VALIDATES: AC-13: the draft and the commit hold the marks and the members at the
// new name, after a copy at both, and the session owns its setting there. The
// setting of the colleague stays at the old name with its owner, is not in the
// copy, and the commit of either asks.
// PREVENTS: a mark left behind at a name that is gone, and a copy that publishes
// what a colleague has not committed.
func TestRenamedEntryKeepsMarksAndMembers(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		t.Run(verb, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				bgp, fresh, members := []string{"bgp"}, []string{"bgp", "group", "fresh"}, savedReuseCommunity("fresh")
				require.NoError(t, ed.SetValue(fresh, "description", "ours"))
				require.NoError(t, ed.SetValue(members, "send", "standard"))
				require.NoError(t, ed.SetValue(members, "send", "extended"))
				require.NoError(t, ed.DeactivateLeaf(fresh, "description"))
				require.NoError(t, ed.DeactivateLeafListValue(members, "send", "standard"))
				require.NoError(t, ed.DeactivatePath(fresh))
				draftMarkerSave(t, ed, 1)
				draftPeopleRequireGroup(t, ed, draftMarkerSaved(t, ed), "fresh")

				names := []string{"moved"}
				if verb == "copy" {
					names = append(names, "fresh")
					require.NoError(t, ed.CopyListEntry(bgp, "group", "fresh", []string{"moved"}))
				} else {
					require.NoError(t, ed.RenameListEntry(bgp, "group", "fresh", []string{"moved"}))
				}
				check := func(tree *config.Tree) {
					t.Helper()
					for _, name := range names {
						draftPeopleRequireGroup(t, ed, tree, name)
					}
					if verb == "rename" {
						assert.Nil(t, walkPath(tree, ed.schema, fresh), "the old name is gone")
					}
				}
				for range 2 {
					draftMarkerSave(t, ed, 1)
					check(draftMarkerSaved(t, ed))
				}
				saved, err := ed.readSavedDraft(ed.store)
				require.NoError(t, err)
				for _, name := range names {
					owned := walkMetaReadOnly(saved.meta, ed.schema, []string{"bgp", "group", name})
					require.NotNil(t, owned, name)
					entries := owned.GetAllEntries("description")
					require.Len(t, entries, 1, name)
					assert.Equal(t, ed.session.ID, entries[0].SessionKey(), name)
				}
				savedDraftCommit(t, ed, staged)
				check(committedLoadTree(t, ed, ed.originalPath))
			})
		})
	}

	t.Run("copy beside a colleague's setting", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			draftRebuildSet(t, other, "sibling", "mtu", "1600")
			draftMarkerSave(t, other, 1)
			require.True(t, ed.LoadDraft())
			savedReuseMove(t, ed, "copy", "sibling", "clone")
			for _, saving := range []*Editor{ed, ed, other} {
				draftMarkerSave(t, saving, 1)
				draftRebuildRequire(t, ed, draftMarkerWant{
					"sibling": {"description": "untouched", "mtu": "1600"}, "target": draftRebuildTarget(),
					"clone": draftRebuildSibling(),
				})
			}
			assert.Equal(t, []string{"set interface dummy sibling mtu"}, pendingKinds(other, other.session.ID))
			assert.Equal(t, []string{"copy interface dummy clone"}, pendingKinds(ed, ed.session.ID))

			assert.Contains(t, questionRefused(t, ed, staged), "commit refused: you copy interface dummy sibling to "+
				"interface dummy clone, and alice has pending changes in interface dummy sibling\n")
			assert.Contains(t, questionRefused(t, other, staged), "commit refused: thomas copies interface dummy sibling to "+
				"interface dummy clone, and you have pending changes in interface dummy sibling\n")
		})
	})
}

// TestColleagueDiscardsBelowARename has a colleague discard the entry or the list
// in which another account has a saved operation, and then commits that account.
//
// VALIDATES: AC-27, the discard: it takes the colleague's own changes there and
// nothing else. The rename, or the deactivated member, is in the draft after every
// discard and save, and the commit of its owner publishes it.
// PREVENTS: a discard that undoes the saved operation of somebody else, or that
// leaves an entry behind at the old name.
func TestColleagueDiscardsBelowARename(t *testing.T) {
	for name, at := range map[string]string{"at the new name": "moved", "at the old name": "sibling"} {
		t.Run(name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				other := creationReviewOther(t, ed)
				savedReuseMove(t, ed, "rename", "sibling", "moved")
				draftMarkerSave(t, ed, 1)
				theirs := map[string]string{"description": "theirs", "mtu": "1400"}
				want := draftMarkerWant{"moved": draftRebuildSibling(), "target": theirs, "sibling": {"mtu": "1600"}}
				if at == "moved" {
					require.True(t, other.LoadDraft())
					want = draftMarkerWant{"moved": {"description": "untouched", "mtu": "1600"}, "target": theirs}
				}
				draftRebuildSet(t, other, at, "mtu", "1600")
				draftRebuildSet(t, other, "target", "description", "theirs")
				draftMarkerSave(t, other, 1)
				draftRebuildRequire(t, ed, want)

				require.NoError(t, other.DiscardSessionPath(savedReuseDummy(at)))
				want = draftMarkerWant{"moved": draftRebuildSibling(), "target": theirs}
				draftRebuildRequire(t, ed, want)
				require.NoError(t, noteSetRouter(ed, noteFirstRouter))
				for _, saving := range []*Editor{ed, other, ed} {
					draftMarkerSave(t, saving, 1)
					draftRebuildRequire(t, ed, want)
				}

				savedDraftCommit(t, ed, staged)
				noteRequireCommitted(t, ed, draftMarkerWant{
					"moved": draftRebuildSibling(), "target": draftRebuildTarget(),
				}, noteFirstRouter)
				assert.Equal(t, []string{"set interface dummy target description"}, pendingKinds(other, other.session.ID))
				draftRebuildRequire(t, other, want)
			})
		})
	}

	t.Run("a list with a deactivated member", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReuseSeedGroups(t)
			first := savedReuseCommunity("first")
			require.NoError(t, ed.DeactivateLeafListValue(first, "send", "standard"))
			draftMarkerSave(t, ed, 1)
			check := func(where string, tree *config.Tree, extended bool) {
				t.Helper()
				list := walkPath(tree, ed.schema, first)
				require.NotNil(t, list, where)
				present, inactive := list.MultiValueMemberState("send", "standard")
				assert.True(t, present, where)
				assert.True(t, inactive, where)
				assert.Equal(t, extended, list.HasMultiValueMember("send", "extended"), where)
			}
			other := creationReviewOther(t, ed)
			require.NoError(t, other.setWholeLeafList(first, "send", []string{"standard", "extended"}))
			draftMarkerSave(t, other, 1)
			check("the colleague saved", draftMarkerSaved(t, ed), true)

			require.NoError(t, other.DiscardSessionPath(append(savedReuseCommunity("first"), "send")))
			assert.Empty(t, other.PendingChanges(other.session.ID))
			check("the colleague discarded", draftMarkerSaved(t, ed), false)
			require.NoError(t, noteSetRouter(ed, noteFirstRouter))
			draftMarkerSave(t, ed, 1)
			check("saved again", draftMarkerSaved(t, ed), false)
			savedDraftCommit(t, ed, staged)
			check("committed", committedLoadTree(t, ed, ed.originalPath), false)
		})
	})
}
