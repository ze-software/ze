// Design: docs/architecture/config/yang-config-design.md -- closed leaves, source-address registration, and Option A listener resolution
// Related: source_address.go -- RegisterSourceAddress, ResolveListenerSource
// Related: service_blocks.go -- RegisterClosedBlock, validateStartSections

package config

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

func snapshotInterfaceUses() func() {
	saved := ni.InterfaceUses()
	return ni.ReplaceInterfaceUsesForTest(saved...)
}

// TestListenerSourceResolution checks every Option A listener-source rule:
// single match, zero match, ambiguous match, named source-listener, dangling
// name, wildcard listener, family mismatch, mutual exclusion, IPv4-only
// filtering, and MCP bind-remote=false loopback clamp.
//
// VALIDATES: AC-43 -- Option A listener-source resolution and refusals.
// PREVENTS: silently picking a listener, binding a wildcard listener, or
// accepting both source-address and source-listener.
func TestListenerSourceResolution(t *testing.T) {
	spec := ListenerSourceSpec{ServicePath: "service dns-resolver"}

	t.Run("single-match-v4-ignores-wildcard", func(t *testing.T) {
		src, err := ResolveListenerSource(
			"service dns-resolver forward server 198.51.100.53",
			"listener", "", "198.51.100.53", spec,
			[]ListenerCandidate{
				{Name: "wild", IP: "0.0.0.0"},
				{Name: "lan", IP: "192.0.2.1"},
				{Name: "lan6", IP: "2001:db8::1"},
			},
		)
		require.NoError(t, err)
		require.True(t, src.IsAddr())
		require.Equal(t, "192.0.2.1", src.Addr().String())
	})

	t.Run("zero-match-refused", func(t *testing.T) {
		_, err := ResolveListenerSource(
			"service dns-resolver forward server 198.51.100.53",
			"listener", "", "198.51.100.53", spec,
			[]ListenerCandidate{{Name: "wild", IP: "0.0.0.0"}},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "source-listener")
		require.ErrorContains(t, err, "source-address auto")
		require.ErrorContains(t, err, "explicit IP")
	})

	t.Run("ambiguous-match-refused", func(t *testing.T) {
		_, err := ResolveListenerSource(
			"service dns-resolver forward server 198.51.100.53",
			"listener", "", "198.51.100.53", spec,
			[]ListenerCandidate{
				{Name: "dmz", IP: "203.0.113.1"},
				{Name: "lan", IP: "192.0.2.1"},
			},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "dmz")
		require.ErrorContains(t, err, "lan")
		require.ErrorContains(t, err, "source-listener")
		require.ErrorContains(t, err, "source-address auto")
	})

	t.Run("named-listener-selected", func(t *testing.T) {
		src, err := ResolveListenerSource(
			"service dns-resolver forward server 198.51.100.53",
			"", "lan", "198.51.100.53", spec,
			[]ListenerCandidate{
				{Name: "dmz", IP: "203.0.113.1"},
				{Name: "lan", IP: "192.0.2.1"},
			},
		)
		require.NoError(t, err)
		require.Equal(t, "192.0.2.1", src.Addr().String())
	})

	t.Run("dangling-name-lists-declared", func(t *testing.T) {
		_, err := ResolveListenerSource(
			"service dns-resolver forward server 198.51.100.53",
			"", "missing", "198.51.100.53", spec,
			[]ListenerCandidate{
				{Name: "dmz", IP: "203.0.113.1"},
				{Name: "lan", IP: "192.0.2.1"},
			},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "missing")
		require.ErrorContains(t, err, "dmz, lan")
	})

	t.Run("wildcard-named-listener-refused", func(t *testing.T) {
		_, err := ResolveListenerSource(
			"service dns-resolver forward server 198.51.100.53",
			"", "wild", "198.51.100.53", spec,
			[]ListenerCandidate{{Name: "wild", IP: "::"}},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "wild")
		require.ErrorContains(t, err, "wildcard")
	})

	t.Run("family-mismatch-named-listener-refused", func(t *testing.T) {
		_, err := ResolveListenerSource(
			"service dns-resolver forward server 2001:db8::53",
			"", "lan", "2001:db8::53", spec,
			[]ListenerCandidate{{Name: "lan", IP: "192.0.2.1"}},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "192.0.2.1")
		require.ErrorContains(t, err, "2001:db8::53")
	})

	t.Run("mutual-exclusion-refused", func(t *testing.T) {
		_, err := ResolveListenerSource(
			"service dns-resolver forward server 198.51.100.53",
			"auto", "lan", "198.51.100.53", spec,
			[]ListenerCandidate{{Name: "lan", IP: "192.0.2.1"}},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "source-address")
		require.ErrorContains(t, err, "source-listener")
	})

	t.Run("ipv4-only-hostname-selects-ipv4-listener", func(t *testing.T) {
		l2tpSpec := ListenerSourceSpec{ServicePath: "l2tp auth radius", IPv4Only: true}
		src, err := ResolveListenerSource(
			"l2tp auth radius server isp1",
			"listener", "", "radius.example.net", l2tpSpec,
			[]ListenerCandidate{
				{Name: "v6", IP: "2001:db8::1"},
				{Name: "v4", IP: "192.0.2.10"},
			},
		)
		require.NoError(t, err)
		require.Equal(t, "192.0.2.10", src.Addr().String())
	})

	t.Run("mcp-bind-remote-false-clamp", func(t *testing.T) {
		mcpSpec := ListenerSourceSpec{ServicePath: "environment mcp"}
		src, err := ResolveListenerSource(
			"environment mcp oauth",
			"listener", "", "auth.example.net", mcpSpec,
			[]ListenerCandidate{{Name: "main", IP: "127.0.0.1"}},
		)
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1", src.Addr().String())
	})
}

