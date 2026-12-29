// Design: docs/architecture/config/change-file-structural-ops.md -- a saved change that does not fit the committed configuration.
// Related: editor_commit_unfitting_test.go -- the same for a rename, a copy of a committed entry and an activation.
// Related: editor_bracket_round6_test.go -- TestInsertConflictNamesInsertOnce, the text about an inserted member.

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestSaveSaysTheSourceIsNotCommitted copies an entry that is only a colleague's
// saved change, sets something in the copy, and saves.
//
// VALIDATES: AC-28: the draft holds the copy with the content of its source and the
// setting, whoever saves. Each save of the copy says that its source is not
// committed. The commit is refused, forced or not, until the source is committed,
// and then publishes the copy whole. The owner's commit is asked about the copy when
// the owner renames the source away or sets something at the new name, and it
// publishes nothing. A setting of the copier in the source asks nothing.
// PREVENTS: a copy published without what it was copied from, somebody who
// learns only at the commit that it cannot be published yet, and an owner who takes
// the source of a copy away with no word about it.
func TestSaveSaysTheSourceIsNotCommitted(t *testing.T) {
	const cause = "  STALE interface dummy clone: you=copy interface dummy fresh to interface dummy clone, committed=copy source missing\n" +
		"    fix: discard interface dummy clone drops your changes there\n"
	source := map[string]string{"mtu": "1500"}
	clone := map[string]string{"mtu": "1500", "description": "theirs"}
	// open has thomas save fresh, and alice a copy of it.
	open := func(t *testing.T) (ed, other *Editor) {
		t.Helper()
		ed = savedReplayEditor(t)
		draftRebuildSet(t, ed, "fresh", "mtu", "1500")
		draftMarkerSave(t, ed, 1)
		other = creationReviewOther(t, ed)
		require.True(t, other.LoadDraft())
		savedReuseMove(t, other, "copy", "fresh", "clone")
		draftRebuildSet(t, other, "clone", "description", "theirs")
		draftMarkerSave(t, other, 1)
		return ed, other
	}
	published := draftMarkerWant{
		"sibling": draftRebuildSibling(), "target": draftRebuildTarget(), "fresh": source, "clone": clone,
	}

	t.Run("told and refused", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := open(t)
			draftRebuildRequire(t, ed, published)
			draftRebuildSet(t, ed, "sibling", "mtu", "1310")
			for _, saving := range []*Editor{ed, other} {
				draftMarkerSave(t, saving, 1)
				draftRebuildRequire(t, ed, draftMarkerWant{
					"sibling": {"description": "untouched", "mtu": "1310"}, "target": draftRebuildTarget(),
					"fresh": source, "clone": clone,
				})
				notice := other.SaveNotice()
				assert.Contains(t, notice, unfittingNotice)
				assert.Contains(t, notice, cause)
			}

			text := questionRefused(t, other, staged)
			assert.Contains(t, text, cause)
			assert.NotContains(t, text, commitNowForce)
			assert.Contains(t, unfittingForced(t, other, staged), cause)
			noteRequireCommitted(t, ed, noteUnswapped(), "1.2.3.4")
		})
	})
	t.Run("the source is committed from elsewhere", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := open(t)
			require.NoError(t, ed.DiscardSessionPath(nil))
			assert.Contains(t, questionRefused(t, other, staged), cause)
			staleAPICommit(t, other, "set interface dummy fresh mtu 1500")
			assert.Empty(t, other.SaveNotice())
			savedDraftCommit(t, other, staged)
			assert.Equal(t, published, draftRebuildLeaves(t, other, committedLoadTree(t, other, other.originalPath)))
		})
	})
	t.Run("the source is committed by its owner", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := open(t)
			savedDraftCommit(t, ed, staged)
			assert.Empty(t, other.SaveNotice())
			savedDraftCommit(t, other, staged)
			assert.Equal(t, published, draftRebuildLeaves(t, other, committedLoadTree(t, other, other.originalPath)))
		})
	})
	t.Run("the copier set something in the source", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := open(t)
			draftRebuildSet(t, other, "fresh", "description", "added")
			draftMarkerSave(t, other, 1)
			savedDraftCommit(t, ed, staged)
			committed := draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath))
			assert.Equal(t, source, committed["fresh"], "the commit publishes what its owner set")
			assert.NotContains(t, committed, "clone")
			savedDraftCommit(t, other, staged)
			committed = draftRebuildLeaves(t, other, committedLoadTree(t, other, other.originalPath))
			assert.Equal(t, map[string]string{"mtu": "1500", "description": "added"}, committed["fresh"])
			assert.Equal(t, clone, committed["clone"])
		})
	})
	t.Run("a forced commit of the owner leaves the copy pending", func(t *testing.T) {
		ed, other := open(t)
		result, err := ed.CommitSessionForce()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
		assert.Empty(t, other.TakeDiscardNotice(), "nothing of the copier was dropped")
		savedDraftCommit(t, other, false)
		assert.Equal(t, published, draftRebuildLeaves(t, other, committedLoadTree(t, other, other.originalPath)))
	})
	t.Run("the owner is asked when the copy loses its source or its name", func(t *testing.T) {
		// renameAway has the owner rename the source and save, and then the copier,
		// whose view still shows the source, copy it. In the other order the rename
		// is refused when it is typed ("a rename of the source while the copy is
		// pending" below).
		renameAway := func(t *testing.T, ed, other *Editor) {
			t.Helper()
			require.NoError(t, other.DiscardSessionPath(nil))
			savedReuseMove(t, ed, "rename", "fresh", "moved")
			draftMarkerSave(t, ed, 1)
			savedReuseMove(t, other, "copy", "fresh", "clone")
			draftMarkerSave(t, other, 1)
		}
		const copies = "commit refused: alice copies interface dummy fresh to interface dummy clone, and you have pending changes in "
		const renames = "commit refused: you rename interface dummy fresh to interface dummy moved, " +
			"and alice has pending changes in interface dummy fresh\n"
		for name, tc := range map[string]struct {
			change func(t *testing.T, ed, other *Editor)
			asks   string
		}{
			"the owner set something at the new name": {func(t *testing.T, ed, _ *Editor) {
				t.Helper()
				require.True(t, ed.LoadDraft())
				draftRebuildSet(t, ed, "clone", "mtu", "1400")
				draftMarkerSave(t, ed, 1)
			}, copies + "interface dummy clone. "},
			"the owner renamed the source away": {renameAway, renames},
			"the owner deleted the source": {func(t *testing.T, ed, _ *Editor) {
				t.Helper()
				require.NoError(t, ed.DeleteByPath([]string{"interface", "dummy", "fresh"}))
				draftMarkerSave(t, ed, 1)
			}, "interface dummy fresh"},
			"the owner renamed the source away and set the name again": {func(t *testing.T, ed, other *Editor) {
				t.Helper()
				renameAway(t, ed, other)
				draftRebuildSet(t, ed, "fresh", "mtu", "1600")
				draftMarkerSave(t, ed, 1)
			}, renames},
		} {
			t.Run(name, func(t *testing.T) {
				questionBothWays(t, func(t *testing.T, staged bool) {
					ed, other := open(t)
					tc.change(t, ed, other)
					_, err := ed.CommitCandidate(false)
					asked := RefusedConflicts(err)
					for i := range asked {
						assert.Equal(t, ConflictLive, asked[i].Type, asked[i].Problem)
					}
					assert.Contains(t, questionRefused(t, ed, staged), tc.asks)
					noteRequireCommitted(t, ed, noteUnswapped(), "1.2.3.4")
				})
			})
		}
	})
	t.Run("a rename of the source while the copy is pending", func(t *testing.T) {
		ed, other := open(t)
		before := noteStored(t, ed.store, ChangePath(ed.originalPath, ed.session.User))
		require.ErrorContains(t, ed.RenameListEntry([]string{"interface"}, "dummy", "fresh", []string{"moved"}),
			"pending change conflict with "+other.session.ID+" at interface dummy fresh")
		assert.Equal(t, before, noteStored(t, ed.store, ChangePath(ed.originalPath, ed.session.User)), "a refused rename records nothing")
		draftRebuildRequire(t, ed, published)
	})
}

