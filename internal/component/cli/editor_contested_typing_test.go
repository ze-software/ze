// Design: docs/architecture/config/change-file-structural-ops.md -- what a change was typed against.
// Related: editor_change_base.go -- openedValue.
// Related: editor_draft.go -- writeThroughSet, writeThroughDelete and copyPendingListEntry record the previous value.
// Related: editor_draft_rebuild_test.go -- TestContestedLeafLastSaved, the save of one leaf by two accounts.

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// The key that the seed holds, the one a colleague commits, and the one typed
// over it.
const (
	contestedKeyOpened = "md5-opened-51c0"
	contestedKeyTheirs = "md5-theirs-7ab2"
	contestedKeyTyped  = "md5-typed-e94d"
)

// contestedOpen opens a session on the seed with a peer key in it, and then has
// a colleague commit what theirs types. The session did not look since.
func contestedOpen(t *testing.T, theirs func(t *testing.T, other *Editor)) *Editor {
	t.Helper()
	seed := strings.Replace(savedReplaySeed, "\t\tconnection {\n",
		"\t\tconnection {\n\t\t\tmd5 { password "+contestedKeyOpened+"; }\n", 1)
	require.Contains(t, seed, contestedKeyOpened)
	ed, _, _ := newLoadSessionEditor(t, seed)
	require.True(t, ed.treeValid)
	other := creationReviewOther(t, ed)
	theirs(t, other)
	savedReplayCommit(t, other)
	return ed
}

// contestedReported answers what the conflicts say about the leaf: where it is
// contested, and the three values.
func contestedReported(conflicts []Conflict) []Conflict {
	var reported []Conflict
	for i := range conflicts {
		c := &conflicts[i]
		reported = append(reported, Conflict{
			Path: c.Path, Type: c.Type,
			MyValue: c.MyValue, OtherValue: c.OtherValue, PreviousValue: c.PreviousValue,
		})
	}
	return reported
}

