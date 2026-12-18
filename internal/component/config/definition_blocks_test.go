// Design: docs/architecture/config/yang-config-design.md -- startup validation
// Related: service_blocks.go -- exclusion of a definition and its referrers

package config

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// RegisterServiceBlockForTest registers one service block for a test and
// restores the registry on cleanup.
func RegisterServiceBlockForTest(t *testing.T, path, service string) {
	t.Helper()
	t.Cleanup(snapshotServiceBlocks())
	require.NoError(t, RegisterServiceBlock(path, service))
}

// RegisterTreeValidatorForTest registers one unscoped original-tree validator
// for a test and restores the validator registry on cleanup.
func RegisterTreeValidatorForTest(t *testing.T, name string, fn func(*Tree) error) {
	t.Helper()
	t.Cleanup(snapshotTreeValidators())
	require.NoError(t, RegisterTreeValidator(name, fn))
}

// EmptyServiceBlocksForTest empties the block registry for a test that
// registers production paths itself, and restores it on cleanup. The external
// test package links bgp/plugin, which links plugin/server, whose init
// registers bus/hub in this same binary.
func EmptyServiceBlocksForTest(t *testing.T) {
	t.Helper()
	t.Cleanup(snapshotServiceBlocks())
	serviceBlocks.Lock()
	serviceBlocks.entries = nil
	serviceBlocks.Unlock()
}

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

// VALIDATES: groupScopedFailures never scopes an external plugin's failure to
// an enclosing compiled-in service block, and soleLeftOutDefinition clears
// LeftOut when a block also carries an independent sibling failure or second
// distinct left-out definition.
// PREVENTS: pruning a compiled-in service for an external plugin's bad
// reference, or hiding sibling errors behind a single LeftOut pointer.
func TestExternalEndpointNotScopedAndSoleLeftOut(t *testing.T) {
	t.Cleanup(snapshotServiceBlocks())
	require.NoError(t, RegisterServiceBlock("service/dns-resolver", "DNS resolver"))

	pending, scoped := groupScopedFailures(nil, []SectionValidationError{{
		Section: "service",
		Err: yang.ValidationError{
			Path:             "service/dns-resolver/acme-allow",
			Type:             yang.ErrTypeReference,
			Message:          "unknown group @nco",
			Got:              "@nco",
			ExternalEndpoint: "acme-guard",
		},
	}})
	require.False(t, scoped)
	require.Nil(t, pending)

	defA := &ExcludedBlock{
		Path:       "policy/address-group[bad]",
		Service:    "address group bad",
		Key:        "bad",
		Definition: true,
		Cause:      opererr.New("bad problem", "bad why", "bad fix"),
	}
	defB := &ExcludedBlock{
		Path:       "policy/address-group[bad2]",
		Service:    "address group bad2",
		Key:        "bad2",
		Definition: true,
		Cause:      opererr.New("bad2 problem", "bad2 why", "bad2 fix"),
	}
	causeA := &leftOutDefinition{block: defA}
	causeB := &leftOutDefinition{block: defB}
	sibling := opererr.New("unknown @nope", "not defined", "set policy address-group nope cidr <prefix>")

	sole, ok := soleLeftOutDefinition([]error{causeA})
	require.True(t, ok)
	require.Equal(t, defA, sole)
	sole, ok = soleLeftOutDefinition([]error{causeA, causeA})
	require.True(t, ok)
	require.Equal(t, defA, sole)
	_, ok = soleLeftOutDefinition([]error{causeA, sibling})
	require.False(t, ok)
	_, ok = soleLeftOutDefinition([]error{causeA, causeB})
	require.False(t, ok)
	_, ok = soleLeftOutDefinition(nil)
	require.False(t, ok)

	got, ok := LeftOutBlock(causeA)
	require.True(t, ok)
	require.Equal(t, defA, got)
	_, ok = LeftOutBlock(sibling)
	require.False(t, ok)
}
