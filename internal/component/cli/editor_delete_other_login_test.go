// Design: docs/architecture/config/change-file-structural-ops.md -- one change file holds every login of an account
// Related: editor_saved_delete.go -- restoreOtherAssignments
// Related: editor_resume_unfinished_test.go -- resumeTestStore and resumeAt

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDeleteKeepsWhatAnotherLoginTyped deletes an entry, its list or its
// container in one login while another login of the same account has settings in
// that entry that it did not save.
//
// VALIDATES: the settings of the other login are still in the change file, and
// that login saves them. The setting that the deleting login typed there goes.
// PREVENTS: a delete that takes the unsaved change of another login along
// without a word.
func TestDeleteKeepsWhatAnotherLoginTyped(t *testing.T) {
	for name, path := range map[string][]string{
		"entry":     savedReuseDummy("target"),
		"list":      {"interface", "dummy"},
		"container": {"interface"},
	} {
		t.Run(name, func(t *testing.T) {
			store, configPath := resumeTestStore(t)
			older := resumeAt(t, store, configPath, 1)
			draftRebuildSet(t, older, "target", "description", "mine")
			later := resumeAt(t, store, configPath, 2)
			draftRebuildSet(t, later, "target", "mtu", "1600")

			require.NoError(t, later.DeleteByPath(path))

			file := resumeFileText(t, store, ChangePath(configPath, "thomas"))
			assert.Equal(t, 1, strings.Count(file, "description mine"), file)
			assert.NotContains(t, file, "mtu 1600")

			require.NoError(t, older.SaveDraft())
			saved := walkPath(draftMarkerSaved(t, older), older.schema, savedReuseDummy("target"))
			require.NotNil(t, saved)
			description, _ := saved.Get("description")
			assert.Equal(t, "mine", description)
		})
	}
}
