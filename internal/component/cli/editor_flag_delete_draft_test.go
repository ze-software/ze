// Design: docs/architecture/config/change-file-structural-ops.md -- a flag that one session sets and another deletes stays readable.
// Related: editor_draft_people_test.go -- the saved changes of several sessions.

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
)

// TestFlagSetAndDeletedByTwoSessions has one session set a flag and another delete
// it. The two are colleagues, or two logins of one account that share a change
// file, with the flag saved before the delete or not.
//
// VALIDATES: every later edit and save works, the saved draft can be read, it lacks
// the flag, and the change of each session stays pending for it.
// PREVENTS: a flag printed with a value that no reader takes: the save reports
// success, and then nobody can read the draft or, unsaved, the change file.
func TestFlagSetAndDeletedByTwoSessions(t *testing.T) {
	conntrack := []string{"system", "conntrack"}
	for _, tc := range []struct {
		name  string
		open  func(*testing.T, *Editor) *Editor
		saved bool
	}{
		{"a colleague", creationReviewOther, true},
		{"another login, flag saved", sessionViewLater, true},
		{"another login, flag not saved", sessionViewLater, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(ed *Editor, line string) {
				t.Helper()
				_, err := ed.ExecuteConfigCommand(contract.ConfigCommandRequest{Line: line})
				require.NoError(t, err, line)
			}
			ed, _, _ := newLoadSessionEditor(t, validBGPConfig)
			run(ed, "set system host edge")
			require.NoError(t, ed.SaveDraft())
			run(ed, "set system conntrack accounting")
			if tc.saved {
				require.NoError(t, ed.SaveDraft())
			}

			other := tc.open(t, ed)
			require.True(t, other.LoadDraft(), "the other session sees the flag")
			run(other, "delete system conntrack accounting")
			run(ed, "set system conntrack timestamp")
			require.NoError(t, ed.SaveDraft())
			require.NoError(t, other.SaveDraft())

			requireDraft := func() {
				t.Helper()
				saved, err := other.readSavedDraft(other.store)
				require.NoError(t, err)
				tracked := walkPath(saved.tree, other.schema, conntrack)
				require.NotNil(t, tracked)
				_, set := tracked.Get("accounting")
				assert.False(t, set, "the delete was saved last")
				_, set = tracked.Get("timestamp")
				assert.True(t, set)
			}
			requireDraft()
			run(ed, "set system domain example.net")
			require.NoError(t, ed.SaveDraft(), "the draft is read and written again")
			requireDraft()
			assert.ElementsMatch(t, []string{
				"set system host", "set system conntrack accounting", "set system conntrack timestamp", "set system domain",
			}, pendingKinds(ed, ed.session.ID))
			assert.Equal(t, []string{"delete system conntrack accounting"}, pendingKinds(other, other.session.ID))
		})
	}
}
