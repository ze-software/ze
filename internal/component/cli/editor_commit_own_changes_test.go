// Design: docs/architecture/config/change-file-structural-ops.md -- a commit is judged by the changes it publishes
// Related: editor_commit_candidate.go -- CommitCandidate
// Related: editor_commit_unfinished_check_test.go -- the same text beside a commit that did not finish

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCommitIsJudgedByItsOwnChanges has marie and thomas save in the shared
// draft. One of them names a BFD profile that is not there.
//
// VALIDATES: a mistake that marie saved does not refuse the commit of thomas,
// forced or not, nor its verification, and is not published. A valid value that
// marie saved over the mistake of thomas does not hide it: his forced commit is
// refused, and the configuration stays.
// PREVENTS: a commit judged by the screen, which has what colleagues saved: one
// that nobody can force until a colleague repairs a draft, and one that
// publishes a configuration which no validation saw.
func TestCommitIsJudgedByItsOwnChanges(t *testing.T) {
	seed := strings.Replace(unfinishedCheckSeed, "bfd {\n", "bfd {\n\tprofile slow { detect-multiplier 5; }\n", 1)
	session := []string{"bfd", "single-hop-session", "192.0.2.9"}
	open := func(t *testing.T) (thomas, marie *Editor, model Model) {
		t.Helper()
		configPath := writeTestConfig(t, seed)
		store := newTestTreeStore(t, configPath)
		createConfig(t, store, configPath, seed)
		thomas = resumeAt(t, store, configPath, 1)
		marie = resumeSessionEditor(t, store, configPath, "marie", resumeEarlierStart.Add(2*time.Hour))
		model, err := NewModel(thomas, FilesystemAuthorityOperatorLocal)
		require.NoError(t, err)
		return thomas, marie, model
	}

	for _, command := range []string{"commit now", "commit now force"} {
		t.Run("mistake of a colleague/"+command, func(t *testing.T) {
			thomas, marie, model := open(t)
			require.NoError(t, marie.SetValue(session, "profile", "missing"))
			require.NoError(t, marie.SaveDraft())
			require.NoError(t, thomas.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
			require.NoError(t, thomas.SaveDraft())
			require.Contains(t, thomas.WorkingContent(), "missing", "the screen has what marie saved")

			verified, err := model.dispatchCommand("commit verify")
			require.NoError(t, err)
			assert.Contains(t, verified.statusMessage, "the candidate is valid", verified.output)

			result, err := model.dispatchCommand(command)
			require.NoError(t, err)
			require.Contains(t, result.statusMessage, "Session committed: 1 change(s) applied", result.output)
			committed := noteStored(t, thomas.store, thomas.originalPath)
			assert.Contains(t, committed, "9.9.9.9")
			assert.NotContains(t, committed, "missing")
		})
	}

	t.Run("own mistake under the value of a colleague", func(t *testing.T) {
		thomas, marie, model := open(t)
		before := noteStored(t, thomas.store, thomas.originalPath)
		require.NoError(t, thomas.SetValue(session, "profile", "missing"))
		require.NoError(t, thomas.SaveDraft())
		require.NoError(t, marie.SetValue(session, "profile", "slow"))
		require.NoError(t, marie.SaveDraft())

		result, err := model.dispatchCommand("commit now force")
		require.NoError(t, err)
		assert.Contains(t, result.statusMessage, "commit blocked: 1 error(s)", result.output)
		assert.Equal(t, before, noteStored(t, thomas.store, thomas.originalPath))
	})
}
