// Design: docs/architecture/config/change-file-structural-ops.md -- the last save of a leaf-list wins
// Related: editor_draft_rebuild.go -- saveLeaf
// Related: editor_resume_merge.go -- resumedLeaf, foldSavedMembers
// Related: editor_bracket_member_commit_test.go -- one member and one commit

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	resaveOne   = "192.0.2.1/24"
	resaveTwo   = "192.0.2.2/30"
	resaveThree = "192.0.2.3/30"
)

var resavePlainPath = []string{"system", "conntrack"}

// resaveCommit commits ed and compares the members with those its view showed.
func resaveCommit(t *testing.T, ed *Editor, path []string, leaf string, want ...string) {
	t.Helper()
	require.ElementsMatch(t, want, walkPath(ed.tree, ed.schema, path).GetSlice(leaf), "the screen before the commit")
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	committed := walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, path)
	require.NotNil(t, committed)
	assert.ElementsMatch(t, want, committed.GetSlice(leaf), "the committed members")
}

// TestSavedMemberDeleteThenWholeList deletes a member of a bracket leaf-list,
// saves, sets the list whole with that member in it, and commits.
//
// VALIDATES: the commit publishes the list the screen showed, whether the list
// was saved first or not, and whether the committed member was active or
// deactivated: the member listed again is active.
// PREVENTS: a member delete, saved before the list, that acts after it.
func TestSavedMemberDeleteThenWholeList(t *testing.T) {
	for _, inactive := range []string{"", resaveTwo} {
		for _, saved := range []bool{false, true} {
			t.Run("deactivated "+inactive, func(t *testing.T) {
				ed, _, _ := newLoadSessionEditor(t, validBGPConfig+bracketIfaceWithInactive(resaveOne+" "+resaveTwo, inactive))
				require.NoError(t, ed.DeleteByPath(addressMember(resaveTwo)))
				require.NoError(t, ed.SaveDraft())
				require.NoError(t, ed.SetValue(ifaceIPv4Path, "address", resaveOne+" "+resaveTwo+" "+resaveThree))
				if saved {
					require.NoError(t, ed.SaveDraft())
				}
				resaveCommit(t, ed, ifaceIPv4Path, "address", resaveOne, resaveTwo, resaveThree)
			})
		}
	}
}

// TestResumedMemberDeleteAndWholeList has one login delete a member and another
// set the whole list, in both orders, each saved and not. The later login
// resumes the earlier one.
//
// VALIDATES: what the later login typed wins in every case: its list is
// complete, or its delete holds in the list of the earlier one. The commit
// publishes what the screen showed.
// PREVENTS: a delete from before the list that empties a place in it, and a
// list from before the delete that brings the member back at the next save.
func TestResumedMemberDeleteAndWholeList(t *testing.T) {
	remove := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.DeleteByPath(addressMember(resaveTwo)))
	}
	list := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.SetValue(ifaceIPv4Path, "address", resaveOne+" "+resaveTwo+" "+resaveThree))
	}
	for _, tt := range []struct {
		name           string
		earlier, later func(*testing.T, *Editor)
		want           []string
	}{
		{"delete, then list", remove, list, []string{resaveOne, resaveTwo, resaveThree}},
		{"list, then delete", list, remove, []string{resaveOne, resaveThree}},
	} {
		for _, saved := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
			t.Run(tt.name, func(t *testing.T) {
				configPath := writeTestConfig(t, validBGPConfig+bracketIfaceWithInactive(resaveOne+" "+resaveTwo, ""))
				store := newTestTreeStore(t, configPath)
				older, ed := resumeAt(t, store, configPath, 1), resumeAt(t, store, configPath, 2)
				tt.earlier(t, older)
				if saved[0] {
					require.NoError(t, older.SaveDraft())
				}
				tt.later(t, ed)
				if saved[1] {
					require.NoError(t, ed.SaveDraft())
				}
				require.NoError(t, resumeOffered(ed))
				resaveCommit(t, ed, ifaceIPv4Path, "address", tt.want...)
			})
		}
	}
}