// TestForceOverAMemberConflict inserts a member beside one that a colleague then
// removes with a commit of their own.
//
// VALIDATES: AC-33 for a member: both can still save. Each save tells the one who
// inserted. The commit is refused with the insert, the cause and the discard that
// drops it, and a forced one with the same text and nothing applied. That discard
// ends it, and the other change is then committed.
// PREVENTS: a forced commit that puts the member at some other place or leaves it
// out in silence, and a save that says nothing.
func TestForceOverAMemberConflict(t *testing.T) {
	const list = "bgp group first session community send"
	const unfit = "  STALE " + list + ": you=insert " + list + " large before extended, committed=insert reference removed (was extended)\n" +
		"    fix: discard " + list + " large drops the insert and your other changes to that member; " +
		"then insert it beside one the commit holds\n"
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := savedReuseSeedGroups(t)
		first := savedReuseCommunity("first")
		require.NoError(t, ed.SetValue(first, "send", "extended"))
		savedReplayCommitted(t, ed)
		requireMembers := func(where string, tree *config.Tree, want map[string]bool) {
			t.Helper()
			node := walkPath(tree, ed.schema, first)
			require.NotNil(t, node, where)
			for _, member := range []string{"standard", "extended", "large"} {
				assert.Equal(t, want[member], node.HasMultiValueMember("send", member), "%s: %s", where, member)
			}
		}

		require.NoError(t, ed.InsertLeafListValue(first, "send", "large", config.InsertBefore, "extended"))
		require.NoError(t, noteSetRouter(ed, noteFirstRouter))
		draftMarkerSave(t, ed, 1)
		assert.Empty(t, ed.SaveNotice(), "everything fits")
		requireMembers("draft", draftMarkerSaved(t, ed), map[string]bool{"standard": true, "extended": true, "large": true})

		other := creationReviewOther(t, ed)
		require.NoError(t, other.DeleteByPath(append(savedReuseCommunity("first"), "send", "extended")))
		savedDraftCommit(t, other, staged)
		draftRebuildSet(t, other, "sibling", "mtu", "1310")
		draftMarkerSave(t, other, 1)

		left := map[string]bool{"standard": true}
		for range 2 {
			draftMarkerSave(t, ed, 1)
			assert.Equal(t, unfittingNotice+unfit, ed.SaveNotice())
			requireMembers("draft without the insert", draftMarkerSaved(t, ed), left)
		}
		assert.Equal(t, staleHeading+unfit, questionRefused(t, ed, staged))
		assert.Equal(t, staleHeading+unfit, unfittingForced(t, ed, staged))
		requireMembers("nothing was applied", committedLoadTree(t, ed, ed.originalPath), left)

		require.NoError(t, ed.DiscardSessionPath(append(savedReuseCommunity("first"), "send", "large")))
		assert.Empty(t, ed.SaveNotice())
		savedDraftCommit(t, ed, staged)
		requireMembers("committed", committedLoadTree(t, ed, ed.originalPath), left)
		noteRequireCommitted(t, ed, noteUnswapped(), noteFirstRouter)
		assert.Equal(t, []string{"set interface dummy sibling mtu"}, pendingKinds(other, other.session.ID))
	})
}
