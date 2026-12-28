// Design: docs/guide/config-editor.md -- applied cleanup warnings retain recovery advice.
// Related: editor_session_cleanup_failure_test.go -- real post-publication removal refusal.

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestSessionCleanupWarningRecoveryAdvice drives real publication followed by
// the existing guarded removal fault. Both routes must retain the cause and
// applied status, and name the command that finishes the cleanup, which then
// does so.
func TestSessionCleanupWarningRecoveryAdvice(t *testing.T) {
	for _, route := range []string{"direct", "candidate"} {
		t.Run(route, func(t *testing.T) {
			fixture := newSessionCleanupFixture(t, "ssh")
			store := &sessionCleanupFailureStore{Storage: fixture.store,
				configPath: fixture.path, draftPath: DraftPath(fixture.path)}
			fixture.store = store
			fixture.current.store = store
			var warning string
			if route == "direct" {
				result, err := fixture.current.CommitSession()
				require.NoError(t, err)
				require.NotNil(t, result)
				assert.Equal(t, 1, result.Applied)
				require.Len(t, result.Warnings, 1)
				warning = result.Warnings[0]
			} else {
				result, content, err := fixture.current.CommitSessionCandidate(time.Now())
				require.NoError(t, err)
				require.NotNil(t, result)
				assert.Equal(t, 1, result.Applied)
				require.NoError(t, storage.PromoteCandidate(store, fixture.path))
				err = fixture.current.MarkCommittedContent(content)
				require.ErrorIs(t, err, errSessionCleanupRemove)
				var operatorWarning *opererr.Error
				require.ErrorAs(t, err, &operatorWarning)
				assert.Equal(t, "save", operatorWarning.Fix())
				warning = err.Error()
			}
			require.True(t, store.published)
			require.Equal(t, 1, store.refused)
			assert.Contains(t, warning, "commit applied")
			assert.Contains(t, warning, errSessionCleanupRemove.Error())
			assert.Contains(t, warning, "the configuration is in use")
			assert.Contains(t, warning, "the next command that changes something in this session finishes the cleanup")
			assert.True(t, strings.HasSuffix(warning, "\nfix: save"))
			require.True(t, store.Exists(store.draftPath), "the cleanup did not finish")

			store.published = false // The store takes the removal again.
			require.NoError(t, fixture.current.SaveDraft())
			assert.Empty(t, fixture.current.PendingChanges(fixture.current.SessionID()))
			assert.Empty(t, fixture.current.publishedSessions(store))
			fixture.checkOther(t)
		})
	}
}
