// Design: docs/architecture/config/yang-config-design.md -- closed blocks in startup validation
// Related: service_blocks.go -- RegisterClosedBlock, keptBlocks

package config

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestClosedBlockStaysInTheTree asks whether a start keeps a closed block that
// validation refuses, and still drops a service beside it.
//
// VALIDATES: one ExcludedBlock for each, KeptEffect on the closed one alone, its
// entry left in the tree, the service removed, and the strict check refusing.
// PREVENTS: a start that never settles because the kept block fails every pass,
// and one that removes a block whose absence permits more.
// MUTATION: answer tree and sections unchanged from keptBlocks.unreported; the
// start answers the strict error after its last pass.
func TestClosedBlockStaysInTheTree(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	const (
		block  = "fixtures/object[*]"
		effect = "it refuses everything"
	)
	require.Error(t, RegisterClosedBlock(block, "object", " "), "the effect is required")
	require.NoError(t, RegisterClosedBlock(block, "object", effect))
	require.NoError(t, RegisterServiceBlock("fixtures/svc", "service"))

	cause := errors.New("cannot be decided")
	require.NoError(t, RegisterEntryTreeValidator("closed-object", block, func(_ *Tree, key string) error {
		if key == "bad" {
			return cause
		}
		return nil
	}))
	require.NoError(t, RegisterScopedTreeValidator("closed-svc", "fixtures/svc", func(tree *Tree) error {
		if tree.GetContainerPath("fixtures/svc") == nil {
			return nil
		}
		return errors.New("cannot be served")
	}))

	tree := NewTree()
	parent := tree.GetOrCreateContainer("fixtures")
	parent.AddListEntry("object", "good", NewTree())
	parent.AddListEntry("object", "bad", NewTree())
	parent.GetOrCreateContainer("svc")

	_, err := ValidateCustomSections(tree)
	require.ErrorIs(t, err, ErrCustomValidation)

	excluded, err := excludeInvalidServiceBlocks(tree)
	require.NoError(t, err)
	require.Len(t, excluded, 2)
	require.Equal(t, "fixtures/object[bad]", excluded[0].Path)
	require.Equal(t, "object bad", excluded[0].Service)
	require.Equal(t, effect, excluded[0].KeptEffect)
	require.ErrorIs(t, excluded[0].Cause, cause)
	require.Equal(t, "fixtures/svc", excluded[1].Path)
	require.Empty(t, excluded[1].KeptEffect)

	require.ElementsMatch(t, []string{"good", "bad"}, parent.ListKeys("object"))
	require.Nil(t, tree.GetContainerPath("fixtures/svc"))
	require.False(t, ServiceBlockRemoves("fixtures/object[bad]", "fixtures/object[bad]/name"))
}
