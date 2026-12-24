// Design: docs/architecture/config/change-file-structural-ops.md -- session review elides reversed activation toggles.
// Related: editor_pending_diff.go -- pendingReviewChanges, isUnchangedToggleChange.
package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestPendingReviewElidesReversedToggles proves that deactivating and then
// re-activating a path, leaf, leaf-list member, or renamed entry yields no
// spurious toggle lines in PendingReview or Diff while keeping the recorded
// structural ops intact in the change file.
//
// VALIDATES: PendingReview / Editor.Diff elides PendingChangeDeactivate and
// PendingChangeActivate rows whose target's effective inactive state in e.tree
// matches committed (or was reversed by a later toggle), without mutating the
// change file.
// PREVENTS: DeactivatePath followed by ActivatePath emitting both
// "~ activate bgp" and "~ deactivate bgp" in PendingReview / Editor.Diff.
// MUTATION: removing the isUnchangedToggleChange check in pendingReviewChanges
// causes the reversed-toggle review assertions to fail with both lines emitted.
func TestPendingReviewElidesReversedToggles(t *testing.T) {
	t.Run("path deactivate then activate produces empty review and keeps change-file ops", func(t *testing.T) {
		ed, session, configPath := newLoadSessionEditor(t, pendingCompareSiblings)
		require.True(t, ed.treeValid)
		bgpPath := []string{"bgp"}

		require.NoError(t, ed.DeactivatePath(bgpPath))
		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, "~ deactivate bgp\n", review)

		require.NoError(t, ed.ActivatePath(bgpPath))
		review, err = ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Empty(t, review, "activating a pending deactivation must produce an empty review")
		assert.Empty(t, ed.Diff(), "Editor.Diff must agree with PendingReview")

		data, err := ed.store.ReadFile(ChangePath(configPath, session.User))
		require.NoError(t, err)
		_, _, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
		require.NoError(t, err)
		require.Len(t, ops, 2, "change-file structural ops must remain intact")
		assert.Equal(t, config.StructuralOpDeactivatePath, ops[0].Type)
		assert.Equal(t, config.StructuralOpActivatePath, ops[1].Type)

		// Re-deactivating after a reversal must report only the effective
		// deactivation, never the superseded activation row.
		require.NoError(t, ed.DeactivatePath(bgpPath))
		review, err = ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, "~ deactivate bgp\n", review)
	})

	t.Run("leaf deactivate then activate produces empty review and keeps change-file ops", func(t *testing.T) {
		ed, session, configPath := newLoadSessionEditor(t, pendingCompareSiblings)
		require.True(t, ed.treeValid)
		bgpPath := []string{"bgp"}

		require.NoError(t, ed.DeactivateLeaf(bgpPath, "router-id"))
		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, "~ deactivate bgp router-id\n", review)

		require.NoError(t, ed.ActivateLeaf(bgpPath, "router-id"))
		review, err = ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Empty(t, review, "activating a pending leaf deactivation must produce an empty review")

		data, err := ed.store.ReadFile(ChangePath(configPath, session.User))
		require.NoError(t, err)
		_, _, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
		require.NoError(t, err)
		require.Len(t, ops, 2, "leaf toggle ops must remain intact in the change file")
		assert.Equal(t, config.StructuralOpDeactivateLeaf, ops[0].Type)
		assert.Equal(t, config.StructuralOpActivateLeaf, ops[1].Type)
	})

	t.Run("leaf-list member deactivate then activate produces empty review and keeps change-file ops", func(t *testing.T) {
		ed, session, configPath := newLoadSessionEditor(t, leafListSeedConfig)
		require.True(t, ed.treeValid)

		require.NoError(t, ed.DeactivateLeafListValue([]string{"system", "conntrack"}, "module", "ftp"))
		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, "~ deactivate system conntrack module ftp\n", review)

		require.NoError(t, ed.ActivateLeafListValue([]string{"system", "conntrack"}, "module", "ftp"))
		review, err = ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Empty(t, review, "activating a pending member deactivation must produce an empty review")

		data, err := ed.store.ReadFile(ChangePath(configPath, session.User))
		require.NoError(t, err)
		_, _, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
		require.NoError(t, err)
		require.Len(t, ops, 2, "member toggle ops must remain intact in the change file")
		assert.Equal(t, config.StructuralOpDeactivateMember, ops[0].Type)
		assert.Equal(t, config.StructuralOpActivateMember, ops[1].Type)
	})

	t.Run("whole leaf-list deactivate then activate produces empty review and keeps change-file ops", func(t *testing.T) {
		ed, session, configPath := newLoadSessionEditor(t, leafListSeedConfig)
		require.True(t, ed.treeValid)
		conntrackPath := []string{"system", "conntrack"}

		require.NoError(t, ed.DeactivateLeaf(conntrackPath, "module"))
		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, "~ deactivate system conntrack module\n", review)

		require.NoError(t, ed.ActivateLeaf(conntrackPath, "module"))
		review, err = ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Empty(t, review, "activating a pending whole leaf-list deactivation must produce an empty review")

		data, err := ed.store.ReadFile(ChangePath(configPath, session.User))
		require.NoError(t, err)
		_, _, ops, err := config.ParseChangeFile(string(data), config.NewSetParser(ed.schema))
		require.NoError(t, err)
		require.Len(t, ops, 2, "whole leaf-list toggle ops must remain intact in the change file")
		assert.Equal(t, config.StructuralOpDeactivateLeaf, ops[0].Type)
		assert.Equal(t, config.StructuralOpActivateLeaf, ops[1].Type)
	})

	t.Run("renamed entry reversed toggle keeps only the rename", func(t *testing.T) {
		ed, _, _ := newLoadSessionEditor(t, pendingCompareSiblings)
		require.True(t, ed.treeValid)
		gammaPath := []string{"bgp", "peer", "gamma"}

		require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "alpha", []string{"gamma"}))
		require.NoError(t, ed.DeactivatePath(gammaPath))
		require.NoError(t, ed.ActivatePath(gammaPath))

		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, "~ rename bgp peer alpha to bgp peer gamma\n", review)
	})

	t.Run("toggle recorded before rename is elided when reversed after rename", func(t *testing.T) {
		ed, _, _ := newLoadSessionEditor(t, pendingCompareSiblings)
		require.True(t, ed.treeValid)
		alphaPath := []string{"bgp", "peer", "alpha"}
		gammaPath := []string{"bgp", "peer", "gamma"}

		require.NoError(t, ed.DeactivatePath(alphaPath))
		require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "alpha", []string{"gamma"}))
		require.NoError(t, ed.ActivatePath(gammaPath))

		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Equal(t, "~ rename bgp peer alpha to bgp peer gamma\n", review)
	})

	t.Run("toggle recorded before rename survives when a new active entry takes the old key", func(t *testing.T) {
		ed, _, _ := newLoadSessionEditor(t, pendingCompareSiblings)
		require.True(t, ed.treeValid)
		alphaPath := []string{"bgp", "peer", "alpha"}

		require.NoError(t, ed.DeactivatePath(alphaPath))
		require.NoError(t, ed.RenameListEntry([]string{"bgp"}, "peer", "alpha", []string{"gamma"}))
		require.NoError(t, ed.SetValue([]string{"bgp", "peer", "alpha", "connection", "remote"}, "ip", "192.0.2.99"))

		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Contains(t, review, "~ deactivate bgp peer alpha\n", "the moved peer gamma is still deactivated")
	})

	t.Run("copy of source activated earlier in session keeps subsequent deactivation", func(t *testing.T) {
		inactiveSeed := `bgp {
    router-id 1.2.3.4
    session { asn { local 65000; } }
    inactive: peer alpha { connection { remote { ip 192.0.2.1; } } }
}`
		ed, _, _ := newLoadSessionEditor(t, inactiveSeed)
		require.True(t, ed.treeValid)
		alphaPath := []string{"bgp", "peer", "alpha"}
		deltaPath := []string{"bgp", "peer", "delta"}

		require.NoError(t, ed.ActivatePath(alphaPath))
		require.NoError(t, ed.CopyListEntry([]string{"bgp"}, "peer", "alpha", []string{"delta"}))
		require.NoError(t, ed.DeactivatePath(deltaPath))

		review, err := ed.PendingReview(nil)
		require.NoError(t, err)
		assert.Contains(t, review, "~ activate bgp peer alpha\n")
		assert.Contains(t, review, "+ copy bgp peer alpha to bgp peer delta\n")
		assert.Contains(t, review, "~ deactivate bgp peer delta\n",
			"delta was copied from activated alpha, so deactivating delta is a real change")

		// Re-activating delta returns it to its copy-time active state, eliding both delta toggles.
		require.NoError(t, ed.ActivatePath(deltaPath))
		review, err = ed.PendingReview(nil)
		require.NoError(t, err)
		assert.NotContains(t, review, "~ deactivate bgp peer delta")
		assert.NotContains(t, review, "~ activate bgp peer delta")
	})
}