// TestContestedLeafCommittedBeforeTyping has a colleague commit a leaf after
// the session opened and before it types its own value.
//
// VALIDATES: AC-32, the commit: it asks about the leaf with the value of both and
// the value that the session opened, for a setting, a deletion and an edit that
// a copy carries, and shows no secret. AC-31: where the session also deleted the
// entry of that leaf, it asks about the entry first, with what the colleague
// changed in it. After the session looks at the committed configuration again, it
// types over that value and nothing is asked.
// PREVENTS: a value committed by a colleague replaced without a question,
// because the session typed after that commit and never saw it.
func TestContestedLeafCommittedBeforeTyping(t *testing.T) {
	target := savedReuseDummy("target")
	md5 := []string{"bgp", "peer", "peer1", "connection", "md5"}
	masked := config.SecretDataPlaceholder
	for _, tc := range []struct {
		name         string
		theirs, mine func(t *testing.T, ed *Editor)
		// deletion is the printed question about an entry that mine deletes. It
		// is empty where mine deletes none.
		deletion string
		want     []Conflict
	}{
		{
			"set",
			func(t *testing.T, ed *Editor) { t.Helper(); draftRebuildSet(t, ed, "target", "mtu", "1500") },
			func(t *testing.T, ed *Editor) { t.Helper(); draftRebuildSet(t, ed, "target", "mtu", "1600") },
			"", []Conflict{{Path: "interface dummy target mtu", Type: ConflictStale, MyValue: "1600", OtherValue: "1500", PreviousValue: "1400"}},
		},
		{
			"delete",
			func(t *testing.T, ed *Editor) { t.Helper(); draftRebuildSet(t, ed, "target", "description", "theirs") },
			func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.DeleteValue(target, "description"))
			},
			"", []Conflict{{Path: "interface dummy target description", Type: ConflictStale, OtherValue: "theirs", PreviousValue: "original"}},
		},
		{
			"secret",
			func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.SetValue(md5, "password", contestedKeyTheirs))
			},
			func(t *testing.T, ed *Editor) {
				t.Helper()
				require.NoError(t, ed.SetValue(md5, "password", contestedKeyTyped))
			},
			"", []Conflict{{Path: "bgp peer peer1 connection md5 password", Type: ConflictStale, MyValue: masked, OtherValue: masked, PreviousValue: masked}},
		},
		{
			"copy onto a deleted name",
			func(t *testing.T, ed *Editor) { t.Helper(); draftRebuildSet(t, ed, "target", "mtu", "1500") },
			func(t *testing.T, ed *Editor) {
				t.Helper()
				draftRebuildSet(t, ed, "sibling", "mtu", "1600")
				require.NoError(t, ed.DeleteByPath(target))
				savedReuseMove(t, ed, "copy", "sibling", "target")
			},
			"commit refused: interface dummy target was changed by alice since you deleted it\n" +
				"    - interface dummy target mtu 1400\n" +
				"    + interface dummy target mtu 1500\n" +
				"    fix: commit now force deletes it anyway, or discard interface dummy target keeps it\n",
			[]Conflict{
				{Path: "interface dummy target", Type: ConflictStale},
				{Path: "interface dummy target mtu", Type: ConflictStale, MyValue: "1600", OtherValue: "1500", PreviousValue: "1400"},
			},
		},
	} {
		for _, staged := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: "/direct", true: "/staged"}[staged], func(t *testing.T) {
				ed := contestedOpen(t, tc.theirs)
				committed := readActive(t, ed.store, ed.originalPath)
				tc.mine(t, ed)
				result, _ := commitRound6(t, ed, ed.originalPath, staged)
				assert.Equal(t, tc.want, contestedReported(result.Conflicts))
				assert.Zero(t, result.Applied)
				assert.Equal(t, committed, readActive(t, ed.store, ed.originalPath), "nothing was committed")
				printed := commitConflictsText(result.Conflicts)
				assert.Contains(t, printed, tc.deletion)
				for _, key := range []string{contestedKeyOpened, contestedKeyTheirs, contestedKeyTyped, "$9$"} {
					assert.NotContains(t, printed, key)
				}

				looked := contestedOpen(t, tc.theirs)
				require.NoError(t, looked.RefreshCommittedView())
				tc.mine(t, looked)
				result, _ = commitRound6(t, looked, looked.originalPath, staged)
				assert.Empty(t, result.Conflicts, "after a look at the committed value")
				assert.NotZero(t, result.Applied)
			})
		}
	}
}

// TestContestedLeafTypedAgain types a value again after the commit asked about
// it, and then takes the change out and types it once more.
//
// VALIDATES: AC-32: typing again is no answer, so the commit asks again, with the
// value that the session opened. A discard of the change shows the committed
// value, and what is typed over that commits.
// PREVENTS: a question that ends without an answer, and one that no command but
// force can end.
func TestContestedLeafTypedAgain(t *testing.T) {
	ed := contestedOpen(t, func(t *testing.T, other *Editor) {
		t.Helper()
		draftRebuildSet(t, other, "target", "mtu", "1500")
	})
	for _, mtu := range []string{"1600", "1700"} {
		draftRebuildSet(t, ed, "target", "mtu", mtu)
		result, err := ed.CommitSession()
		require.NoError(t, err)
		require.Equal(t, []Conflict{{
			Path: "interface dummy target mtu", Type: ConflictStale,
			MyValue: mtu, OtherValue: "1500", PreviousValue: "1400",
		}}, contestedReported(result.Conflicts))
	}

	require.NoError(t, ed.DiscardSessionPath([]string{"interface", "dummy", "target", "mtu"}))
	draftRebuildSet(t, ed, "target", "mtu", "1700")
	tree := savedReplayCommit(t, ed)
	savedReplayRequireLeaves(t, ed, tree, "target", map[string]string{"description": "original", "mtu": "1700"})
}