// TestWholeListAfterSavedListAndDelete sets the list again where the draft
// holds an earlier list of the session and, after it, a member delete.
//
// VALIDATES: the new list takes the last place, so the member it names is there.
// PREVENTS: a new list that takes the place of the old one, before the delete.
func TestWholeListAfterSavedListAndDelete(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig+bracketIfaceWithInactive(resaveOne+" "+resaveTwo, ""))
	store := newTestTreeStore(t, configPath)
	older, ed := resumeAt(t, store, configPath, 1), resumeAt(t, store, configPath, 2)
	require.NoError(t, older.SetValue(ifaceIPv4Path, "address", resaveOne+" "+resaveTwo+" "+resaveThree))
	require.NoError(t, older.SaveDraft())
	require.NoError(t, ed.DeleteByPath(addressMember(resaveTwo)))
	require.NoError(t, ed.SaveDraft())
	require.NoError(t, resumeOffered(ed))
	require.NoError(t, ed.SetValue(ifaceIPv4Path, "address", resaveTwo+" "+resaveThree))
	resaveCommit(t, ed, ifaceIPv4Path, "address", resaveTwo, resaveThree)
}

// TestColleagueMemberDeleteThenWholeList has a colleague save a member delete,
// and the operator save the whole list after it.
//
// VALIDATES: "the later save wins", for a bracket list and a plain one: the
// draft on disk, the screen and the commit hold the member the operator listed.
// A plain commit is refused, because the colleague still has the delete pending.
// PREVENTS: the delete of the colleague that acts on the list saved after it.
func TestColleagueMemberDeleteThenWholeList(t *testing.T) {
	for _, tt := range []struct {
		name, seed, leaf string
		path             []string
		member           string
		want             []string
	}{
		{
			"bracket", validBGPConfig + bracketIfaceWithInactive(resaveOne+" "+resaveTwo, ""), "address",
			ifaceIPv4Path, resaveTwo, []string{resaveOne, resaveTwo, resaveThree},
		},
		{"plain", leafListSeedConfig, "module", resavePlainPath, "ftp", []string{"ftp", "sip"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			configPath := writeTestConfig(t, tt.seed)
			store := newTestTreeStore(t, configPath)
			ed := resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart)
			other := resumeSessionEditor(t, store, configPath, "colleague", resumeEarlierStart)
			require.NoError(t, other.deleteLeafListValue(tt.path, tt.leaf, tt.member))
			require.NoError(t, other.SaveDraft())
			require.NoError(t, ed.setWholeLeafList(tt.path, tt.leaf, tt.want))
			require.NoError(t, ed.SaveDraft())
			assert.ElementsMatch(t, tt.want, walkPath(draftMarkerSaved(t, ed), ed.schema, tt.path).GetSlice(tt.leaf), "the draft read again")
			require.ElementsMatch(t, tt.want, walkPath(ed.tree, ed.schema, tt.path).GetSlice(tt.leaf), "the screen before the commit")
			result, err := ed.CommitSession()
			require.NoError(t, err)
			require.NotEmpty(t, result.Conflicts, "the colleague's delete is still pending")
			result, err = ed.CommitSessionForce()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			committed := walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, tt.path)
			require.NotNil(t, committed)
			assert.ElementsMatch(t, tt.want, committed.GetSlice(tt.leaf), "the committed members")
		})
	}
}