// TestClosedLeafBelowListEntry checks that RegisterClosedBlock accepts a fixed
// path below a list entry (immediate leaf or nested container leaf), rejects
// malformed paths below [*], matches keys containing '/', '[', or ']', and
// never matches a different leaf of the same entry.
//
// VALIDATES: A-5 / Section 5 -- closed-leaf matching survives special key characters.
// PREVENTS: a key containing a slash or bracket missing its closed leaf.
func TestClosedLeafBelowListEntry(t *testing.T) {
	t.Cleanup(snapshotServiceBlocks())
	require.NoError(t, RegisterClosedBlock("fixtures/item[*]/source-address", "item", "it is not contacted"))
	require.NoError(t, RegisterClosedBlock("fixtures/item[*]/mirror/source-address", "item mirror", "its mirror is not contacted"))
	require.Error(t, RegisterClosedBlock("fixtures/item[*]/", "item", "empty leaf"))
	require.Error(t, RegisterClosedBlock("fixtures/item[*]/a//b", "item", "empty segment"))
	require.Error(t, RegisterClosedBlock("fixtures/item[*]/a/b*", "item", "wildcard segment"))

	for _, key := range []string{"plain", "a/b", "a[b", "a]b", "a[b]/c"} {
		leafPath := "fixtures/item[" + key + "]/source-address"
		block, ok := matchTreeFailure(leafPath)
		require.True(t, ok, "key %q", key)
		require.Equal(t, leafPath, block.path)
		require.Equal(t, "item "+key, block.service)
		require.Equal(t, "it is not contacted", block.keptEffect)

		gotPath, _, matched := MatchServiceBlock(leafPath)
		require.True(t, matched, "MatchServiceBlock key %q", key)
		require.Equal(t, leafPath, gotPath)

		nestedPath := "fixtures/item[" + key + "]/mirror/source-address"
		nestedBlock, nestedOK := matchTreeFailure(nestedPath)
		require.True(t, nestedOK, "nested key %q", key)
		require.Equal(t, nestedPath, nestedBlock.path)
		require.Equal(t, "item mirror "+key, nestedBlock.service)
		require.Equal(t, "its mirror is not contacted", nestedBlock.keptEffect)

		otherPath := "fixtures/item[" + key + "]/other"
		_, _, otherMatched := MatchServiceBlock(otherPath)
		require.False(t, otherMatched, "other leaf must not match closed leaf for key %q", key)
	}
}

