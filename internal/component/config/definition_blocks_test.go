// Design: docs/architecture/config/yang-config-design.md -- startup validation
// Related: service_blocks.go -- exclusion of a definition and its referrers

package config

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// RegisterFixtureBlocks installs the service blocks for the external tests,
// which load the production policy registrations alongside the config package.
func RegisterFixtureBlocks(t *testing.T) {
	t.Helper()
	t.Cleanup(snapshotServiceBlocks())
	require.NoError(t, RegisterServiceBlock("fixture/svc", "fixture service"))
	require.NoError(t, RegisterServiceBlock("fixture/other", "other service"))
	require.NoError(t, RegisterServiceBlock("fixture/client[*]", "fixture client"))
}

// VALIDATES: an entry validator sees each subtree and key, even an empty entry.
// PREVENTS: one invalid key excluding its valid siblings or refusing startup.
func TestScopedValidatorLeavesOutOneEntry(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	const block = "fixtures/object[*]"
	require.NoError(t, RegisterDefinitionBlock(block, "object"))
	bad := NewTree()
	good := NewTree()
	tree := NewTree()
	parent := tree.GetOrCreateContainer("fixtures")
	parent.AddListEntry("object", "good", good)
	parent.AddListEntry("object", "-bad", bad)
	cause := errors.New("invalid key")
	require.NoError(t, RegisterEntryTreeValidator("fixture-key", "/"+block, func(entry *Tree, key string) error {
		if key == "-bad" {
			require.Same(t, bad, entry)
			return cause
		}
		require.Equal(t, "good", key)
		require.Same(t, good, entry)
		return nil
	}))
	_, err := ValidateCustomSections(tree)
	require.ErrorIs(t, err, cause)
	excluded, err := excludeInvalidServiceBlocks(tree)
	require.NoError(t, err)
	require.Len(t, excluded, 1)
	require.Equal(t, "fixtures/object[-bad]", excluded[0].Path)
	require.Equal(t, "object -bad", excluded[0].Service)
	require.ErrorIs(t, excluded[0].Cause, cause)
	require.True(t, excluded[0].Definition)
	require.Equal(t, []string{"good"}, parent.ListKeys("object"))
}

// VALIDATES: registration checks happen before inspecting any data.
// PREVENTS: a mistyped list path silently disabling the entry check.
func TestEntryTreeValidatorRegistration(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	check := func(*Tree, string) error { return nil }
	for _, path := range []string{"", "[*]", "objects/[*]", "objects", "objects[*]/name", "objects[*]/child[*]"} {
		require.Error(t, RegisterEntryTreeValidator("broken", path, check), path)
		require.Error(t, RegisterDefinitionBlock(path, "object"), path)
	}
	const path = "objects[*]"
	require.Error(t, RegisterEntryTreeValidator("missing", path, nil))
	require.NoError(t, RegisterEntryTreeValidator("objects", path, check))
	require.Error(t, RegisterTreeValidator("objects", func(*Tree) error { return nil }))
	require.NoError(t, RegisterDefinitionBlock(path, "object"))
	require.Error(t, RegisterServiceBlock(path, "service"))
}