// TestMemberDeletedAgainAfterColleagueList saves the delete of a member, has a
// colleague save a whole list that names it, and saves the delete again.
//
// VALIDATES: "the later save wins": the draft and the screen hold the list of
// the colleague without the member.
// PREVENTS: a second delete that takes the place of the first one, before the
// list, where it does nothing.
func TestMemberDeletedAgainAfterColleagueList(t *testing.T) {
	for _, tt := range []struct {
		name, seed, leaf string
		path             []string
		member           string
		list, want       []string
	}{
		{
			"bracket", validBGPConfig + bracketIfaceWithInactive(resaveOne+" "+resaveTwo, ""), "address",
			ifaceIPv4Path, resaveTwo, []string{resaveOne, resaveTwo, resaveThree}, []string{resaveOne, resaveThree},
		},
		{"plain", leafListSeedConfig, "module", resavePlainPath, "ftp", []string{"ftp", "sip"}, []string{"sip"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			configPath := writeTestConfig(t, tt.seed)
			store := newTestTreeStore(t, configPath)
			ed := resumeSessionEditor(t, store, configPath, "thomas", resumeEarlierStart)
			other := resumeSessionEditor(t, store, configPath, "colleague", resumeEarlierStart)
			require.NoError(t, ed.deleteLeafListValue(tt.path, tt.leaf, tt.member))
			require.NoError(t, ed.SaveDraft())
			require.NoError(t, other.setWholeLeafList(tt.path, tt.leaf, tt.list))
			require.NoError(t, other.SaveDraft())
			require.True(t, ed.LoadDraft())
			require.ElementsMatch(t, tt.list, walkPath(ed.tree, ed.schema, tt.path).GetSlice(tt.leaf), "the list of the colleague shows")

			require.NoError(t, ed.deleteLeafListValue(tt.path, tt.leaf, tt.member))
			require.NoError(t, ed.SaveDraft())
			assert.ElementsMatch(t, tt.want, walkPath(draftMarkerSaved(t, ed), ed.schema, tt.path).GetSlice(tt.leaf), "the draft read again")
			assert.ElementsMatch(t, tt.want, walkPath(ed.tree, ed.schema, tt.path).GetSlice(tt.leaf), "the screen after the save")
		})
	}
}

// TestDeltaDeletedInactiveMemberStaysDeleted deletes a deactivated member of a
// plain leaf-list in an API session, then sets the list, with that member or
// without it.
//
// VALIDATES: the member is gone where the list does not name it, and active
// where it does, as in the editor of an operator.
// PREVENTS: a member the API session deleted that its commit publishes again.
func TestDeltaDeletedInactiveMemberStaysDeleted(t *testing.T) {
	for _, want := range [][]string{{"sip"}, {"ftp", "sip"}} {
		t.Run("set "+want[0], func(t *testing.T) {
			ed, configPath := newLeafListSessionEditor(t, leafListSeedConfig)
			require.NoError(t, ed.DeactivateLeafListValue(resavePlainPath, "module", "ftp"))
			result, err := ed.CommitSession()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)

			api := openDeltaEditor(t, ed.store, configPath)
			require.NoError(t, api.deleteLeafListValue(resavePlainPath, "module", "ftp"))
			require.NoError(t, api.setWholeLeafList(resavePlainPath, "module", want))
			_, err = api.CommitDelta(sourceaccess.LocalCommitOrigin(), nil)
			require.NoError(t, err)

			committed := walkPath(committedLoadTree(t, ed, configPath), ed.schema, resavePlainPath)
			require.NotNil(t, committed)
			assert.ElementsMatch(t, want, committed.GetSlice("module"))
			present, inactive := committed.MultiValueMemberState("module", "ftp")
			assert.Equal(t, len(want) == 2, present)
			assert.False(t, inactive)
		})
	}
}

// TestPlainListKeepsDeletedInactiveMemberOut deletes a deactivated member of a
// plain leaf-list and then sets the list, with that member or without it.
//
// VALIDATES: the member is active where the list names it, and gone where it
// does not, with a save between the two changes and without one.
// PREVENTS: a member the operator deleted that the commit publishes as active.
func TestPlainListKeepsDeletedInactiveMemberOut(t *testing.T) {
	for _, want := range [][]string{{"ftp", "sip"}, {"sip"}} {
		for _, saved := range []bool{false, true} {
			t.Run("set "+want[0], func(t *testing.T) {
				ed, _ := newLeafListSessionEditor(t, leafListSeedConfig)
				require.NoError(t, ed.DeactivateLeafListValue(resavePlainPath, "module", "ftp"))
				_, err := ed.CommitSession()
				require.NoError(t, err)
				require.NoError(t, ed.RefreshCommittedView())

				require.NoError(t, ed.deleteLeafListValue(resavePlainPath, "module", "ftp"))
				if saved {
					require.NoError(t, ed.SaveDraft())
				}
				require.NoError(t, ed.setWholeLeafList(resavePlainPath, "module", want))
				resaveCommit(t, ed, resavePlainPath, "module", want...)
				committed := walkPath(committedLoadTree(t, ed, ed.originalPath), ed.schema, resavePlainPath)
				present, inactive := committed.MultiValueMemberState("module", "ftp")
				assert.Equal(t, len(want) == 2, present)
				assert.False(t, inactive)
			})
		}
	}
}