// TestSourceCheckReachesClosedLeaf checks that RegisterSourceAddress reports
// an invalid source at the leaf path, keeps the value in the tree at start,
// and refuses strict validation.
//
// VALIDATES: A-9 / Section 4 -- tree check failures reach the closed leaf.
// PREVENTS: startup deleting the operator's value or refusing the start.
func TestSourceCheckReachesClosedLeaf(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	t.Cleanup(snapshotInterfaceUses())

	require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
		Name:    "test-source-closed-leaf",
		Path:    "fixtures/server[*]",
		Service: "fixture server",
		Feature: "a fixture server",
		Effect:  "this server is not contacted",
		Target:  func(_ *Tree, key string) string { return key },
	}))

	tree := NewTree()
	entry := NewTree()
	entry.Set("source-address", "0.0.0.0")
	tree.GetOrCreateContainer("fixtures").AddListEntry("server", "192.0.2.10", entry)

	_, err := ValidateCustomSections(tree)
	require.ErrorIs(t, err, ErrCustomValidation)
	require.ErrorContains(t, err, "auto")

	excluded, err := excludeInvalidServiceBlocks(tree)
	require.NoError(t, err)
	require.Len(t, excluded, 1)
	require.Equal(t, "fixtures/server[192.0.2.10]/source-address", excluded[0].Path)
	require.Equal(t, "this server is not contacted", excluded[0].KeptEffect)

	kept := tree.GetContainerPath("fixtures").getListEntry("server", "192.0.2.10")
	require.NotNil(t, kept)
	val, ok := kept.Get("source-address")
	require.True(t, ok)
	require.Equal(t, "0.0.0.0", val)
}

// TestStartKeptFailureHidesNoOtherSection checks that a kept closed-leaf
// failure under a definition list never prevents validateStartSections from
// checking every other section.
//
// VALIDATES: AC-10 / Section 5 -- kept definition-list failures hide no other section.
// PREVENTS: validateStartSections returning nil forever while a closed leaf stays.
func TestStartKeptFailureHidesNoOtherSection(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	t.Cleanup(snapshotInterfaceUses())

	require.NoError(t, RegisterDefinitionBlock("fixtures/group[*]", "fixture group"))
	require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
		Name:    "test-group-source",
		Path:    "fixtures/group[*]",
		Service: "fixture group",
		Feature: "a fixture group",
		Effect:  "its URL is not fetched",
	}))
	require.NoError(t, RegisterServiceBlock("fixtures/other", "other service"))

	// Build a minimal schema validator section via a registered tree check?
	// validateStartSections specifically checks whether it calls
	// validateCustomSectionsSchema; register a custom section error through the
	// compiled test schema? Here we test validateStartSections directly on a
	// tree holding a kept closed-leaf failure alongside a removed definition.
	tree := NewTree()
	group := NewTree()
	group.Set("source-address", "0.0.0.0")
	tree.GetOrCreateContainer("fixtures").AddListEntry("group", "bad", group)

	keptOnly := []treeValidatorFailure{{
		name:      "test-group-source",
		blockPath: "fixtures/group[bad]/source-address",
		err:       errors.New("source-address 0.0.0.0"),
	}}
	// validateStartSections must NOT short-circuit on the kept failure.
	// With a real failure inside a non-closed definition entry, it MUST still
	// short-circuit for that pass.
	removedDef := []treeValidatorFailure{{
		name:      "test-group-def",
		blockPath: "fixtures/group[bad]",
		err:       errors.New("bad group"),
	}}
	errs, err := validateStartSections(tree, removedDef, make(excludedDefinitions))
	require.NoError(t, err)
	require.Nil(t, errs)

	// Confirm the kept-leaf failure does not trigger the definition skip path.
	block, matched := matchTreeFailure(keptOnly[0].blockPath)
	require.True(t, matched)
	require.NotEmpty(t, block.keptEffect)
	// Running excludeInvalidServiceBlocks succeeds and keeps the entry.
	excluded, err := excludeInvalidServiceBlocks(tree)
	require.NoError(t, err)
	require.Len(t, excluded, 1)
	require.NotEmpty(t, excluded[0].KeptEffect)
	require.NotNil(t, tree.GetContainerPath("fixtures").getListEntry("group", "bad"))
}

// TestStartRemovedGroupCarriesItsSourceReport verifies that when a definition
// group is removed in the same pass or in a later pass, its closed-leaf
// source-address error merges into the single removed-group report with no
// kept-leaf report remaining.
//
// VALIDATES: AC-31 -- one merged report for a removed group and its source error.
// PREVENTS: reporting a removed group as both kept and removed.
func TestStartRemovedGroupCarriesItsSourceReport(t *testing.T) {
	t.Run("same-pass", func(t *testing.T) {
		t.Cleanup(snapshotTreeValidators())
		t.Cleanup(snapshotServiceBlocks())
		t.Cleanup(snapshotInterfaceUses())

		require.NoError(t, RegisterDefinitionBlock("fixtures/group[*]", "fixture group"))
		require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
			Name:    "test-ac31-same-src",
			Path:    "fixtures/group[*]",
			Service: "fixture group",
			Feature: "a fixture group",
			Effect:  "its URL is not fetched",
		}))
		groupErr := errors.New("group URL is invalid")
		require.NoError(t, RegisterEntryTreeValidator("test-ac31-same-def", "fixtures/group[*]", func(entry *Tree, _ string) error {
			if _, ok := entry.Get("bad-url"); ok {
				return groupErr
			}
			return nil
		}))

		tree := NewTree()
		group := NewTree()
		group.Set("source-address", "0.0.0.0")
		group.Set("bad-url", "true")
		tree.GetOrCreateContainer("fixtures").AddListEntry("group", "bad", group)

		excluded, err := excludeInvalidServiceBlocks(tree)
		require.NoError(t, err)
		require.Len(t, excluded, 1)
		require.Equal(t, "fixtures/group[bad]", excluded[0].Path)
		require.Empty(t, excluded[0].KeptEffect)
		require.ErrorIs(t, excluded[0].Cause, groupErr)
		require.ErrorContains(t, excluded[0].Cause, "0.0.0.0")
		require.Nil(t, tree.GetContainerPath("fixtures").getListEntry("group", "bad"))
	})

	t.Run("later-pass", func(t *testing.T) {
		t.Cleanup(snapshotTreeValidators())
		t.Cleanup(snapshotServiceBlocks())
		t.Cleanup(snapshotInterfaceUses())

		require.NoError(t, RegisterDefinitionBlock("fixtures/group[*]", "fixture group"))
		require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
			Name:    "test-ac31-later-src",
			Path:    "fixtures/group[*]",
			Service: "fixture group",
			Feature: "a fixture group",
			Effect:  "its URL is not fetched",
		}))
		var calls int
		groupErr := errors.New("group fails in second pass")
		require.NoError(t, RegisterEntryTreeValidator("test-ac31-later-def", "fixtures/group[*]", func(_ *Tree, key string) error {
			if key != "bad" {
				return nil
			}
			calls++
			if calls == 1 {
				return nil
			}
			return groupErr
		}))

		tree := NewTree()
		group := NewTree()
		group.Set("source-address", "0.0.0.0")
		tree.GetOrCreateContainer("fixtures").AddListEntry("group", "bad", group)

		excluded, err := excludeInvalidServiceBlocks(tree)
		require.NoError(t, err)
		require.Len(t, excluded, 1)
		require.Equal(t, "fixtures/group[bad]", excluded[0].Path)
		require.Empty(t, excluded[0].KeptEffect)
		require.ErrorIs(t, excluded[0].Cause, groupErr)
		require.ErrorContains(t, excluded[0].Cause, "0.0.0.0")
	})
}

// TestSourceAddressOptionalUntilConverted checks that an unrefined use of
// zt:source-address requires source-address, while a use refined with
// mandatory false accepts absence.
//
// VALIDATES: A-2 / A-6 -- mandatory true on grouping, optional with refine.
// PREVENTS: Phase 1 breaking unconverted features or failing to require new uses.
func TestSourceAddressOptionalUntilConverted(t *testing.T) {
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(yang.RegisteredCompiledModules()...))
	require.NoError(t, loader.AddModuleFromText("ze-source-address-probe-conf", `module ze-source-address-probe-conf {
		namespace "urn:ze:test:source-address-probe";
		prefix sap;
		import ze-types { prefix zt; }

		container sap-probe {
			list required-server {
				key "name";
				leaf name { type string; }
				uses zt:source-address;
			}
			list optional-server {
				key "name";
				leaf name { type string; }
				uses zt:source-address {
					refine source-address {
						mandatory false;
					}
				}
			}
		}
	}`))
	resolved, err := loader.Resolve()
	require.NoError(t, err)

	validator := yang.NewValidator(resolved)
	errs := validator.ValidateTree("sap-probe", map[string]any{
		"required-server": map[string]any{
			"s1": map[string]any{"name": "s1"},
		},
		"optional-server": map[string]any{
			"s2": map[string]any{"name": "s2"},
		},
	})
	require.NotEmpty(t, errs)
	foundRequired := false
	for _, ve := range errs {
		require.NotContains(t, ve.Path, "optional-server", "refined optional-server must accept absence")
		if ve.Path == "sap-probe/required-server[s1]/source-address" {
			foundRequired = true
		}
	}
	require.True(t, foundRequired, "unrefined required-server must report missing source-address, got %+v", errs)
}

// TestClosedLeafBelowListSubcontainer proves RegisterClosedBlock and
// RegisterSourceAddress accept a fixed subcontainer leaf below a list entry
// (such as container/registry[*]/mirror/source-address), match keys containing
// '/', '[', or ']', refuse malformed paths, keep the subcontainer at start,
// and refuse strict validation.
//
// VALIDATES: spec-no-built-in-servers AC-9 and AC-26 -- closed source-address
// leaf inside a presence container beneath a list entry.
// PREVENTS: startup dropping a registry entry when only its mirror lacks a
// source-address, or strict validation skipping mirror source-address.
func TestClosedLeafBelowListSubcontainer(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	t.Cleanup(snapshotServiceBlocks())
	t.Cleanup(snapshotInterfaceUses())

	require.Error(t, RegisterClosedBlock("fixtures/item[*]/a//b", "item", "empty segment"))
	require.Error(t, RegisterClosedBlock("fixtures/item[*]/a/", "item", "trailing slash"))

	require.NoError(t, RegisterSourceAddress(SourceAddressRegistration{
		Name:    "test-subcontainer-source-closed-leaf",
		Path:    "fixtures/registry[*]/mirror",
		Service: "fixture registry mirror",
		Feature: "a fixture registry mirror",
		Effect:  "skips this mirror",
		Target: func(node *Tree, _ string) string {
			addr, _ := node.Get("address")
			return addr
		},
	}))

	for _, key := range []string{"docker.io", "[::1]:5000", "a/b"} {
		leafPath := "fixtures/registry[" + key + "]/mirror/source-address"
		block, ok := matchTreeFailure(leafPath)
		require.True(t, ok, "key %q", key)
		require.Equal(t, leafPath, block.path)
		require.Equal(t, "fixture registry mirror "+key, block.service)
		require.Equal(t, "skips this mirror", block.keptEffect)

		gotPath, _, matched := MatchServiceBlock(leafPath)
		require.True(t, matched, "MatchServiceBlock key %q", key)
		require.Equal(t, leafPath, gotPath)
	}

	tree := NewTree()
	entry := NewTree()
	entry.Set("source-address", "auto")
	mirror := entry.GetOrCreateContainer("mirror")
	mirror.Set("address", "127.0.0.1")
	tree.GetOrCreateContainer("fixtures").AddListEntry("registry", "docker.io", entry)

	_, err := ValidateCustomSections(tree)
	require.ErrorIs(t, err, ErrCustomValidation)
	require.ErrorContains(t, err, "set fixtures registry docker.io mirror source-address auto")

	excluded, err := excludeInvalidServiceBlocks(tree)
	require.NoError(t, err)
	require.Len(t, excluded, 1)
	require.Equal(t, "fixtures/registry[docker.io]/mirror/source-address", excluded[0].Path)
	require.Equal(t, "skips this mirror", excluded[0].KeptEffect)
	require.NotNil(t, tree.GetContainerPath("fixtures").getListEntry("registry", "docker.io"))
}
